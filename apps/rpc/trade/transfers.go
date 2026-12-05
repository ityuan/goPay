package trade

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type TransferRequest struct {
	MerchantID         uint64 `json:"merchant_id"`
	MerchantTransferNo string `json:"merchant_transfer_no"`
	BeneficiaryRef     string `json:"beneficiary_ref"`
	Amount             int64  `json:"amount"`
	Currency           string `json:"currency"`
	Reason             string `json:"reason"`
	ActorID            string `json:"actor_id"`
}
type transferRow struct {
	TransferNo         string    `json:"transfer_no"`
	MerchantID         uint64    `json:"merchant_id"`
	MerchantTransferNo string    `json:"merchant_transfer_no"`
	BeneficiaryRef     string    `json:"beneficiary_ref"`
	BeneficiaryID      uint64    `json:"beneficiary_id"`
	BeneficiaryVersion uint64    `json:"beneficiary_version"`
	ChannelID          uint64    `json:"channel_id"`
	ProviderCode       string    `json:"provider_code"`
	AccountType        string    `json:"account_type"`
	AccountMask        string    `json:"account_mask"`
	AccountNameMask    string    `json:"account_name_mask"`
	Amount             int64     `json:"amount"`
	Currency           string    `json:"currency"`
	Reason             string    `json:"reason"`
	Requester          string    `json:"requester"`
	State              string    `json:"state"`
	Version            uint64    `json:"version"`
	PayoutBatchNo      string    `json:"payout_batch_no"`
	ProviderRef        string    `json:"provider_ref"`
	ProviderState      string    `json:"provider_state"`
	ProviderPackage    string    `json:"provider_package,omitempty"`
	VerificationStatus string    `json:"verification_status"`
	LastError          string    `json:"last_error,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

const transferCols = "transfer_no,merchant_id,merchant_transfer_no,beneficiary_ref,beneficiary_id,beneficiary_version,channel_id,provider_code,account_type,account_mask,account_name_mask,amount,currency,reason,requester,state,version,COALESCE(payout_batch_no,''),provider_ref,provider_state,COALESCE(provider_package,''),verification_status,last_error,created_at,updated_at"

func scanTransfer(row interface{ Scan(...any) error }) (transferRow, error) {
	var v transferRow
	var beneficiaryID sql.NullInt64
	e := row.Scan(&v.TransferNo, &v.MerchantID, &v.MerchantTransferNo, &v.BeneficiaryRef, &beneficiaryID, &v.BeneficiaryVersion, &v.ChannelID, &v.ProviderCode, &v.AccountType, &v.AccountMask, &v.AccountNameMask, &v.Amount, &v.Currency, &v.Reason, &v.Requester, &v.State, &v.Version, &v.PayoutBatchNo, &v.ProviderRef, &v.ProviderState, &v.ProviderPackage, &v.VerificationStatus, &v.LastError, &v.CreatedAt, &v.UpdatedAt)
	if beneficiaryID.Valid {
		v.BeneficiaryID = uint64(beneficiaryID.Int64)
	}
	return v, e
}

// A transfer request binds an immutable, encrypted beneficiary snapshot. It
// remains REQUESTED until a different operator approves it; only the worker
// can reserve Ledger funds and call the provider execution adapter.
func (s Service) transferCreate(ctx context.Context, raw []byte) (any, error) {
	var q TransferRequest
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	q.Reason = strings.TrimSpace(q.Reason)
	if q.MerchantID == 0 || !orderCode.MatchString(q.MerchantTransferNo) || !orderCode.MatchString(q.BeneficiaryRef) || q.Amount <= 0 || q.Amount > 9007199254740991 || q.Currency != "CNY" || q.Reason == "" || len(q.Reason) > 256 || !notifyActorPattern.MatchString(q.ActorID) {
		return nil, rpcwire.Bad("invalid transfer request")
	}
	actor := q.ActorID
	q.ActorID = ""
	payload, e := json.Marshal(q)
	if e != nil {
		return nil, e
	}
	hash := sha256.Sum256(payload)
	q.ActorID = actor
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()

	// Resolve a retry before checking the current beneficiary status. An
	// already accepted request remains idempotent after the beneficiary is
	// later revoked; a new request must still use an active beneficiary.
	var existing []byte
	e = tx.QueryRowContext(ctx, "SELECT request_hash FROM trade_transfer_request WHERE merchant_id=? AND merchant_transfer_no=? FOR UPDATE", q.MerchantID, q.MerchantTransferNo).Scan(&existing)
	if e == nil {
		if !equalHash(existing, hash) {
			return nil, status.Error(codes.AlreadyExists, "transfer reference conflict")
		}
		v, scanErr := scanTransfer(tx.QueryRowContext(ctx, "SELECT "+transferCols+" FROM trade_transfer_request WHERE merchant_id=? AND merchant_transfer_no=?", q.MerchantID, q.MerchantTransferNo))
		if scanErr != nil {
			return nil, scanErr
		}
		return v, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return nil, e
	}

	// Serialize request creation with beneficiary revocation. Revoke takes the
	// same row lock before checking for outstanding transfers.
	var beneficiaryID, beneficiaryVersion, channelID uint64
	var providerCode, accountType, accountMask, accountNameMask, beneficiaryStatus string
	e = tx.QueryRowContext(ctx, "SELECT id,version,channel_id,provider_code,account_type,account_mask,account_name_mask,status FROM trade_transfer_beneficiary WHERE merchant_id=? AND beneficiary_ref=? FOR UPDATE", q.MerchantID, q.BeneficiaryRef).Scan(&beneficiaryID, &beneficiaryVersion, &channelID, &providerCode, &accountType, &accountMask, &accountNameMask, &beneficiaryStatus)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "active transfer beneficiary required")
	}
	if e != nil {
		return nil, e
	}
	if beneficiaryStatus != "ACTIVE" {
		return nil, status.Error(codes.FailedPrecondition, "active transfer beneficiary required")
	}
	if providerCode == "alipay" && (q.Amount < 10 || q.Amount > 10000000000 || len(q.Reason) > 200) {
		return nil, rpcwire.Bad("Alipay transfer amount or remark is outside provider limits")
	}
	if providerCode == "wechat" && len([]rune(q.Reason)) > 32 {
		return nil, rpcwire.Bad("WeChat transfer remark must not exceed 32 characters")
	}

	id := make([]byte, 15)
	if _, e = rand.Read(id); e != nil {
		return nil, e
	}
	no := "T" + hex.EncodeToString(id)
	_, e = tx.ExecContext(ctx, "INSERT INTO trade_transfer_request(transfer_no,merchant_id,merchant_transfer_no,request_hash,beneficiary_ref,beneficiary_id,beneficiary_version,channel_id,provider_code,account_type,account_mask,account_name_mask,amount,currency,reason,requester) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE transfer_no=transfer_no", no, q.MerchantID, q.MerchantTransferNo, hash[:], q.BeneficiaryRef, beneficiaryID, beneficiaryVersion, channelID, providerCode, accountType, accountMask, accountNameMask, q.Amount, q.Currency, q.Reason, q.ActorID)
	if e != nil {
		return nil, e
	}
	// The unique merchant reference also arbitrates concurrent requests that
	// arrived with different beneficiary row locks.
	if e = tx.QueryRowContext(ctx, "SELECT request_hash FROM trade_transfer_request WHERE merchant_id=? AND merchant_transfer_no=? FOR UPDATE", q.MerchantID, q.MerchantTransferNo).Scan(&existing); e != nil {
		return nil, e
	}
	if !equalHash(existing, hash) {
		return nil, status.Error(codes.AlreadyExists, "transfer reference conflict")
	}
	v, e := scanTransfer(tx.QueryRowContext(ctx, "SELECT "+transferCols+" FROM trade_transfer_request WHERE merchant_id=? AND merchant_transfer_no=?", q.MerchantID, q.MerchantTransferNo))
	if e != nil {
		return nil, e
	}
	return v, tx.Commit()
}

func transferTransition(state, action, requester, actor string) (string, bool) {
	switch action {
	case "review":
		if state == "REQUESTED" && actor != requester {
			return "REVIEWED_WAITING_EXECUTOR", true
		}
	case "reject":
		if state == "REQUESTED" && actor != requester {
			return "REJECTED", true
		}
	case "cancel":
		if state == "REQUESTED" {
			return "CANCELLED", true
		}
	}
	return state, false
}

func (s Service) transferProcess(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		TransferNo string `json:"transfer_no"`
		ActorID    string `json:"actor_id"`
		Action     string `json:"action"`
		Reason     string `json:"reason"`
		RequestKey string `json:"request_key"`
		Version    uint64 `json:"version"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	q.Reason = strings.TrimSpace(q.Reason)
	if !orderCode.MatchString(q.TransferNo) || len(q.TransferNo) > 64 || !notifyActorPattern.MatchString(q.ActorID) || !idemCode.MatchString(q.RequestKey) || q.Reason == "" || len(q.Reason) > 256 {
		return nil, rpcwire.Bad("invalid transfer operation")
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	v, e := scanTransfer(tx.QueryRowContext(ctx, "SELECT "+transferCols+" FROM trade_transfer_request WHERE transfer_no=? FOR UPDATE", q.TransferNo))
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "transfer not found")
	}
	if e != nil {
		return nil, e
	}
	var actor, action, reason, state string
	var version uint64
	e = tx.QueryRowContext(ctx, "SELECT actor_id,action,reason,resulting_state,resulting_version FROM trade_transfer_event WHERE transfer_no=? AND request_key=?", q.TransferNo, q.RequestKey).Scan(&actor, &action, &reason, &state, &version)
	if e == nil {
		if actor != q.ActorID || action != q.Action || reason != q.Reason || version != q.Version+1 {
			return nil, status.Error(codes.AlreadyExists, "transfer operation conflict")
		}
		return map[string]any{"state": state, "version": version}, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return nil, e
	}
	if v.Version != q.Version {
		return nil, status.Error(codes.Aborted, "transfer changed; reload")
	}
	if q.Action == "review" && v.BeneficiaryID == 0 {
		return nil, status.Error(codes.FailedPrecondition, "transfer request must be recreated with an encrypted beneficiary before review")
	}
	next, ok := transferTransition(v.State, q.Action, v.Requester, q.ActorID)
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, "invalid transfer transition or reviewer")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE trade_transfer_request SET state=?,version=version+1,next_at=IF(?='REVIEWED_WAITING_EXECUTOR',UTC_TIMESTAMP(6),next_at) WHERE transfer_no=?", next, next, q.TransferNo); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO trade_transfer_event(transfer_no,request_key,actor_id,action,reason,resulting_state,resulting_version) VALUES(?,?,?,?,?,?,?)", q.TransferNo, q.RequestKey, q.ActorID, q.Action, q.Reason, next, v.Version+1); e != nil {
		return nil, e
	}
	return map[string]any{"state": next, "version": v.Version + 1}, tx.Commit()
}

