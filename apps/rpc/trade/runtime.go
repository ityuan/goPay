package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"github.com/ityuan/goPay/apps/rpc/trade/domain"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Runtime struct {
	DB                                           *sql.DB
	Key                                          []byte
	Executor                                     Executor
	Channel, Execution, System, Merchant, Ledger rpcwire.Client
}

func NewRuntime(db *sql.DB, channel, execution, system, merchant rpcwire.Client, ledger ...rpcwire.Client) *Runtime {
	rt := &Runtime{DB: db, Channel: channel, Execution: execution, System: system, Merchant: merchant}
	if len(ledger) > 0 {
		rt.Ledger = ledger[0]
	}
	rt.Executor = Executor{
		DB: db,
		Select: func(ctx context.Context, mid uint64, method string, amount int64) (routing.Candidate, error) {
			var v routing.Candidate
			e := channel.Call(ctx, "route.select", map[string]any{"merchant_id": mid, "payment_method": method, "amount": amount}, &v)
			return v, e
		},
		SelectExcluding: func(ctx context.Context, mid uint64, method string, amount int64, exclude []uint64) (routing.Candidate, error) {
			var v routing.Candidate
			e := channel.Call(ctx, "route.select", map[string]any{"merchant_id": mid, "payment_method": method, "amount": amount, "exclude": exclude}, &v)
			return v, e
		},
		Reserve: func(ctx context.Context, a Attempt) error {
			var out map[string]string
			payerOpenID := ""
			if a.PayerOpenIDCipher != "" {
				plain, openErr := secret.Open(rt.Key, a.PayerOpenIDCipher, []byte(a.BizNo+":payer-openid"))
				if openErr != nil {
					return openErr
				}
				payerOpenID = string(plain)
				clear(plain)
			}
			e := execution.Call(ctx, "exec.reserve", map[string]any{"pay_no": a.PayNo, "merchant_id": a.MerchantID, "channel_id": a.ChannelID, "amount": a.Amount, "currency": a.Currency, "version": a.Version, "plugin_code": a.PluginCode, "method": a.Method, "fee_bp": a.FeeBP, "subject": a.Subject, "payment_scene": a.PaymentScene, "payer_openid": payerOpenID, "client_ip": a.ClientIP, "return_url": a.ReturnURL, "expires_at": a.ExpiresAt}, &out)
			if e != nil {
				return e
			}
			if out["status"] != "RESERVED" {
				return errors.New("reservation not confirmed")
			}
			return nil
		},
		Pay: func(ctx context.Context, a Attempt) (contract.Result, error) {
			return rt.provider(ctx, "exec.pay", a.PayNo, nil, nil)
		},
	}
	return rt
}

func (rt *Runtime) configs(ctx context.Context) (map[string]json.RawMessage, error) {
	var rows []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if e := rt.System.Call(ctx, "config.list", struct{}{}, &rows); e != nil {
		return nil, e
	}
	out := map[string]json.RawMessage{}
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}

func (rt *Runtime) provider(ctx context.Context, action, no string, h http.Header, b []byte) (contract.Result, error) {
	var result contract.Result
	e := rt.Execution.Call(ctx, action, map[string]any{"pay_no": no, "headers": h, "body": b}, &result)
	return result, e
}

func (rt *Runtime) record(ctx context.Context, a Attempt, r contract.Result) error {
	var ev domain.Event
	switch r.Status {
	case contract.Success:
		ev = domain.VerifiedSuccess
	case contract.Closed:
		ev = domain.VerifiedClosed
	case contract.Failed:
		ev = domain.VerifiedFailure
	default:
		return nil
	}
	return rt.Executor.RecordFact(ctx, VerifiedFact{PayNo: a.PayNo, ChannelID: a.ChannelID, Amount: r.Amount, Currency: r.Currency, TradeNo: r.ChannelTradeNo, PaidAt: r.PaidAt, Event: ev})
}

