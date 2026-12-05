package alipay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/money"
	"github.com/ityuan/goPay/pkg/payment/contract"
)

var (
	transferCode         = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
	alipayTransferScenes = map[string]bool{
		"现金营销":    true,
		"企业退款":    true,
		"佣金报酬":    true,
		"业务结算":    true,
		"二手回收":    true,
		"公益补助":    true,
		"行政补贴和退款": true,
		"保险理赔":    true,
	}
)

func validTransferOrder(t contract.TransferOrder) bool {
	if !transferCode.MatchString(t.TransferNo) || t.Amount < 10 || t.Amount > 10000000000 || t.Currency != "CNY" ||
		strings.TrimSpace(t.Account) == "" || strings.TrimSpace(t.AccountName) == "" ||
		len(t.Account) > 100 || len(t.AccountName) > 100 ||
		strings.TrimSpace(t.Reason) == "" || len(t.Reason) > 200 {
		return false
	}
	return t.AccountType == "ALIPAY_USERID" || t.AccountType == "ALIPAY_LOGONID"
}

// CreateTransfer uses Alipay's unified single-transfer API. Transport errors
// are ambiguous: callers must query the same out_biz_no, never mint a new ID.
func (a Scan) CreateTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult, error) {
	if !validTransferOrder(t) || !alipayTransferScenes[a.TransferSceneName] {
		return contract.TransferResult{}, errors.New("invalid Alipay transfer order or unconfigured transfer scene")
	}
	identityType := "ALIPAY_USER_ID"
	if t.AccountType == "ALIPAY_LOGONID" {
		identityType = "ALIPAY_LOGON_ID"
	}
	title := "商户转账"
	reasonRunes := []rune(strings.TrimSpace(t.Reason))
	if len(reasonRunes) > 0 {
		if len(reasonRunes) > 50 {
			reasonRunes = reasonRunes[:50]
		}
		title = string(reasonRunes)
	}
	amount := fmt.Sprintf("%d.%02d", t.Amount/100, t.Amount%100)
	raw, err := a.request(ctx, "alipay.fund.trans.uni.transfer", map[string]any{
		"out_biz_no":          t.TransferNo,
		"trans_amount":        amount,
		"product_code":        "TRANS_ACCOUNT_NO_PWD",
		"biz_scene":           "DIRECT_TRANSFER",
		"order_title":         title,
		"transfer_scene_name": a.TransferSceneName,
		"payee_info": map[string]string{
			"identity_type": identityType,
			"identity":      t.Account,
			"name":          t.AccountName,
		},
		"remark": t.Reason,
	}, false)
	if err != nil {
		return contract.TransferResult{}, err
	}
	var v struct {
		OutBizNo   string `json:"out_biz_no"`
		OrderID    string `json:"order_id"`
		Status     string `json:"status"`
		TransDate  string `json:"trans_date"`
		FailReason string `json:"fail_reason"`
		ErrorCode  string `json:"error_code"`
	}
	if err = json.Unmarshal(raw, &v); err != nil || v.OutBizNo != t.TransferNo {
		return contract.TransferResult{}, errors.New("Alipay transfer response mismatch")
	}
	result := contract.TransferResult{
		TransferNo: t.TransferNo, ProviderTransferNo: v.OrderID,
		ProviderState: v.Status, FailureCode: v.ErrorCode,
		FailureReason: v.FailReason, Status: contract.TransferUnknown,
	}
	switch v.Status {
	case "SUCCESS":
		paidAt, parseErr := time.ParseInLocation("2006-01-02 15:04:05", v.TransDate, china)
		if parseErr != nil || v.OrderID == "" {
			return contract.TransferResult{}, errors.New("Alipay transfer success evidence incomplete")
		}
		result.Status = contract.TransferSuccess
		result.SuccessAt = paidAt
		result.BeneficiaryVerified = true
	case "FAIL":
		result.Status = contract.TransferFailed
	case "DEALING":
		result.Status = contract.TransferProcessing
	}
	return result, nil
}

func (a Scan) QueryTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult, error) {
	if !validTransferOrder(t) {
		return contract.TransferResult{}, errors.New("invalid Alipay transfer query")
	}
	raw, err := a.request(ctx, "alipay.fund.trans.common.query", map[string]string{
		"product_code": "TRANS_ACCOUNT_NO_PWD",
		"biz_scene":    "DIRECT_TRANSFER",
		"out_biz_no":   t.TransferNo,
	}, false)
	if err != nil {
		return contract.TransferResult{}, err
	}
	var v struct {
		OutBizNo    string `json:"out_biz_no"`
		OrderID     string `json:"order_id"`
		Status      string `json:"status"`
		TransAmount string `json:"trans_amount"`
		PayDate     string `json:"pay_date"`
		FailReason  string `json:"fail_reason"`
		ErrorCode   string `json:"error_code"`
	}
	if err = json.Unmarshal(raw, &v); err != nil || v.OutBizNo != t.TransferNo {
		return contract.TransferResult{}, errors.New("Alipay transfer query mismatch")
	}
	cents, parseErr := money.ParseYuan(v.TransAmount)
	if parseErr != nil || cents != t.Amount {
		return contract.TransferResult{}, errors.New("Alipay transfer query amount mismatch")
	}
	result := contract.TransferResult{
		TransferNo: t.TransferNo, ProviderTransferNo: v.OrderID,
		ProviderState: v.Status, FailureCode: v.ErrorCode,
		FailureReason: v.FailReason, Status: contract.TransferUnknown,
	}
	switch v.Status {
	case "SUCCESS":
		paidAt, parseErr := time.ParseInLocation("2006-01-02 15:04:05", v.PayDate, china)
		if parseErr != nil || v.OrderID == "" {
			return contract.TransferResult{}, errors.New("Alipay transfer success evidence incomplete")
		}
		result.Status = contract.TransferSuccess
		result.SuccessAt = paidAt
		result.BeneficiaryVerified = true
	case "FAIL", "REFUND":
		result.Status = contract.TransferFailed
	case "DEALING", "INIT":
		result.Status = contract.TransferProcessing
	}
	return result, nil
}

func (a Scan) TransferReady() bool {
	return a.endpoint() != "" && a.AppID != "" && a.SellerID != "" &&
		a.PrivateKey != nil && (len(a.AlipayKeys) > 0 || a.AlipayKey != nil) &&
		alipayTransferScenes[a.TransferSceneName]
}

var _ contract.TransferAdapter = Scan{}
