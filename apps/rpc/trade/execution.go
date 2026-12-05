package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"github.com/ityuan/goPay/apps/rpc/trade/domain"
	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Attempt struct {
	PayNo               string
	BizNo               string
	AttemptNo           uint32
	ReservationRejected bool
	MerchantID          uint64
	ChannelID           uint64
	Amount              int64
	Currency            string
	Version             uint64
	PluginCode          string
	Method              string
	FeeBP               int
	State               domain.State
	Subject             string
	PaymentScene        string
	PayerOpenIDCipher   string
	ClientIP            string
	ReturnURL           string
	ExpiresAt           time.Time
}
type Executor struct {
	DB              *sql.DB
	Select          func(context.Context, uint64, string, int64) (routing.Candidate, error)
	SelectExcluding func(context.Context, uint64, string, int64, []uint64) (routing.Candidate, error)
	Reserve         func(context.Context, Attempt) error
	// Pay MUST use the stored PayNo as upstream idempotency identifier.
	// This hook is injected only by a trusted, validated provider adapter.
	Pay func(context.Context, Attempt) (contract.Result, error)
}

func attempt(ctx context.Context, q queryer, biz string) (Attempt, error) {
	var a Attempt
	e := q.QueryRowContext(ctx, `SELECT p.pay_no,p.biz_no,p.attempt_no,p.merchant_id,p.channel_id,p.amount,p.currency,p.config_version,t.plugin_code,p.status,r.subject,r.expires_at,r.payment_method,r.payment_scene,r.payer_openid,r.client_ip,r.return_url,p.fee_bp,t.reservation_rejected
 FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no JOIN biz_order_request r ON r.biz_no=p.biz_no
 WHERE p.biz_no=? ORDER BY p.attempt_no DESC LIMIT 1`, biz).Scan(&a.PayNo, &a.BizNo, &a.AttemptNo, &a.MerchantID, &a.ChannelID, &a.Amount, &a.Currency, &a.Version, &a.PluginCode, &a.State, &a.Subject, &a.ExpiresAt, &a.Method, &a.PaymentScene, &a.PayerOpenIDCipher, &a.ClientIP, &a.ReturnURL, &a.FeeBP, &a.ReservationRejected)
	return a, e
}

const maxPaymentAttempts = 3

// Prepare serializes attempts per business order. It may exclude a prior
// channel only when the prior attempt was rejected before a quota hold existed.
func (x Executor) Prepare(ctx context.Context, merchant uint64, biz string) (Attempt, error) {
	var a Attempt
	if x.DB == nil || x.Select == nil {
		return a, errors.New("executor not configured")
	}
	tx, e := x.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return a, e
	}
	defer tx.Rollback()
	var state, method, currency, subject string
	var amount int64
	var expires time.Time
	e = tx.QueryRowContext(ctx, `SELECT b.status,b.amount,b.currency,r.payment_method,r.subject,r.expires_at FROM biz_order b
 JOIN biz_order_request r ON r.biz_no=b.biz_no WHERE b.biz_no=? AND b.merchant_id=? FOR UPDATE`, biz, merchant).Scan(&state, &amount, &currency, &method, &subject, &expires)
	if e != nil {
		return a, e
	}
	latest, e := attempt(ctx, tx, biz)
	excluded := []uint64{}
	nextAttempt := uint32(1)
	if e == nil {
		if !(latest.State == domain.Failed && latest.ReservationRejected) {
			return latest, tx.Commit()
		}
		nextAttempt = latest.AttemptNo + 1
		if nextAttempt > maxPaymentAttempts {
			if _, e = tx.ExecContext(ctx, "UPDATE biz_order SET status='FAILED' WHERE biz_no=? AND status='CREATED'", biz); e != nil {
				return a, e
			}
			if e = tx.Commit(); e != nil {
				return a, e
			}
			return a, status.Error(codes.FailedPrecondition, "payment attempts exhausted")
		}
		rows, xerr := tx.QueryContext(ctx, "SELECT channel_id FROM pay_order WHERE biz_no=? ORDER BY attempt_no", biz)
		if xerr != nil {
			return a, xerr
		}
		for rows.Next() {
			var id uint64
			if xerr = rows.Scan(&id); xerr != nil {
				rows.Close()
				return a, xerr
			}
			excluded = append(excluded, id)
		}
		if xerr = rows.Err(); xerr != nil {
			rows.Close()
			return a, xerr
		}
		rows.Close()
	} else if e != sql.ErrNoRows {
		return a, e
	}
	if method == "cashier" {
		return a, status.Error(codes.FailedPrecondition, "cashier method not selected")
	}
	if state != "CREATED" || !expires.After(time.Now().UTC()) {
		return a, status.Error(codes.FailedPrecondition, "order not payable")
	}
	var c routing.Candidate
	if len(excluded) > 0 {
		if x.SelectExcluding == nil {
			return a, errors.New("safe reroute selector not configured")
		}
		c, e = x.SelectExcluding(ctx, merchant, method, amount, excluded)
	} else {
		c, e = x.Select(ctx, merchant, method, amount)
	}
	if e != nil {
		return a, e
	}
	if c.ChannelID == 0 || c.ConfigVersion == 0 || c.PluginCode == "" || c.FeeBP < 0 || c.FeeBP > 10000 {
		return a, errors.New("invalid route result")
	}
	id, e := auth.Random(18)
	if e != nil {
		return a, e
	}
	a = Attempt{PayNo: "P" + id, BizNo: biz, AttemptNo: nextAttempt, MerchantID: merchant, ChannelID: c.ChannelID, Amount: amount, Currency: currency, Version: c.ConfigVersion, PluginCode: c.PluginCode, Method: method, FeeBP: c.FeeBP, State: domain.Created, Subject: subject, ExpiresAt: expires}
	if _, e = tx.ExecContext(ctx, "INSERT INTO pay_order(pay_no,biz_no,attempt_no,merchant_id,channel_id,amount,currency,fee_bp,config_version,status) VALUES(?,?,?,?,?,?,?,?,?,'CREATED')", a.PayNo, biz, nextAttempt, merchant, c.ChannelID, amount, currency, c.FeeBP, c.ConfigVersion); e != nil {
		return a, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO pay_attempt_runtime(pay_no,plugin_code) VALUES(?,?)", a.PayNo, c.PluginCode); e != nil {
		return a, e
	}
	if e = appendPayEvent(ctx, tx, a.PayNo, "", "CREATED", "created"); e != nil {
		return a, e
	}
	return a, tx.Commit()
}

