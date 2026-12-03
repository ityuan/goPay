package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/trade/domain"
	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/payment/contract"
)

const (
	refundWorkerLeaseSeconds = 90
	refundRetryBaseSeconds   = 30
	refundRetryMaxSeconds    = 3600
)

var errRefundLeaseLost = errors.New("refund worker lease lost")

func refundRetryDelaySeconds(attempts int) int {
	if attempts < 1 {
		attempts = 1
	}
	delay := refundRetryBaseSeconds
	for i := 1; i < attempts && delay < refundRetryMaxSeconds; i++ {
		delay *= 2
	}
	if delay > refundRetryMaxSeconds {
		return refundRetryMaxSeconds
	}
	return delay
}

func refundErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	runes := []rune(message)
	if len(runes) > 500 {
		message = string(runes[:500])
	}
	return message
}

func (rt *Runtime) workRefund(ctx context.Context) error {
	return rt.workRefundEvent(ctx, "")
}

// workRefundEvent shares the production worker path while allowing integration
// tests to target one refund without consuming unrelated due work.
func (rt *Runtime) workRefundEvent(ctx context.Context, onlyRefundNo string) error {
	leaseToken, err := auth.Random(24)
	if err != nil {
		return err
	}

	tx, err := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var refundNo, bizNo, payNo, merchantRefundNo, idempotencyKey string
	var reason, currency, state, providerRefundNo string
	var merchantID, channelID uint64
	var amount int64
	err = tx.QueryRowContext(ctx, `SELECT refund_no,biz_no,pay_no,merchant_id,channel_id,
		merchant_refund_no,idempotency_key,amount,currency,reason,status,provider_refund_no
		FROM refund_order
		WHERE status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS')
		  AND (?='' OR refund_no=?)
		  AND next_at<=UTC_TIMESTAMP(6)
		ORDER BY next_at,refund_no
		LIMIT 1 FOR UPDATE SKIP LOCKED`,
		onlyRefundNo, onlyRefundNo,
	).Scan(
		&refundNo, &bizNo, &payNo, &merchantID, &channelID,
		&merchantRefundNo, &idempotencyKey, &amount, &currency, &reason, &state,
		&providerRefundNo,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	result, err := tx.ExecContext(ctx, `UPDATE refund_order
		SET next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),
		    attempts=attempts+1,lease_token=?
		WHERE refund_no=? AND next_at<=UTC_TIMESTAMP(6)`,
		refundWorkerLeaseSeconds, leaseToken, refundNo,
	)
	if err != nil {
		return err
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if claimed != 1 {
		return errRefundLeaseLost
	}
	if err = tx.Commit(); err != nil {
		return err
	}

	retry := func(nextState string, cause error) error {
		return rt.retryRefund(ctx, refundNo, leaseToken, nextState, cause)
	}
	updateClaimed := func(query string, args ...any) error {
		persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancelPersist()
		res, updateErr := rt.DB.ExecContext(persistCtx, query, args...)
		if updateErr != nil {
			return updateErr
		}
		n, updateErr := res.RowsAffected()
		if updateErr != nil {
			return updateErr
		}
		if n != 1 {
			return errRefundLeaseLost
		}
		return nil
	}

	var successAt time.Time
	if state != "PROVIDER_SUCCESS" {
		original, loadErr := attempt(ctx, rt.DB, bizNo)
		if loadErr != nil {
			return retry(state, loadErr)
		}
		if original.PayNo != payNo || original.State != domain.Succeeded {
			return retry(state, errors.New("refund original payment is not the successful current attempt"))
		}

		var notifyURL string
		if loadErr = rt.DB.QueryRowContext(ctx,
			"SELECT notify_url FROM biz_order_request WHERE biz_no=? AND merchant_id=?",
			bizNo, merchantID,
		).Scan(&notifyURL); loadErr != nil {
			return retry(state, loadErr)
		}
		if rt.Execution.Conn == nil {
			return retry("UNKNOWN", errors.New("channel execution service unavailable"))
		}

		action := "exec.refund.create"
		if state == "PROCESSING" || state == "UNKNOWN" {
			action = "exec.refund.query"
		}
		var providerResult contract.RefundResult
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		loadErr = rt.Execution.Call(callCtx, action, map[string]any{
			"pay_no": payNo, "refund_no": refundNo, "amount": amount,
			"reason": reason, "notify_url": notifyURL,
		}, &providerResult)
		cancel()
		if loadErr != nil {
			return retry("UNKNOWN", loadErr)
		}
		if providerResult.RefundNo != refundNo ||
			providerResult.Amount != amount || providerResult.Currency != currency {
			return retry("UNKNOWN", errors.New("provider refund fact mismatch"))
		}

		switch providerResult.Status {
		case contract.RefundProcessing:
			return retry("PROCESSING", nil)
		case contract.RefundUnknown:
			return retry("UNKNOWN", nil)
		case contract.RefundFailed:
			updateErr := updateClaimed(`UPDATE refund_order
				SET status='FAILED',last_error='provider reported refund closed',
				    next_at=UTC_TIMESTAMP(6),lease_token=''
				WHERE refund_no=? AND lease_token=?
				  AND status IN ('CREATED','PROCESSING','UNKNOWN')`,
				refundNo, leaseToken,
			)
			if updateErr != nil && !errors.Is(updateErr, errRefundLeaseLost) {
				return retry("UNKNOWN", updateErr)
			}
			return updateErr
		case contract.RefundSuccess:
			if providerResult.SuccessAt.IsZero() || providerResult.ProviderRefundNo == "" {
				return retry("UNKNOWN", errors.New("provider success evidence incomplete"))
			}
			providerRefundNo = providerResult.ProviderRefundNo
			successAt = providerResult.SuccessAt.UTC().Truncate(time.Microsecond)
			err = updateClaimed(`UPDATE refund_order
				SET status='PROVIDER_SUCCESS',provider_refund_no=?,success_at=?,
				    last_error='',next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6))
				WHERE refund_no=? AND lease_token=?
				  AND status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS')`,
				providerRefundNo, successAt, refundWorkerLeaseSeconds, refundNo, leaseToken,
			)
			if err != nil {
				if errors.Is(err, errRefundLeaseLost) {
					return err
				}
				return retry("UNKNOWN", err)
			}
		default:
			return retry("UNKNOWN", fmt.Errorf("unrecognized provider refund status %q", providerResult.Status))
		}
	} else {
		if err = rt.DB.QueryRowContext(ctx,
			"SELECT success_at FROM refund_order WHERE refund_no=? AND lease_token=?",
			refundNo, leaseToken,
		).Scan(&successAt); err != nil {
			return retry("PROVIDER_SUCCESS", err)
		}
	}

	if rt.Ledger.Conn == nil {
		return retry("PROVIDER_SUCCESS", errors.New("ledger service unavailable"))
	}
	var posted struct {
		Status string `json:"status"`
	}
	ledgerCtx, cancelLedger := context.WithTimeout(ctx, 12*time.Second)
	err = rt.Ledger.Call(ledgerCtx, "ledger.post-refund", map[string]any{
		"refund_no": refundNo, "idempotency_key": idempotencyKey,
		"pay_no": payNo, "biz_no": bizNo, "merchant_id": merchantID,
		"channel_id": channelID, "amount": amount, "currency": currency,
		"provider_refund_no": providerRefundNo, "occurred_at": successAt,
	}, &posted)
	cancelLedger()
	if err != nil || posted.Status != "POSTED" {
		if err == nil {
			err = errors.New("refund ledger posting not confirmed")
		}
		return retry("PROVIDER_SUCCESS", err)
	}

	finishCtx, cancelFinish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelFinish()
	finishTx, err := rt.DB.BeginTx(finishCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return retry("PROVIDER_SUCCESS", err)
	}
	defer finishTx.Rollback()

	var notifyURL, merchantOrder string
	if err = finishTx.QueryRowContext(finishCtx,
		"SELECT notify_url,merchant_order_no FROM biz_order_request WHERE biz_no=? AND merchant_id=?",
		bizNo, merchantID,
	).Scan(&notifyURL, &merchantOrder); err != nil {
		_ = finishTx.Rollback()
		return retry("PROVIDER_SUCCESS", err)
	}

	update, err := finishTx.ExecContext(finishCtx, `UPDATE refund_order
		SET status='SUCCESS',last_error='',next_at=UTC_TIMESTAMP(6),lease_token=''
		WHERE refund_no=? AND status='PROVIDER_SUCCESS' AND lease_token=?`,
		refundNo, leaseToken,
	)
	if err != nil {
		_ = finishTx.Rollback()
		return retry("PROVIDER_SUCCESS", err)
	}
	updated, err := update.RowsAffected()
	if err != nil {
		_ = finishTx.Rollback()
		return retry("PROVIDER_SUCCESS", err)
	}
	if updated != 1 {
		return errRefundLeaseLost
	}

	eventID := refundNo + ":refunded"
	payload, err := json.Marshal(map[string]any{
		"event_id": eventID, "event_type": "payment.refunded", "occurred_at": successAt,
		"data": map[string]any{
			"order_no": bizNo, "payment_no": payNo, "merchant_order_no": merchantOrder,
			"merchant_refund_no": merchantRefundNo, "refund_no": refundNo,
			"amount": amount, "currency": currency, "status": "SUCCESS",
		},
	})
	if err != nil {
		_ = finishTx.Rollback()
		return retry("PROVIDER_SUCCESS", err)
	}
	if _, err = finishTx.ExecContext(finishCtx, `INSERT INTO merchant_notify_delivery
		(event_id,merchant_id,biz_no,notify_url,payload,next_at)
		VALUES(?,?,?,?,?,UTC_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE event_id=event_id`,
		eventID, merchantID, bizNo, notifyURL, string(payload),
	); err != nil {
		_ = finishTx.Rollback()
		return retry("PROVIDER_SUCCESS", err)
	}
	if err = finishTx.Commit(); err != nil {
		// The commit outcome may be unknown. retryRefund is fenced by the
		// lease token and never downgrades a terminal SUCCESS/FAILED record.
		return retry("PROVIDER_SUCCESS", err)
	}
	return nil
}

func (rt *Runtime) retryRefund(ctx context.Context, refundNo, leaseToken, nextState string, cause error) error {
	retryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	tx, err := rt.DB.BeginTx(retryCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var currentState, currentToken string
	var attempts int
	if err = tx.QueryRowContext(retryCtx,
		"SELECT status,lease_token,attempts FROM refund_order WHERE refund_no=? FOR UPDATE",
		refundNo,
	).Scan(&currentState, &currentToken, &attempts); err != nil {
		return err
	}
	if currentState == "SUCCESS" || currentState == "FAILED" {
		if err = tx.Commit(); err != nil {
			return err
		}
		return cause
	}
	if currentToken != leaseToken {
		return errRefundLeaseLost
	}
	if currentState == "PROVIDER_SUCCESS" && nextState != "PROVIDER_SUCCESS" {
		nextState = "PROVIDER_SUCCESS"
	}

	_, err = tx.ExecContext(retryCtx, `UPDATE refund_order
		SET status=?,next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),
		    last_error=?,lease_token=''
		WHERE refund_no=? AND lease_token=?`,
		nextState, refundRetryDelaySeconds(attempts), refundErrorMessage(cause),
		refundNo, leaseToken,
	)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return cause
}
