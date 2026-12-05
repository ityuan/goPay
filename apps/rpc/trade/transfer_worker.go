package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	transferWorkerLeaseSeconds = 90
	transferRetrySeconds       = 30
)

type transferWork struct {
	TransferNo         string
	MerchantID         uint64
	MerchantTransferNo string
	BeneficiaryRef     string
	BeneficiaryID      uint64
	BeneficiaryVersion uint64
	ChannelID          uint64
	ProviderCode       string
	AccountType        string
	Amount             int64
	Currency           string
	Reason             string
	State              string
	Version            uint64
	PayoutBatchNo      string
}

func (rt *Runtime) transferExecutionEnabled(ctx context.Context) (bool, error) {
	var items []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := rt.System.Call(ctx, "config.list", struct{}{}, &items); err != nil {
		return false, err
	}
	for _, item := range items {
		if item.Key == "transfer.enabled" {
			var enabled bool
			if err := json.Unmarshal(item.Value, &enabled); err != nil {
				return false, err
			}
			return enabled, nil
		}
	}
	return false, nil
}

func (rt *Runtime) workTransfer(ctx context.Context) error {
	if rt.System.Conn == nil {
		return nil
	}
	enabled, err := rt.transferExecutionEnabled(ctx)
	if err != nil {
		return err
	}
	// The kill switch blocks new dispatches only. In-flight provider queries and
	// Ledger settlement/release must continue so funds can reach a safe terminal state.
	return rt.workTransferEventWithPolicy(ctx, "", enabled)
}

func (rt *Runtime) workTransferEvent(ctx context.Context, onlyTransferNo string) error {
	return rt.workTransferEventWithPolicy(ctx, onlyTransferNo, true)
}

func (rt *Runtime) workTransferEventWithPolicy(ctx context.Context, onlyTransferNo string, allowNewDispatch bool) error {
	token, err := auth.Random(24)
	if err != nil {
		return err
	}
	tx, err := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var w transferWork
	err = tx.QueryRowContext(ctx, "SELECT transfer_no,merchant_id,merchant_transfer_no,beneficiary_ref,beneficiary_id,beneficiary_version,channel_id,provider_code,account_type,amount,currency,reason,state,version,COALESCE(payout_batch_no,'') FROM trade_transfer_request WHERE state IN ('REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN') AND beneficiary_id IS NOT NULL AND next_at<=UTC_TIMESTAMP(6) AND (?='' OR transfer_no=?) AND (?=1 OR state<>'REVIEWED_WAITING_EXECUTOR') ORDER BY next_at,transfer_no LIMIT 1 FOR UPDATE SKIP LOCKED", onlyTransferNo, onlyTransferNo, allowNewDispatch).Scan(&w.TransferNo, &w.MerchantID, &w.MerchantTransferNo, &w.BeneficiaryRef, &w.BeneficiaryID, &w.BeneficiaryVersion, &w.ChannelID, &w.ProviderCode, &w.AccountType, &w.Amount, &w.Currency, &w.Reason, &w.State, &w.Version, &w.PayoutBatchNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE trade_transfer_request SET next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),attempts=attempts+1,lease_token=? WHERE transfer_no=? AND next_at<=UTC_TIMESTAMP(6)", transferWorkerLeaseSeconds, token, w.TransferNo)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return nil
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return rt.processTransfer(ctx, w, token)
}