// rejectReservation is called only for the explicit channel RPC contract
// "reservation rejected before hold". It never runs for timeout/unknown RPC
// results, SQL commit errors, or any post-dispatch state.
func (x Executor) rejectReservation(ctx context.Context, a Attempt) error {
	tx, e := x.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var bs string
	if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", a.BizNo).Scan(&bs); e != nil {
		return e
	}
	if bs != "CREATED" {
		return errors.New("business order no longer eligible for reroute")
	}
	res, e := tx.ExecContext(ctx, "UPDATE pay_order SET status='FAILED' WHERE pay_no=? AND status='CREATED'", a.PayNo)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return errors.New("attempt no longer eligible for reroute")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE pay_attempt_runtime SET reservation_rejected=1,presentation=NULL,presentation_type='' WHERE pay_no=?", a.PayNo); e != nil {
		return e
	}
	if e = appendPayEvent(ctx, tx, a.PayNo, "CREATED", "FAILED", "reservation_rejected"); e != nil {
		return e
	}
	return tx.Commit()
}

func safeReservationReject(err error) bool {
	s, ok := status.FromError(err)
	return ok && s.Code() == codes.Aborted && s.Message() == "reservation rejected before hold"
}

func (x Executor) advance(ctx context.Context, a Attempt, from, to domain.State) (bool, error) {
	tx, e := x.DB.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	// All state writers take business lock before attempt lock.
	var bs string
	if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", a.BizNo).Scan(&bs); e != nil {
		return false, e
	}
	if bs == "SUCCESS" {
		return false, nil
	}
	res, e := tx.ExecContext(ctx, "UPDATE pay_order SET status=? WHERE pay_no=? AND biz_no=? AND status=?", to, a.PayNo, a.BizNo, from)
	if e != nil {
		return false, e
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		return false, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE biz_order SET status=? WHERE biz_no=?", to, a.BizNo); e != nil {
		return false, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE pay_attempt_runtime SET updated_at=UTC_TIMESTAMP(6) WHERE pay_no=?", a.PayNo); e != nil {
		return false, e
	}
	if e = appendPayEvent(ctx, tx, a.PayNo, string(from), string(to), "state_transition"); e != nil {
		return false, e
	}
	return true, tx.Commit()
}

