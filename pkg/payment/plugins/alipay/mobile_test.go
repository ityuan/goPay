package alipay

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

func TestMobilePresentationBuildsAppAndWAPPayload(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	a := Scan{AppID: "2026000000000000", SellerID: "2088000000000000", PrivateKey: key, NotifyURL: "https://merchant.example/callback"}
	for _, scene := range []string{"APP", "H5"} {
		t.Run(scene, func(t *testing.T) {
			o := contract.ScanOrder{PayNo: "P123456789", Subject: "test order", PaymentScene: scene, Amount: 1234, Currency: "CNY", ExpiresAt: time.Now().Add(15 * time.Minute), ReturnURL: "https://merchant.example/return"}
			got, err := a.mobilePresentation(o)
			if err != nil {
				t.Fatal(err)
			}
			values := got.Presentation
			if scene == "H5" {
				if got.PresentationType != "redirect" {
					t.Fatalf("presentation type %q", got.PresentationType)
				}
				u, err := url.Parse(values)
				if err != nil || u.Scheme != "https" || u.Hostname() != "openapi.alipay.com" {
					t.Fatalf("unexpected WAP URL: %q %v", values, err)
				}
				values = u.RawQuery
			} else if got.PresentationType != "app" {
				t.Fatalf("presentation type %q", got.PresentationType)
			}
			params, err := url.ParseQuery(values)
			if err != nil {
				t.Fatal(err)
			}
			method := "alipay.trade.app.pay"
			product := "QUICK_MSECURITY_PAY"
			if scene == "H5" {
				method = "alipay.trade.wap.pay"
				product = "QUICK_WAP_WAY"
			}
			if params.Get("method") != method || params.Get("sign") == "" {
				t.Fatalf("missing signed Alipay parameters: %#v", params)
			}
			var biz map[string]string
			if err = json.Unmarshal([]byte(params.Get("biz_content")), &biz); err != nil {
				t.Fatal(err)
			}
			if biz["product_code"] != product || biz["out_trade_no"] != o.PayNo || biz["total_amount"] != "12.34" {
				t.Fatalf("unexpected biz content: %#v", biz)
			}
		})
	}
}

func TestAlipayTransferRequiresRecipientIdentityAndMinimumAmount(t *testing.T) {
	base := contract.TransferOrder{TransferNo: "T0123456789ABCDEF0123456789ABCD", AccountType: "ALIPAY_LOGONID", Account: "payee@example.com", AccountName: "Payee", Amount: 10, Currency: "CNY", Reason: "merchant transfer"}
	if !validTransferOrder(base) {
		t.Fatal("valid transfer rejected")
	}
	base.AccountName = ""
	if validTransferOrder(base) {
		t.Fatal("transfer without recipient name accepted")
	}
	base.AccountName = "Payee"
	base.Amount = 9
	if validTransferOrder(base) {
		t.Fatal("below minimum transfer amount accepted")
	}
	base.Amount = 100
	base.AccountType = "BANK_CARD"
	if validTransferOrder(base) {
		t.Fatal("unsupported beneficiary type accepted")
	}
}