func (s Service) transferList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		State      string `json:"state"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.State != "PENDING" && q.State != "" && q.State != "REQUESTED" && q.State != "REVIEWED_WAITING_EXECUTOR" && q.State != "EXECUTING" && q.State != "WAIT_USER_CONFIRM" && q.State != "UNKNOWN" && q.State != "SUCCESS" && q.State != "FAILED" && q.State != "REJECTED" && q.State != "CANCELLED" {
		return nil, rpcwire.Bad("invalid transfer state")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT "+transferCols+" FROM trade_transfer_request WHERE (?=0 OR merchant_id=?) AND (?='' OR state=? OR (?='PENDING' AND state IN ('REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN'))) ORDER BY created_at DESC,transfer_no DESC LIMIT 200", q.MerchantID, q.MerchantID, q.State, q.State, q.State)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []transferRow{}
	for rows.Next() {
		v, e := scanTransfer(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) transferDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		TransferNo string `json:"transfer_no"`
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(q.TransferNo) || len(q.TransferNo) > 64 {
		return nil, rpcwire.Bad("invalid transfer")
	}
	v, e := scanTransfer(s.DB.QueryRowContext(ctx, "SELECT "+transferCols+" FROM trade_transfer_request WHERE transfer_no=? AND (?=0 OR merchant_id=?)", q.TransferNo, q.MerchantID, q.MerchantID))
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "transfer not found")
	}
	if e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT actor_id,action,reason,resulting_state,created_at FROM trade_transfer_event WHERE transfer_no=? ORDER BY id DESC LIMIT 200", v.TransferNo)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	events := []map[string]any{}
	for rows.Next() {
		var actor, action, reason, state string
		var at time.Time
		if e = rows.Scan(&actor, &action, &reason, &state, &at); e != nil {
			return nil, e
		}
		events = append(events, map[string]any{"actor_id": actor, "action": action, "reason": reason, "state": state, "created_at": at})
	}
	return map[string]any{"request": v, "events": events}, rows.Err()
}