// Dispatch never replays an upstream call once DISPATCHING has committed.
// A process/network failure leaves a durable ambiguous state for Query.
// The reserve hook must itself be idempotent by PayNo.
func (x Executor) Dispatch(ctx context.Context, biz string) error {
	if x.DB == nil || x.Reserve == nil || x.Pay == nil {
		return errors.New("executor not configured")
	}
	var a Attempt
	var e error
	for hop := 0; hop < maxPaymentAttempts; hop++ {
		a, e = attempt(ctx, x.DB, biz)
		if e != nil {
			return e
		}
		if a.State != domain.Created {
			break
		}
		if e = x.Reserve(ctx, a); e != nil {
			if !safeReservationReject(e) {
				return e
			} // ambiguous errors must never reroute
			if e = x.rejectReservation(ctx, a); e != nil {
				return e
			}
			a, e = x.Prepare(ctx, a.MerchantID, biz)
			if e != nil {
				return e
			}
			continue
		}
		ok, xerr := x.advance(ctx, a, domain.Created, domain.Reserved)
		if xerr != nil || !ok {
			return xerr
		}
		a.State = domain.Reserved
		break
	}
	if a.State != domain.Reserved {
		return nil
	}
	if !a.ExpiresAt.After(time.Now().UTC()) {
		return status.Error(codes.FailedPrecondition, "reserved order expired; recovery required")
	}
	ok, e := x.advance(ctx, a, domain.Reserved, domain.Dispatching)
	if e != nil || !ok {
		return e
	}
	a.State = domain.Dispatching
	result, callErr := x.Pay(ctx, a)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if callErr != nil || result.Status != contract.Paying || result.Presentation == "" || len(result.Presentation) > 4096 || result.PresentationType != "qr" && result.PresentationType != "app" && result.PresentationType != "redirect" && result.PresentationType != "jsapi" {
		_, e = x.advance(saveCtx, a, domain.Dispatching, domain.Unknown)
		if e != nil {
			return e
		}
		return status.Error(codes.Unavailable, "upstream outcome unknown; query original payment")
	}
	tx, e := x.DB.BeginTx(saveCtx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var bs string
	if e = tx.QueryRowContext(saveCtx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", biz).Scan(&bs); e != nil {
		return e
	}
	if bs == "SUCCESS" {
		return nil
	}
	res, e := tx.ExecContext(saveCtx, "UPDATE pay_order SET status='PAYING' WHERE pay_no=? AND status='DISPATCHING'", a.PayNo)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		return e
	}
	if _, e = tx.ExecContext(saveCtx, "UPDATE pay_attempt_runtime SET presentation_type=?,presentation=? WHERE pay_no=?", result.PresentationType, result.Presentation, a.PayNo); e != nil {
		return e
	}
	if _, e = tx.ExecContext(saveCtx, "UPDATE biz_order SET status='PAYING' WHERE biz_no=?", biz); e != nil {
		return e
	}
	if e = appendPayEvent(saveCtx, tx, a.PayNo, "DISPATCHING", "PAYING", "provider_accepted"); e != nil {
		return e
	}
	return tx.Commit()
}

// VerifiedFact is constructed only after provider signature, identity,
// order number, currency and amount have been validated by the adapter.
type VerifiedFact struct {
	PayNo     string
	ChannelID uint64
	Amount    int64
	Currency  string
	TradeNo   string
	PaidAt    time.Time
	Event     domain.Event
}

