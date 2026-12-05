package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	beneficiaryRefPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)
	alipayUserIDPattern   = regexp.MustCompile(`^[0-9]{16,32}$`)
	wechatOpenIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

type BeneficiaryCreateRequest struct {
	MerchantID     uint64 `json:"merchant_id"`
	BeneficiaryRef string `json:"beneficiary_ref"`
	ChannelID      uint64 `json:"channel_id"`
	ProviderCode   string `json:"provider_code"`
	AccountType    string `json:"account_type"`
	Account        string `json:"account"`
	AccountName    string `json:"account_name"`
}

type BeneficiaryView struct {
	ID                 uint64    `json:"id"`
	MerchantID         uint64    `json:"merchant_id"`
	BeneficiaryRef     string    `json:"beneficiary_ref"`
	ChannelID          uint64    `json:"channel_id"`
	ProviderCode       string    `json:"provider_code"`
	AccountType        string    `json:"account_type"`
	AccountMask        string    `json:"account_mask"`
	AccountNameMask    string    `json:"account_name_mask"`
	Status             string    `json:"status"`
	VerificationStatus string    `json:"verification_status"`
	Version            uint64    `json:"version"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func maskBeneficiaryAccount(providerCode, accountType, account string) string {
	if providerCode == "alipay" && accountType == "ALIPAY_LOGONID" {
		if at := strings.IndexByte(account, '@'); at > 1 {
			return account[:1] + "***" + account[at:]
		}
		if len(account) > 7 {
			return account[:3] + "****" + account[len(account)-4:]
		}
	}
	if len(account) <= 8 {
		return "****"
	}
	return account[:4] + "****" + account[len(account)-4:]
}

func maskBeneficiaryName(name string) string {
	r := []rune(name)
	if len(r) == 0 {
		return ""
	}
	if len(r) == 1 {
		return string(r[0]) + "*"
	}
	return string(r[0]) + strings.Repeat("*", len(r)-1)
}

func validBeneficiary(q BeneficiaryCreateRequest) bool {
	if q.MerchantID == 0 || q.ChannelID == 0 || !beneficiaryRefPattern.MatchString(q.BeneficiaryRef) || strings.TrimSpace(q.AccountName) == "" || len([]rune(q.AccountName)) > 64 {
		return false
	}
	if q.ProviderCode == "alipay" {
		if len(q.AccountName) > 100 {
			return false
		}
		if q.AccountType == "ALIPAY_USERID" {
			return alipayUserIDPattern.MatchString(q.Account)
		}
		if q.AccountType == "ALIPAY_LOGONID" {
			return len(q.Account) >= 6 && len(q.Account) <= 100 && !strings.ContainsAny(q.Account, " \r\n")
		}
		return false
	}
	if q.ProviderCode == "wechat" {
		return len(q.AccountName) <= 128 && q.AccountType == "WECHAT_OPENID" && wechatOpenIDPattern.MatchString(q.Account)
	}
	return false
}

func (s Service) transferBeneficiaryCreate(ctx context.Context, raw []byte) (any, error) {
	var q BeneficiaryCreateRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	q.BeneficiaryRef = strings.TrimSpace(q.BeneficiaryRef)
	q.Account = strings.TrimSpace(q.Account)
	q.AccountName = strings.TrimSpace(q.AccountName)
	q.ProviderCode = strings.ToLower(strings.TrimSpace(q.ProviderCode))
	if !validBeneficiary(q) {
		return nil, rpcwire.Bad("invalid transfer beneficiary")
	}
	if len(s.Key) != 32 {
		return nil, status.Error(codes.FailedPrecondition, "trade encryption key unavailable")
	}
	canonical, err := json.Marshal(struct {
		MerchantID, ChannelID              uint64
		Ref, Provider, Type, Account, Name string
	}{q.MerchantID, q.ChannelID, q.BeneficiaryRef, q.ProviderCode, q.AccountType, q.Account, q.AccountName})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(canonical)
	accountPlain := []byte(q.Account)
	defer clear(accountPlain)
	namePlain := []byte(q.AccountName)
	defer clear(namePlain)
	accountCipher, err := secret.Seal(s.Key, accountPlain, []byte(fmt.Sprintf("%d:%s:%s:account", q.MerchantID, q.BeneficiaryRef, q.ProviderCode)))
	if err != nil {
		return nil, err
	}
	nameCipher, err := secret.Seal(s.Key, namePlain, []byte(fmt.Sprintf("%d:%s:%s:name", q.MerchantID, q.BeneficiaryRef, q.ProviderCode)))
	if err != nil {
		return nil, err
	}
	res, err := s.DB.ExecContext(ctx, "INSERT INTO trade_transfer_beneficiary(merchant_id,beneficiary_ref,request_hash,channel_id,provider_code,account_type,account_mask,account_cipher,account_name_cipher,account_name_mask,status,verification_status) VALUES(?,?,?,?,?,?,?,?,?,?,'ACTIVE','UNVERIFIED')", q.MerchantID, q.BeneficiaryRef, hash[:], q.ChannelID, q.ProviderCode, q.AccountType, maskBeneficiaryAccount(q.ProviderCode, q.AccountType, q.Account), accountCipher, nameCipher, maskBeneficiaryName(q.AccountName))
	if err != nil {
		var old BeneficiaryView
		var oldHash []byte
		scanErr := s.DB.QueryRowContext(ctx, "SELECT id,merchant_id,beneficiary_ref,request_hash,channel_id,provider_code,account_type,account_mask,account_name_mask,status,verification_status,version,created_at,updated_at FROM trade_transfer_beneficiary WHERE merchant_id=? AND beneficiary_ref=?", q.MerchantID, q.BeneficiaryRef).Scan(&old.ID, &old.MerchantID, &old.BeneficiaryRef, &oldHash, &old.ChannelID, &old.ProviderCode, &old.AccountType, &old.AccountMask, &old.AccountNameMask, &old.Status, &old.VerificationStatus, &old.Version, &old.CreatedAt, &old.UpdatedAt)
		if scanErr == nil {
			if len(oldHash) == 32 && string(oldHash) == string(hash[:]) {
				return old, nil
			}
			return nil, status.Error(codes.AlreadyExists, "beneficiary reference already used with different details")
		}
		return nil, err
	}
	if _, err = res.LastInsertId(); err != nil {
		return nil, err
	}
	return s.transferBeneficiaryGet(ctx, q.MerchantID, q.BeneficiaryRef)
}

func (s Service) transferBeneficiaryGet(ctx context.Context, merchantID uint64, ref string) (BeneficiaryView, error) {
	var v BeneficiaryView
	err := s.DB.QueryRowContext(ctx, "SELECT id,merchant_id,beneficiary_ref,channel_id,provider_code,account_type,account_mask,account_name_mask,status,verification_status,version,created_at,updated_at FROM trade_transfer_beneficiary WHERE merchant_id=? AND beneficiary_ref=?", merchantID, ref).Scan(&v.ID, &v.MerchantID, &v.BeneficiaryRef, &v.ChannelID, &v.ProviderCode, &v.AccountType, &v.AccountMask, &v.AccountNameMask, &v.Status, &v.VerificationStatus, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

func (s Service) transferBeneficiaryList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		Status     string `json:"status"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if q.Status != "" && q.Status != "ACTIVE" && q.Status != "REVOKED" {
		return nil, rpcwire.Bad("invalid beneficiary status")
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id,merchant_id,beneficiary_ref,channel_id,provider_code,account_type,account_mask,account_name_mask,status,verification_status,version,created_at,updated_at FROM trade_transfer_beneficiary WHERE (?=0 OR merchant_id=?) AND (?='' OR status=?) ORDER BY created_at DESC,id DESC LIMIT 500", q.MerchantID, q.MerchantID, q.Status, q.Status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BeneficiaryView{}
	for rows.Next() {
		var v BeneficiaryView
		if err = rows.Scan(&v.ID, &v.MerchantID, &v.BeneficiaryRef, &v.ChannelID, &v.ProviderCode, &v.AccountType, &v.AccountMask, &v.AccountNameMask, &v.Status, &v.VerificationStatus, &v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) transferBeneficiaryRevoke(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID     uint64 `json:"merchant_id"`
		BeneficiaryRef string `json:"beneficiary_ref"`
		Version        uint64 `json:"version"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if q.MerchantID == 0 || !beneficiaryRefPattern.MatchString(q.BeneficiaryRef) || q.Version == 0 {
		return nil, rpcwire.Bad("invalid beneficiary revoke")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var active int
	var version uint64
	err = tx.QueryRowContext(ctx, "SELECT (status='ACTIVE'),version FROM trade_transfer_beneficiary WHERE merchant_id=? AND beneficiary_ref=? FOR UPDATE", q.MerchantID, q.BeneficiaryRef).Scan(&active, &version)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "beneficiary not found")
	}
	if err != nil {
		return nil, err
	}
	if version != q.Version {
		return nil, status.Error(codes.Aborted, "beneficiary changed; reload")
	}
	if active == 0 {
		return map[string]bool{"ok": true}, tx.Commit()
	}
	var pending int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM trade_transfer_request WHERE beneficiary_id=(SELECT id FROM trade_transfer_beneficiary WHERE merchant_id=? AND beneficiary_ref=?) AND state IN ('REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN')", q.MerchantID, q.BeneficiaryRef).Scan(&pending); err != nil {
		return nil, err
	}
	if pending > 0 {
		return nil, status.Error(codes.FailedPrecondition, "beneficiary has an active transfer; cancel or resolve it first")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE trade_transfer_beneficiary SET status='REVOKED',version=version+1 WHERE merchant_id=? AND beneficiary_ref=?", q.MerchantID, q.BeneficiaryRef); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, tx.Commit()
}
