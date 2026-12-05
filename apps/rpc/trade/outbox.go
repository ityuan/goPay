package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type QuotaEvent struct {
	PayNo      string    `json:"pay_no"`
	ChannelID  uint64    `json:"channel_id"`
	FeeBP      int       `json:"fee_bp"`
	TradeNo    string    `json:"trade_no"`
	OrderNo    string    `json:"order_no"`
	MerchantID uint64    `json:"merchant_id"`
	Amount     int64     `json:"amount"`
	Currency   string    `json:"currency"`
	PaidAt     time.Time `json:"paid_at"`
	State      string    `json:"state"`
}

type outboxDeadLetter struct {
	EventID      string    `json:"event_id"`
	EventType    string    `json:"event_type"`
	ErrorCode    string    `json:"error_code"`
	ErrorMessage string    `json:"error_message"`
	Attempts     uint32    `json:"attempts"`
	FailedAt     time.Time `json:"failed_at"`
}

func validateQuotaEvent(kind string, v QuotaEvent) error {
	if !orderCode.MatchString(v.PayNo) || !orderCode.MatchString(v.OrderNo) ||
		v.ChannelID == 0 || v.MerchantID == 0 || v.Amount <= 0 || v.Currency != "CNY" {
		return errors.New("invalid quota event identity or amount")
	}
	switch kind {
	case "quota.confirm":
		if v.State != "SUCCESS" || !orderCode.MatchString(v.TradeNo) ||
			v.FeeBP < 0 || v.FeeBP > 10000 || v.PaidAt.IsZero() {
			return errors.New("invalid quota confirmation fact")
		}
	case "quota.release":
		if v.State != "FAILED" && v.State != "CLOSED" {
			return errors.New("invalid quota release fact")
		}
	default:
		return errors.New("unsupported outbox event type")
	}
	return nil
}

func outboxErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	runes := []rune(message)
	if len(runes) > 512 {
		message = string(runes[:512])
	}
	return message
}

func outboxRetryDelay(attempts int) int {
	if attempts < 1 {
		attempts = 1
	}
	delay := 30
	for i := 1; i < attempts && delay < 3600; i++ {
		delay *= 2
	}
	if delay > 3600 {
		return 3600
	}
	return delay
}

// workOutbox claims one event with a short database transaction. Remote
// ledger/channel calls happen after the claim commits; a crashed worker lets
// the 90-second lease expire and another worker safely retries idempotently.
func (rt *Runtime) workOutbox(ctx context.Context) error {
	return rt.workOutboxEvent(ctx, "")
}