func (x Executor) RecordFact(ctx context.Context, f VerifiedFact) error {
	if f.Event != domain.VerifiedSuccess && f.Event != domain.VerifiedFailure && f.Event != domain.VerifiedClosed {
		return errors.New("unsupported fact")
	}
	var biz string
	if e := x.DB.QueryRowContext(ctx, "SELECT biz_no FROM pay_order WHERE pay_no=?", f.PayNo).Scan(&biz); e != nil {
		return e
	}
	tx, e := x.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var bs string
	if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", biz).Scan(&bs); e != nil {
		return e
	}
	var a Attempt
	var oldTrade sql.NullString
	var oldPaid sql.NullTime
	var feeBP int
	e = tx.QueryRowContext(ctx, `SELECT p.merchant_id,p.channel_id,p.amount,p.currency,p.status,p.channel_trade_no,t.paid_at,p.fee_bp FROM pay_order p
 JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.pay_no=? FOR UPDATE`, f.PayNo).Scan(&a.MerchantID, &a.ChannelID, &a.Amount, &a.Currency, &a.State, &oldTrade, &oldPaid, &feeBP)
	if e != nil {
		return e
	}
	if a.ChannelID != f.ChannelID || a.Amount != f.Amount || a.Currency != f.Currency {
		return errors.New("provider fact mismatch")
	}
	paidAt := f.PaidAt.UTC().Truncate(time.Microsecond)
	if f.Event == domain.VerifiedSuccess {
		if f.TradeNo == "" || len(f.TradeNo) > 128 || paidAt.IsZero() || paidAt.After(time.Now().Add(5*time.Minute)) {
			return errors.New("invalid verified success")
		}
		if oldTrade.Valid && oldTrade.String != f.TradeNo || oldPaid.Valid && !oldPaid.Time.Equal(paidAt) {
			return errors.New("conflicting provider fact")
		}
	}
	next, e := domain.Apply(a.State, f.Event)
	if e != nil {
		return e
	}
	if next.State == a.State {
		return nil
	}
	if next.State == domain.Succeeded {
		if _, e = tx.ExecContext(ctx, "UPDATE pay_order SET status=?,channel_trade_no=? WHERE pay_no=?", next.State, f.TradeNo, f.PayNo); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE pay_attempt_runtime SET paid_at=?,presentation=NULL,presentation_type='' WHERE pay_no=?", paidAt, f.PayNo); e != nil {
			return e
		}
	} else {
		if _, e = tx.ExecContext(ctx, "UPDATE pay_order SET status=? WHERE pay_no=?", next.State, f.PayNo); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE pay_attempt_runtime SET presentation=NULL,presentation_type='' WHERE pay_no=?", f.PayNo); e != nil {
			return e
		}
	}
	if bs != "SUCCESS" {
		if _, e = tx.ExecContext(ctx, "UPDATE biz_order SET status=? WHERE biz_no=?", next.State, biz); e != nil {
			return e
		}
	}
	if next.LateSuccess || bs == "SUCCESS" && next.State == domain.Succeeded {
		if _, e = tx.ExecContext(ctx, "INSERT IGNORE INTO trade_exception(event_key,pay_no,reason) VALUES(?,?,'late_or_duplicate_success')", f.PayNo+":late", f.PayNo); e != nil {
			return e
		}
	}
	if e = appendPayEvent(ctx, tx, f.PayNo, string(a.State), string(next.State), string(f.Event)); e != nil {
		return e
	}
	// Durable event in the same transaction. The eventual quota consumer
	// must confirm/release by PayNo idempotently BEFORE notifying merchants.
	kind := "quota.release"
	if next.ConfirmQuota {
		kind = "quota.confirm"
	}
	payload, e := json.Marshal(map[string]any{"pay_no": f.PayNo, "order_no": biz, "merchant_id": a.MerchantID, "amount": a.Amount, "currency": a.Currency, "channel_id": a.ChannelID, "fee_bp": feeBP, "trade_no": f.TradeNo, "paid_at": paidAt, "state": next.State})
	if e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO outbox_event(event_id,event_type,payload) VALUES(?,?,?)", f.PayNo+":"+string(next.State), kind, string(payload)); e != nil {
		return e
	}
	return tx.Commit()
}

// RecordNoReservation closes only a never-reserved CREATED attempt. The
// channel execution service has proved both reservation and execution
// snapshot are absent; therefore no quota outbox or provider close is needed.
func (x Executor) RecordNoReservation(ctx context.Context, a Attempt) error {
	tx, e := x.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var bs, ps string
	var rejected bool
	if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", a.BizNo).Scan(&bs); e != nil {
		return e
	}
	if e = tx.QueryRowContext(ctx, "SELECT p.status,t.reservation_rejected FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.pay_no=? FOR UPDATE", a.PayNo).Scan(&ps, &rejected); e != nil {
		return e
	}
	if bs != "CREATED" || !(ps == "CREATED" || ps == "FAILED" && rejected) {
		return errors.New("no-reservation recovery state conflict")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE pay_order SET status='CLOSED' WHERE pay_no=?", a.PayNo); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE pay_attempt_runtime SET presentation=NULL,presentation_type='' WHERE pay_no=?", a.PayNo); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE biz_order SET status='CLOSED' WHERE biz_no=? AND status='CREATED'", a.BizNo); e != nil {
		return e
	}
	if e = appendPayEvent(ctx, tx, a.PayNo, ps, "CLOSED", "no_reservation_closed"); e != nil {
		return e
	}
	return tx.Commit()
}
