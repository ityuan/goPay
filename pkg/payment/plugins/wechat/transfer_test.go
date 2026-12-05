package wechat

import (
	"context"
	"strings"
	"testing"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

func TestTransferFactRequiresConfirmationPackageAndSuccessEvidence(t *testing.T) {
	order := contract.TransferOrder{TransferNo: "T0123456789ABCDEF0123456789ABCD", Amount: 300, Currency: "CNY"}
	n := Native{}
	wait := []byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"WAIT_USER_CONFIRM","transfer_amount":300,"package_info":"0002-confirm-token"}`)
	result, err := n.transferFact(order, wait)
	if err != nil || result.Status != contract.TransferWaitUserConfirm || result.PackageInfo != "0002-confirm-token" {
		t.Fatalf("unexpected wait-user-confirm fact: %+v %v", result, err)
	}
	missingPackage := []byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","state":"WAIT_USER_CONFIRM"}`)
	if _, err = n.transferFact(order, missingPackage); err == nil {
		t.Fatal("missing confirmation package must not be accepted")
	}
	success := []byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","transfer_amount":300,"update_time":"2026-12-04T14:30:00+08:00"}`)
	result, err = n.transferFact(order, success)
	if err != nil || result.Status != contract.TransferSuccess || result.SuccessAt.IsZero() || !result.BeneficiaryVerified {
		t.Fatalf("unexpected success fact: %+v %v", result, err)
	}
	missingTime := []byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","transfer_amount":300}`)
	if _, err = n.transferFact(order, missingTime); err == nil {
		t.Fatal("missing success timestamp must remain ambiguous")
	}
}

func TestWeChatTransferRejectsNonPositiveAmount(t *testing.T) {
	n := Native{TransferSceneID: "1000", TransferSceneInfoType: "活动名称", TransferSceneInfoContent: "会员奖励"}
	order := contract.TransferOrder{TransferNo: "T0123456789ABCDEF0123456789ABCD", AccountType: "WECHAT_OPENID", Account: "o_MYE42l80oelYMDE34nYD456Xoy", AccountName: "张三", Amount: 0, Currency: "CNY", Reason: "会员奖励"}
	if _, err := n.CreateTransfer(context.Background(), order); err == nil {
		t.Fatal("zero-amount transfer must be rejected")
	}
}

func TestTransferSceneReportInfoSupportsMultipleFieldsAndProviderLimits(t *testing.T) {
	infos := []TransferSceneReportInfo{{InfoType: "活动名称", InfoContent: "新会员有礼"}, {InfoType: "奖励说明", InfoContent: "注册会员抽奖一等奖"}}
	if !validTransferSceneInfos(infos) {
		t.Fatal("valid multi-field transfer scene report rejected")
	}
	if validTransferSceneInfos([]TransferSceneReportInfo{{InfoType: "活动名称" + strings.Repeat("超", 12), InfoContent: "新会员有礼"}}) {
		t.Fatal("overlong transfer scene info type accepted")
	}
	if validTransferSceneInfos([]TransferSceneReportInfo{{InfoType: "活动名称", InfoContent: "新会员有礼" + strings.Repeat("奖", 30)}}) {
		t.Fatal("overlong transfer scene info content accepted")
	}
	n := Native{TransferSceneID: "1000", TransferSceneInfoType: "活动名称", TransferSceneInfoContent: "旧版活动"}
	if got := n.transferSceneInfos(); len(got) != 1 || got[0].InfoType != "活动名称" {
		t.Fatalf("legacy single-field config fallback failed: %+v", got)
	}
}

func TestTransferFactRejectsMissingOrMismatchedAmount(t *testing.T) {
	order := contract.TransferOrder{TransferNo: "T0123456789ABCDEF0123456789ABCD", Amount: 300, Currency: "CNY"}
	n := Native{}
	cases := []struct {
		name string
		body string
	}{
		{"missing amount", `{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","update_time":"2026-12-04T14:30:00+08:00"}`},
		{"zero amount", `{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","transfer_amount":0,"update_time":"2026-12-04T14:30:00+08:00"}`},
		{"mismatched amount", `{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","transfer_amount":301,"update_time":"2026-12-04T14:30:00+08:00"}`},
		{"failure amount mismatch", `{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"FAIL","transfer_amount":301}`},
		{"failure amount missing", `{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"FAIL"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := n.transferFact(order, []byte(tc.body)); err == nil {
				t.Fatal("unsafe provider success fact accepted")
			}
		})
	}
}
