package wechat

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

func encryptTransferName(key *rsa.PublicKey, name string) (string, error) {
	if key == nil || strings.TrimSpace(name) == "" {
		return "", errors.New("WeChat transfer public key and recipient name required")
	}
	ciphertext, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, key, []byte(name), nil)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

type TransferSceneReportInfo struct {
	InfoType    string `json:"info_type"`
	InfoContent string `json:"info_content"`
}

func (n Native) transferSceneInfos() []TransferSceneReportInfo {
	if len(n.TransferSceneReportInfos) > 0 {
		return n.TransferSceneReportInfos
	}
	if n.TransferSceneInfoType != "" && n.TransferSceneInfoContent != "" {
		return []TransferSceneReportInfo{{InfoType: n.TransferSceneInfoType, InfoContent: n.TransferSceneInfoContent}}
	}
	return nil
}

func validTransferSceneInfos(infos []TransferSceneReportInfo) bool {
	if len(infos) == 0 || len(infos) > 10 {
		return false
	}
	for _, info := range infos {
		if strings.TrimSpace(info.InfoType) == "" || len([]rune(info.InfoType)) > 15 || strings.TrimSpace(info.InfoContent) == "" || len([]rune(info.InfoContent)) > 32 {
			return false
		}
	}
	return true
}

func transferTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02T15:04:05+08:00", raw); err == nil {
		return t
	}
	return time.Time{}
}

func (n Native) CreateTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult, error) {
	if t.TransferNo == "" || len(t.TransferNo) > 32 || !regexpAlphaNumeric.MatchString(t.TransferNo) ||
		t.AccountType != "WECHAT_OPENID" || strings.TrimSpace(t.Account) == "" || len(t.Account) > 64 ||
		strings.TrimSpace(t.AccountName) == "" || len(t.AccountName) > 128 || t.Amount <= 0 || t.Currency != "CNY" ||
		strings.TrimSpace(t.Reason) == "" || len([]rune(t.Reason)) > 32 ||
		n.TransferSceneID == "" || len(n.TransferSceneID) > 36 || !validTransferSceneInfos(n.transferSceneInfos()) {
		return contract.TransferResult{}, errors.New("invalid WeChat merchant transfer configuration or beneficiary")
	}
	encryptedName, err := encryptTransferName(n.PlatformKey, t.AccountName)
	if err != nil {
		return contract.TransferResult{}, err
	}
	body := map[string]any{
		"appid":                       n.AppID,
		"out_bill_no":                 t.TransferNo,
		"transfer_scene_id":           n.TransferSceneID,
		"openid":                      t.Account,
		"user_name":                   encryptedName,
		"transfer_amount":             t.Amount,
		"transfer_remark":             t.Reason,
		"transfer_scene_report_infos": n.transferSceneInfos(),
	}
	code, raw, err := n.requestSerial(ctx, "POST", "/v3/fund-app/mch-transfer/transfer-bills", body, n.PlatformKeyID)
	if err != nil {
		return contract.TransferResult{}, err
	}
	if code != 200 {
		return contract.TransferResult{}, errors.New("WeChat transfer request not accepted")
	}
	return n.transferFact(t, raw)
}

func (n Native) QueryTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult, error) {
	if t.TransferNo == "" || len(t.TransferNo) > 32 || !regexpAlphaNumeric.MatchString(t.TransferNo) || t.AccountType != "WECHAT_OPENID" || t.Amount <= 0 || t.Currency != "CNY" {
		return contract.TransferResult{}, errors.New("invalid WeChat transfer query")
	}
	path := "/v3/fund-app/mch-transfer/transfer-bills/out-bill-no/" + url.PathEscape(t.TransferNo)
	code, raw, err := n.requestSerial(ctx, "GET", path, nil, n.PlatformKeyID)
	if err != nil {
		return contract.TransferResult{}, err
	}
	if code != 200 {
		return contract.TransferResult{}, errors.New("WeChat transfer query not confirmed")
	}
	return n.transferFact(t, raw)
}

func (n Native) transferFact(t contract.TransferOrder, raw []byte) (contract.TransferResult, error) {
	var v struct {
		OutBillNo      string `json:"out_bill_no"`
		TransferBillNo string `json:"transfer_bill_no"`
		State          string `json:"state"`
		PackageInfo    string `json:"package_info"`
		FailReason     string `json:"fail_reason"`
		UpdateTime     string `json:"update_time"`
		TransferAmount int64  `json:"transfer_amount"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return contract.TransferResult{}, err
	}
	if v.OutBillNo != t.TransferNo {
		return contract.TransferResult{}, errors.New("WeChat transfer fact mismatch")
	}
	// A signed terminal failure also releases the Ledger hold. Validate the
	// amount on every state before allowing any state change.
	if v.TransferAmount <= 0 || v.TransferAmount != t.Amount {
		return contract.TransferResult{}, errors.New("WeChat transfer amount mismatch")
	}
	out := contract.TransferResult{TransferNo: t.TransferNo, ProviderTransferNo: v.TransferBillNo, ProviderState: v.State, PackageInfo: v.PackageInfo, FailureReason: v.FailReason, Status: contract.TransferUnknown}
	switch v.State {
	case "SUCCESS":
		out.SuccessAt = transferTime(v.UpdateTime)
		if out.SuccessAt.IsZero() || out.ProviderTransferNo == "" {
			return contract.TransferResult{}, errors.New("WeChat transfer success evidence incomplete")
		}
		out.Status = contract.TransferSuccess
		out.BeneficiaryVerified = true
	case "WAIT_USER_CONFIRM":
		if out.PackageInfo == "" {
			return contract.TransferResult{}, errors.New("WeChat transfer confirmation package missing")
		}
		out.Status = contract.TransferWaitUserConfirm
	case "ACCEPTED", "PROCESSING", "TRANSFERING", "CANCELING":
		out.Status = contract.TransferProcessing
	case "FAIL":
		out.Status = contract.TransferFailed
	case "CANCELLED":
		out.Status = contract.TransferCancelled
	default:
		out.Status = contract.TransferUnknown
	}
	return out, nil
}

var regexpAlphaNumeric = regexp.MustCompile(`^[A-Za-z0-9]{6,32}$`)

func (n Native) TransferReady() bool {
	return n.TransferSceneID != "" && len(n.TransferSceneID) <= 36 && validTransferSceneInfos(n.transferSceneInfos()) && n.PlatformKey != nil && n.PlatformKeyID != "" && n.PrivateKey != nil && n.AppID != "" && n.MchID != ""
}

var _ contract.TransferAdapter = Native{}