func (rt *Runtime) processTransfer(ctx context.Context, w transferWork, lease string) error {
	if w.State == "REVIEWED_WAITING_EXECUTOR" {
		if rt.Ledger.Conn == nil {
			return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", errors.New("ledger service unavailable"))
		}
		var prepared map[string]string
		err := rt.Ledger.Call(ctx, "ledger.merchant-payout.prepare", map[string]any{"batch_no": w.TransferNo, "idempotency_key": "tr_" + w.TransferNo, "merchant_id": w.MerchantID, "amount": w.Amount, "currency": w.Currency}, &prepared)
		if err != nil {
			if status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.InvalidArgument {
				return rt.failTransferBeforeDispatch(ctx, w, lease, err)
			}
			return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", err)
		}
		if prepared["status"] == "FAILED" {
			w.PayoutBatchNo = w.TransferNo
			return rt.persistTransferResult(ctx, w, lease, "FAILED", contract.TransferResult{TransferNo: w.TransferNo, ProviderState: "NOT_DISPATCHED"}, errors.New("Ledger payout hold was already released"))
		}
		if prepared["status"] == "PAID" {
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", errors.New("Ledger payout already marked paid; reconcile provider transfer"))
		}
		if prepared["status"] != "PREPARED" {
			return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", errors.New("Ledger payout hold state is not PREPARED"))
		}
		w.PayoutBatchNo = w.TransferNo
		account, err := rt.transferBeneficiarySnapshot(ctx, w)
		if err != nil {
			return rt.failTransferAfterHold(ctx, w, lease, err)
		}
		if rt.Execution.Conn == nil {
			return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", errors.New("channel execution service unavailable"))
		}
		reserve := map[string]any{"transfer_no": w.TransferNo, "merchant_id": w.MerchantID, "channel_id": w.ChannelID, "amount": w.Amount, "currency": w.Currency, "provider_code": w.ProviderCode, "account_type": w.AccountType, "account": account.Account, "account_name": account.AccountName, "reason": w.Reason}
		var reserved map[string]string
		if err = rt.Execution.Call(ctx, "transfer.reserve", reserve, &reserved); err != nil {
			if status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.InvalidArgument || status.Code(err) == codes.Unimplemented {
				return rt.failTransferAfterHold(ctx, w, lease, err)
			}
			return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", err)
		}
		var result contract.TransferResult
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = rt.Execution.Call(callCtx, "transfer.create", map[string]string{"transfer_no": w.TransferNo}, &result)
		cancel()
		if err != nil {
			// The channel service may observe the kill switch after the Worker claimed
			// this item. No dispatch marker was written, so retain the reviewed state
			// and retry the same idempotent reservation after the switch is re-enabled.
			if status.Code(err) == codes.FailedPrecondition && strings.Contains(err.Error(), "transfer execution disabled") {
				return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", err)
			}
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", err)
		}
		return rt.applyTransferProviderResult(ctx, w, lease, result)
	}
	if rt.Execution.Conn == nil {
		return rt.retryTransfer(ctx, w, lease, w.State, errors.New("channel execution service unavailable"))
	}
	var result contract.TransferResult
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err := rt.Execution.Call(callCtx, "transfer.query", map[string]string{"transfer_no": w.TransferNo}, &result)
	cancel()
	if err != nil {
		return rt.retryTransfer(ctx, w, lease, "UNKNOWN", err)
	}
	return rt.applyTransferProviderResult(ctx, w, lease, result)
}

type transferBeneficiaryPlain struct {
	Account     string `json:"account"`
	AccountName string `json:"account_name"`
}

func (rt *Runtime) transferBeneficiarySnapshot(ctx context.Context, w transferWork) (transferBeneficiaryPlain, error) {
	var out transferBeneficiaryPlain
	var accountCipher, nameCipher string
	var version uint64
	var statusValue string
	err := rt.DB.QueryRowContext(ctx, "SELECT account_cipher,COALESCE(account_name_cipher,''),version,status FROM trade_transfer_beneficiary WHERE id=? AND merchant_id=? AND beneficiary_ref=?", w.BeneficiaryID, w.MerchantID, w.BeneficiaryRef).Scan(&accountCipher, &nameCipher, &version, &statusValue)
	if err != nil {
		return out, err
	}
	if statusValue != "ACTIVE" || version != w.BeneficiaryVersion {
		return out, status.Error(codes.FailedPrecondition, "beneficiary changed or revoked after transfer request")
	}
	if len(rt.Key) != 32 {
		return out, status.Error(codes.FailedPrecondition, "trade encryption key unavailable")
	}
	if nameCipher != "" {
		accountPlain, openErr := secret.Open(rt.Key, accountCipher, []byte(fmt.Sprintf("%d:%s:%s:account", w.MerchantID, w.BeneficiaryRef, w.ProviderCode)))
		if openErr != nil {
			return out, openErr
		}
		defer clear(accountPlain)
		namePlain, openErr := secret.Open(rt.Key, nameCipher, []byte(fmt.Sprintf("%d:%s:%s:name", w.MerchantID, w.BeneficiaryRef, w.ProviderCode)))
		if openErr != nil {
			return out, openErr
		}
		defer clear(namePlain)
		out.Account = string(accountPlain)
		out.AccountName = string(namePlain)
		if out.Account == "" || out.AccountName == "" {
			return transferBeneficiaryPlain{}, errors.New("decrypted beneficiary snapshot is incomplete")
		}
		return out, nil
	}
	// Compatibility for beneficiary rows written by the first development
	// revision, where account and name shared one encrypted JSON payload.
	legacyPlain, openErr := secret.Open(rt.Key, accountCipher, []byte(fmt.Sprintf("%d:%s:%s", w.MerchantID, w.BeneficiaryRef, w.ProviderCode)))
	if openErr != nil {
		return out, openErr
	}
	defer clear(legacyPlain)
	openErr = json.Unmarshal(legacyPlain, &out)
	if openErr != nil {
		return out, openErr
	}
	if out.Account == "" || out.AccountName == "" {
		return transferBeneficiaryPlain{}, errors.New("decrypted beneficiary snapshot is incomplete")
	}
	return out, nil
}