// workOutboxEvent keeps the production selector and the isolated integration
// test path on the same delivery implementation.
func (rt *Runtime) workOutboxEvent(ctx context.Context, onlyEventID string) error {
	tx, err := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var id, kind string
	var raw []byte
	var previousAttempts int
	err = tx.QueryRowContext(ctx, `SELECT o.event_id,o.event_type,o.payload,COALESCE(r.attempts,0)
		FROM outbox_event o
		LEFT JOIN outbox_retry r ON r.event_id=o.event_id
		LEFT JOIN outbox_dead_letter d ON d.event_id=o.event_id
		WHERE o.published_at IS NULL AND d.event_id IS NULL
		  AND (?='' OR o.event_id=?)
		  AND (r.next_at IS NULL OR r.next_at<=UTC_TIMESTAMP(6))
		ORDER BY o.created_at,o.event_id LIMIT 1 FOR UPDATE SKIP LOCKED`,
		onlyEventID, onlyEventID,
	).Scan(&id, &kind, &raw, &previousAttempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	var event QuotaEvent
	if err = json.Unmarshal(raw, &event); err != nil {
		if e := rt.deadLetterOutboxTx(ctx, tx, id, kind, "INVALID_JSON", err, previousAttempts+1); e != nil {
			return e
		}
		if e := tx.Commit(); e != nil {
			return e
		}
		return fmt.Errorf("outbox event %s moved to dead letter: invalid JSON", id)
	}
	if err = validateQuotaEvent(kind, event); err != nil {
		if e := rt.deadLetterOutboxTx(ctx, tx, id, kind, "INVALID_EVENT", err, previousAttempts+1); e != nil {
			return e
		}
		if e := tx.Commit(); e != nil {
			return e
		}
		return fmt.Errorf("outbox event %s moved to dead letter: %w", id, err)
	}

	var notifyURL, merchantOrder string
	if kind == "quota.confirm" {
		err = tx.QueryRowContext(ctx, `SELECT notify_url,merchant_order_no
			FROM biz_order_request WHERE biz_no=? AND merchant_id=?`,
			event.OrderNo, event.MerchantID,
		).Scan(&notifyURL, &merchantOrder)
		if errors.Is(err, sql.ErrNoRows) {
			missing := errors.New("business order request not found for payment event")
			if e := rt.deadLetterOutboxTx(ctx, tx, id, kind, "ORDER_NOT_FOUND", missing, previousAttempts+1); e != nil {
				return e
			}
			if e := tx.Commit(); e != nil {
				return e
			}
			return fmt.Errorf("outbox event %s moved to dead letter: %w", id, missing)
		}
		if err != nil {
			return err
		}
	}

	claimedAttempts := previousAttempts + 1
	if _, err = tx.ExecContext(ctx, `INSERT INTO outbox_retry(event_id,next_at,attempts)
		VALUES(?,TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)),1)
		ON DUPLICATE KEY UPDATE next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)),attempts=attempts+1`, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}

	if rt.Execution.Conn == nil {
		return rt.retryOutbox(ctx, id, claimedAttempts, errors.New("channel execution service unavailable"))
	}
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	action := "exec.release"
	body := map[string]any{"pay_no": event.PayNo, "reason": "verified terminal payment fact"}
	if kind == "quota.confirm" {
		if rt.Ledger.Conn == nil {
			return rt.retryOutbox(ctx, id, claimedAttempts, errors.New("ledger service unavailable"))
		}
		var posted struct {
			Status string `json:"status"`
		}
		err = rt.Ledger.Call(callCtx, "ledger.post-payment", map[string]any{
			"pay_no": event.PayNo, "biz_no": event.OrderNo, "merchant_id": event.MerchantID,
			"channel_id": event.ChannelID, "amount": event.Amount, "currency": event.Currency,
			"fee_bp": event.FeeBP, "provider_trade_no": event.TradeNo, "paid_at": event.PaidAt,
		}, &posted)
		if err == nil && posted.Status != "POSTED" {
			err = errors.New("ledger posting not confirmed")
		}
		if err != nil {
			return rt.retryOutbox(ctx, id, claimedAttempts, err)
		}
		action = "exec.confirm"
		body = map[string]any{"pay_no": event.PayNo, "paid_at": event.PaidAt}
	}

	var result struct {
		Status string `json:"status"`
	}
	err = rt.Execution.Call(callCtx, action, body, &result)
	if err == nil && kind == "quota.confirm" && result.Status != "CONFIRMED" {
		err = errors.New("quota not confirmed")
	}
	if err == nil && kind == "quota.release" && result.Status != "RELEASED" && result.Status != "CONFIRMED" {
		err = errors.New("quota not released")
	}
	if err != nil {
		return rt.retryOutbox(ctx, id, claimedAttempts, err)
	}

	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finishCancel()
	finishTx, err := rt.DB.BeginTx(finishCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return rt.retryOutbox(ctx, id, claimedAttempts, err)
	}
	defer finishTx.Rollback()
	failFinish := func(cause error) error {
		_ = finishTx.Rollback()
		return rt.retryOutbox(ctx, id, claimedAttempts, cause)
	}

	if kind == "quota.confirm" {
		eventID := event.OrderNo + ":paid"
		payload, marshalErr := json.Marshal(map[string]any{
			"event_id": eventID, "event_type": "payment.succeeded", "occurred_at": event.PaidAt,
			"data": map[string]any{
				"order_no": event.OrderNo, "payment_no": event.PayNo, "merchant_order_no": merchantOrder,
				"amount": event.Amount, "currency": event.Currency, "status": "SUCCESS",
			},
		})
		if marshalErr != nil {
			return failFinish(marshalErr)
		}
		if _, err = finishTx.ExecContext(finishCtx, `INSERT INTO merchant_notify_delivery
			(event_id,merchant_id,biz_no,notify_url,payload,next_at)
			VALUES(?,?,?,?,?,UTC_TIMESTAMP(6))
			ON DUPLICATE KEY UPDATE event_id=event_id`,
			eventID, event.MerchantID, event.OrderNo, notifyURL, string(payload),
		); err != nil {
			return failFinish(err)
		}
	}
	if _, err = finishTx.ExecContext(finishCtx,
		"UPDATE outbox_event SET published_at=UTC_TIMESTAMP(6) WHERE event_id=? AND published_at IS NULL", id,
	); err != nil {
		return failFinish(err)
	}
	if _, err = finishTx.ExecContext(finishCtx, "DELETE FROM outbox_retry_detail WHERE event_id=?", id); err != nil {
		return failFinish(err)
	}
	if _, err = finishTx.ExecContext(finishCtx, "DELETE FROM outbox_retry WHERE event_id=?", id); err != nil {
		return failFinish(err)
	}
	if err = finishTx.Commit(); err != nil {
		_ = finishTx.Rollback()
		return rt.retryOutbox(ctx, id, claimedAttempts, err)
	}
	return nil
}

func (rt *Runtime) deadLetterOutboxTx(ctx context.Context, tx *sql.Tx, id, kind, code string, cause error, attempts int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_dead_letter
		(event_id,event_type,error_code,error_message,attempts)
		VALUES(?,?,?,?,?)
		ON DUPLICATE KEY UPDATE error_code=VALUES(error_code),error_message=VALUES(error_message),
		attempts=VALUES(attempts),failed_at=UTC_TIMESTAMP(6)`,
		id, kind, code, outboxErrorMessage(cause), attempts,
	)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM outbox_retry_detail WHERE event_id=?", id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM outbox_retry WHERE event_id=?", id)
	return err
}

func (rt *Runtime) retryOutbox(ctx context.Context, id string, attempts int, cause error) error {
	retryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := rt.DB.BeginTx(retryCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var published sql.NullTime
	if err = tx.QueryRowContext(retryCtx, "SELECT published_at FROM outbox_event WHERE event_id=? FOR UPDATE", id).Scan(&published); err != nil {
		return err
	}
	if published.Valid {
		return tx.Commit()
	}
	if _, err = tx.ExecContext(retryCtx,
		"UPDATE outbox_retry SET next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)) WHERE event_id=?",
		outboxRetryDelay(attempts), id,
	); err != nil {
		return err
	}
	if _, err = tx.ExecContext(retryCtx, `INSERT INTO outbox_retry_detail(event_id,last_error,last_attempt_at)
		VALUES(?,?,UTC_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE last_error=VALUES(last_error),last_attempt_at=UTC_TIMESTAMP(6)`,
		id, outboxErrorMessage(cause),
	); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return cause
}

func (rt *Runtime) listOutboxDeadLetters(ctx context.Context) (any, error) {
	rows, err := rt.DB.QueryContext(ctx, `SELECT event_id,event_type,error_code,error_message,attempts,failed_at
		FROM outbox_dead_letter ORDER BY failed_at DESC,event_id LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []outboxDeadLetter{}
	for rows.Next() {
		var item outboxDeadLetter
		if err = rows.Scan(&item.EventID, &item.EventType, &item.ErrorCode, &item.ErrorMessage, &item.Attempts, &item.FailedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (rt *Runtime) requeueOutboxDeadLetter(ctx context.Context, eventID string) (any, error) {
	if strings.TrimSpace(eventID) != eventID || eventID == "" || len(eventID) > 64 {
		return nil, rpcwire.Bad("invalid outbox event id")
	}
	tx, err := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var published sql.NullTime
	err = tx.QueryRowContext(ctx, "SELECT published_at FROM outbox_event WHERE event_id=? FOR UPDATE", eventID).Scan(&published)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "outbox event not found")
	}
	if err != nil {
		return nil, err
	}
	if published.Valid {
		return nil, status.Error(codes.FailedPrecondition, "published outbox event cannot be requeued")
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM outbox_dead_letter WHERE event_id=?", eventID)
	if err != nil {
		return nil, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, status.Error(codes.NotFound, "outbox dead letter not found")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM outbox_retry_detail WHERE event_id=?", eventID); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM outbox_retry WHERE event_id=?", eventID); err != nil {
		return nil, err
	}
	return map[string]string{"status": "REQUEUED"}, tx.Commit()
}