func (rt *Runtime) Callback(ctx context.Context, raw []byte) (out any, err error) {
	var r struct {
		PayNo   string      `json:"pay_no"`
		Headers http.Header `json:"headers"`
		Body    []byte      `json:"body"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(r.PayNo) || len(r.PayNo) > 32 || len(r.Body) > 65536 {
		return nil, rpcwire.Bad("invalid callback")
	}
	receipt, e := rt.DB.ExecContext(ctx, "INSERT INTO provider_callback_audit(pay_no,body_sha256,body_size) VALUES(?,?,?)", r.PayNo, auditHash(r.Body), len(r.Body))
	if e != nil {
		return nil, e
	}
	id, e := receipt.LastInsertId()
	if e != nil {
		return nil, e
	}
	defer func() {
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		outcome, code := "ACCEPTED", "OK"
		if err != nil {
			outcome = "REJECTED"
			code = status.Code(err).String()
		}
		if _, auditErr := rt.DB.ExecContext(auditCtx, "UPDATE provider_callback_audit SET outcome=?,result_code=?,completed_at=UTC_TIMESTAMP(6) WHERE id=?", outcome, code, id); auditErr != nil && err == nil {
			out = nil
			err = auditErr
		}
	}()
	var biz string
	if e := rt.DB.QueryRowContext(ctx, "SELECT biz_no FROM pay_order WHERE pay_no=?", r.PayNo).Scan(&biz); e != nil {
		return nil, e
	}
	a, e := attempt(ctx, rt.DB, biz)
	if e != nil {
		return nil, e
	}
	if a.PayNo != r.PayNo {
		return nil, rpcwire.Bad("attempt not current")
	}
	fact, e := rt.provider(ctx, "exec.callback", a.PayNo, r.Headers, r.Body)
	if e != nil {
		return nil, e
	}
	if fact.Status != contract.Success && fact.Status != contract.Closed {
		return nil, status.Error(codes.FailedPrecondition, "non-terminal callback")
	}
	if e = rt.record(ctx, a, fact); e != nil {
		return nil, e
	}
	return map[string]string{"plugin": a.PluginCode}, nil
}

func (rt *Runtime) WorkerHandle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "worker.outbox.dead-letter.list":
		return rt.listOutboxDeadLetters(ctx)
	case "worker.outbox.dead-letter.requeue":
		var q struct {
			EventID string `json:"event_id"`
		}
		if e := rpcwire.Decode(c.Body, &q); e != nil {
			return nil, e
		}
		return rt.requeueOutboxDeadLetter(ctx, q.EventID)
	case "worker.tick":
		// Each operation uses its own durable retry schedule. One failure must
		// not stop other categories of work; details are not exposed publicly.
		errs := []string{}
		if e := rt.workOrder(ctx); e != nil {
			errs = append(errs, "order")
		}
		if e := rt.workRefund(ctx); e != nil {
			errs = append(errs, "refund")
		}
		if e := rt.workTransfer(ctx); e != nil {
			errs = append(errs, "transfer")
		}
		if e := rt.workOutbox(ctx); e != nil {
			errs = append(errs, "outbox")
		}
		if e := rt.workNotify(ctx); e != nil {
			errs = append(errs, "notify")
		}
		return map[string]any{"retry_categories": errs}, nil
	default:
		return nil, status.Error(codes.Unimplemented, "unknown worker action")
	}
}

func (rt *Runtime) workOrder(ctx context.Context) error {
	var biz string
	var mid uint64
	var expires time.Time
	e := rt.DB.QueryRowContext(ctx, `SELECT b.biz_no,b.merchant_id,r.expires_at FROM biz_order b
 JOIN biz_order_request r ON r.biz_no=b.biz_no LEFT JOIN trade_work_schedule s ON s.biz_no=b.biz_no
 WHERE b.status IN ('CREATED','RESERVED','DISPATCHING','PAYING','UNKNOWN')
 AND (r.payment_method<>'cashier' OR r.expires_at<=UTC_TIMESTAMP(6))
 AND (s.next_at IS NULL OR s.next_at<=UTC_TIMESTAMP(6)) ORDER BY COALESCE(s.next_at,b.created_at),b.biz_no LIMIT 1`).Scan(&biz, &mid, &expires)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	if _, e = rt.DB.ExecContext(ctx, "INSERT IGNORE INTO trade_work_schedule(biz_no,next_at) VALUES(?,UTC_TIMESTAMP(6))", biz); e != nil {
		return e
	}
	res, e := rt.DB.ExecContext(ctx, "UPDATE trade_work_schedule SET next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)) WHERE biz_no=? AND next_at<=UTC_TIMESTAMP(6)", biz)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		return e
	}
	// Keep the lease on unexpected termination; its deadline allows recovery.
	opCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	e = rt.processOrder(opCtx, biz, mid, expires)
	retry := 5
	if e != nil {
		retry = 30
	}
	finish, cancelFinish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelFinish()
	_, updateErr := rt.DB.ExecContext(finish, "UPDATE trade_work_schedule SET next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)) WHERE biz_no=?", retry, biz)
	if e != nil {
		return e
	}
	return updateErr
}

func (rt *Runtime) processOrder(ctx context.Context, biz string, mid uint64, expires time.Time) error {
	a, e := attempt(ctx, rt.DB, biz)
	expired := !expires.After(time.Now())
	if e == sql.ErrNoRows {
		if expired {
			tx, e := rt.DB.BeginTx(ctx, nil)
			if e != nil {
				return e
			}
			defer tx.Rollback()
			var state string
			if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", biz).Scan(&state); e != nil {
				return e
			}
			if _, e = attempt(ctx, tx, biz); e == nil {
				return nil
			} else if e != sql.ErrNoRows {
				return e
			}
			if state == "CREATED" {
				if _, e = tx.ExecContext(ctx, "UPDATE biz_order SET status='CLOSED' WHERE biz_no=?", biz); e != nil {
					return e
				}
			}
			return tx.Commit()
		}
		cfg, e := rt.configs(ctx)
		if e != nil {
			return e
		}
		var enabled bool
		_ = json.Unmarshal(cfg["payment.enabled"], &enabled)
		if !enabled {
			return nil
		}
		a, e = rt.Executor.Prepare(ctx, mid, biz)
	}
	if e != nil {
		return e
	}
	if a.State == domain.Failed && a.ReservationRejected {
		if expired {
			return rt.Executor.RecordNoReservation(ctx, a)
		}
		a, e = rt.Executor.Prepare(ctx, mid, biz)
		if e != nil {
			return e
		}
	}
	if a.State == domain.Succeeded || a.State == domain.Closed || a.State == domain.Failed {
		return nil
	}
	if expired {
		r, e := rt.provider(ctx, "exec.recover", a.PayNo, nil, nil)
		if e != nil {
			return e
		}
		if string(r.Status) == "NO_RESERVATION" {
			return rt.Executor.RecordNoReservation(ctx, a)
		}
		return rt.record(ctx, a, r)
	}
	if a.State == domain.Created || a.State == domain.Reserved {
		cfg, e := rt.configs(ctx)
		if e != nil {
			return e
		}
		var enabled bool
		_ = json.Unmarshal(cfg["payment.enabled"], &enabled)
		if !enabled {
			return nil
		}
		return rt.Executor.Dispatch(ctx, biz)
	}
	r, e := rt.provider(ctx, "exec.query", a.PayNo, nil, nil)
	if e != nil {
		return e
	}
	return rt.record(ctx, a, r)
}