func (rt *Runtime) applyTransferProviderResult(ctx context.Context, w transferWork, lease string, result contract.TransferResult) error {
	if result.TransferNo != w.TransferNo {
		return rt.retryTransfer(ctx, w, lease, "UNKNOWN", errors.New("provider transfer number mismatch"))
	}
	switch result.Status {
	case contract.TransferSuccess:
		if result.ProviderTransferNo == "" {
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", errors.New("provider success reference missing"))
		}
		paidAt := result.SuccessAt
		if paidAt.IsZero() {
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", errors.New("provider success time missing; refusing to fabricate settlement time"))
		}
		if rt.Ledger.Conn == nil {
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", errors.New("ledger service unavailable"))
		}
		var confirmed map[string]string
		if err := rt.Ledger.Call(ctx, "ledger.merchant-payout.confirm", map[string]any{"batch_no": w.TransferNo, "bank_reference": result.ProviderTransferNo, "paid_at": paidAt}, &confirmed); err != nil {
			return rt.retryTransfer(ctx, w, lease, "UNKNOWN", err)
		}
		return rt.persistTransferResult(ctx, w, lease, "SUCCESS", result, nil)
	case contract.TransferFailed, contract.TransferCancelled:
		if rt.Ledger.Conn == nil {
			return rt.retryTransfer(ctx, w, lease, w.State, errors.New("ledger service unavailable; provider failure cannot release payout hold"))
		}
		failure := strings.TrimSpace(result.FailureReason)
		if failure == "" {
			failure = strings.TrimSpace(result.FailureCode)
		}
		if failure == "" {
			failure = strings.TrimSpace(result.ProviderState)
		}
		if failure == "" {
			failure = "provider reported transfer failure"
		}
		var failed map[string]string
		if err := rt.Ledger.Call(ctx, "ledger.merchant-payout.fail", map[string]string{"batch_no": w.TransferNo, "reason": transferEventReason("FAILED", failure)}, &failed); err != nil {
			return rt.retryTransfer(ctx, w, lease, w.State, err)
		}
		return rt.persistTransferResult(ctx, w, lease, "FAILED", result, errors.New(failure))
	case contract.TransferWaitUserConfirm:
		return rt.persistTransferResult(ctx, w, lease, "WAIT_USER_CONFIRM", result, nil)
	case contract.TransferProcessing:
		return rt.persistTransferResult(ctx, w, lease, "EXECUTING", result, nil)
	default:
		return rt.persistTransferResult(ctx, w, lease, "UNKNOWN", result, nil)
	}
}

func (rt *Runtime) persistTransferResult(ctx context.Context, w transferWork, lease, state string, result contract.TransferResult, cause error) error {
	msg := ""
	if cause != nil {
		msg = cause.Error()
	}
	if runes := []rune(msg); len(runes) > 500 {
		msg = string(runes[:500])
	}
	nextAt := time.Now().UTC().Add(transferRetrySeconds * time.Second)
	if state == "SUCCESS" || state == "FAILED" {
		nextAt = time.Now().UTC()
	}
	hash := sha256.Sum256([]byte(w.TransferNo + ":" + state + ":" + strconv.FormatUint(w.Version+1, 10)))
	requestKey := "tw_" + hex.EncodeToString(hash[:16])
	tx, err := rt.DB.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var currentVersion uint64
	var currentState string
	if err = tx.QueryRowContext(ctx, "SELECT version,state FROM trade_transfer_request WHERE transfer_no=? AND lease_token=? FOR UPDATE", w.TransferNo, lease).Scan(&currentVersion, &currentState); err != nil {
		return err
	}
	if currentVersion != w.Version || currentState != w.State {
		return status.Error(codes.Aborted, "transfer changed during provider query")
	}
	verification := "PENDING"
	if result.BeneficiaryVerified {
		verification = "VERIFIED"
	} else if state == "FAILED" {
		verification = "UNVERIFIED"
	}
	_, err = tx.ExecContext(ctx, "UPDATE trade_transfer_request SET state=?,payout_batch_no=IF(?='',payout_batch_no,?),provider_ref=IF(?='',provider_ref,?),provider_state=IF(?='',provider_state,?),provider_package=IF(?='',provider_package,?),verification_status=?,last_error=?,version=version+1,next_at=?,lease_token='' WHERE transfer_no=? AND lease_token=?", state, w.PayoutBatchNo, w.PayoutBatchNo, result.ProviderTransferNo, result.ProviderTransferNo, result.ProviderState, result.ProviderState, result.PackageInfo, nullTransferText(result.PackageInfo), verification, msg, nextAt, w.TransferNo, lease)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO trade_transfer_event(transfer_no,request_key,actor_id,action,reason,resulting_state,resulting_version) VALUES(?,?,?,?,?,?,?)", w.TransferNo, requestKey, "transfer-worker", "provider_"+strings.ToLower(state), transferEventReason(state, msg), state, w.Version+1)
	if err != nil {
		return err
	}
	if result.BeneficiaryVerified {
		if _, err = tx.ExecContext(ctx, "UPDATE trade_transfer_beneficiary SET verification_status='VERIFIED' WHERE id=? AND merchant_id=?", w.BeneficiaryID, w.MerchantID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (rt *Runtime) retryTransfer(ctx context.Context, w transferWork, lease, state string, cause error) error {
	msg := transferEventReason(state, "")
	if cause != nil {
		msg = transferEventReason(state, cause.Error())
	}
	next := time.Now().UTC().Add(transferRetrySeconds * time.Second)
	tx, err := rt.DB.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version uint64
	var currentState string
	if err = tx.QueryRowContext(context.WithoutCancel(ctx), "SELECT version,state FROM trade_transfer_request WHERE transfer_no=? AND lease_token=? FOR UPDATE", w.TransferNo, lease).Scan(&version, &currentState); err != nil {
		return err
	}
	if version != w.Version || currentState != w.State {
		return status.Error(codes.Aborted, "transfer changed before retry scheduling")
	}
	hash := sha256.Sum256([]byte(w.TransferNo + ":retry:" + state + ":" + strconv.FormatUint(version+1, 10)))
	requestKey := "tw_" + hex.EncodeToString(hash[:16])
	if _, err = tx.ExecContext(context.WithoutCancel(ctx), "UPDATE trade_transfer_request SET state=?,payout_batch_no=IF(?='',payout_batch_no,?),last_error=?,next_at=?,lease_token='',version=version+1 WHERE transfer_no=? AND lease_token=?", state, w.PayoutBatchNo, w.PayoutBatchNo, msg, next, w.TransferNo, lease); err != nil {
		return err
	}
	if _, err = tx.ExecContext(context.WithoutCancel(ctx), "INSERT INTO trade_transfer_event(transfer_no,request_key,actor_id,action,reason,resulting_state,resulting_version) VALUES(?,?,?,?,?,?,?)", w.TransferNo, requestKey, "transfer-worker", "retry", msg, state, version+1); err != nil {
		return err
	}
	return tx.Commit()
}

func (rt *Runtime) failTransferBeforeDispatch(ctx context.Context, w transferWork, lease string, cause error) error {
	msg := transferEventReason("FAILED", cause.Error())
	return rt.persistTransferResult(ctx, w, lease, "FAILED", contract.TransferResult{TransferNo: w.TransferNo, ProviderState: "NOT_DISPATCHED"}, errors.New(msg))
}

func (rt *Runtime) failTransferAfterHold(ctx context.Context, w transferWork, lease string, cause error) error {
	if rt.Ledger.Conn == nil {
		return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", errors.New("ledger service unavailable; prepared payout hold must be released before provider dispatch"))
	}
	var out map[string]string
	if err := rt.Ledger.Call(context.WithoutCancel(ctx), "ledger.merchant-payout.fail", map[string]string{"batch_no": w.TransferNo, "reason": transferEventReason("FAILED", cause.Error())}, &out); err != nil {
		return rt.retryTransfer(ctx, w, lease, "REVIEWED_WAITING_EXECUTOR", err)
	}
	return rt.persistTransferResult(ctx, w, lease, "FAILED", contract.TransferResult{TransferNo: w.TransferNo, ProviderState: "NOT_DISPATCHED"}, cause)
}

func nullTransferText(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func transferEventReason(state, message string) string {
	text := strings.TrimSpace(message)
	if text == "" {
		text = state
	}
	if runes := []rune(text); len(runes) > 256 {
		text = string(runes[:256])
	}
	return text
}
