package alipay

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/provider"
)

type transferRoundTripper func(*http.Request) (*http.Response, error)

func (f transferRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUnifiedTransferUsesConfiguredSceneAndSignedResponse(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	transferNo := "T0123456789ABCDEF0123456789ABCD"
	response := []byte(`{"out_biz_no":"T0123456789ABCDEF0123456789ABCD","order_id":"202612041234567890","code":"10000","status":"SUCCESS","trans_date":"2026-12-04 14:30:00"}`)
	signature, err := provider.SignRSA2(key, response)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := json.Marshal(map[string]json.RawMessage{
		"alipay_fund_trans_uni_transfer_response": response,
		"sign": mustJSON(t, signature),
	})
	if err != nil {
		t.Fatal(err)
	}
	var captured url.Values
	a := Scan{
		AppID: "2026000000000000", SellerID: "2088000000000000",
		PrivateKey: key, AlipayKey: &key.PublicKey, TransferSceneName: "佣金报酬",
		Transport: transferRoundTripper(func(r *http.Request) (*http.Response, error) {
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				return nil, readErr
			}
			captured, readErr = url.ParseQuery(string(body))
			if readErr != nil {
				return nil, readErr
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(envelope)), Request: r}, nil
		}),
	}
	result, err := a.CreateTransfer(context.Background(), contract.TransferOrder{
		TransferNo: transferNo, AccountType: "ALIPAY_LOGONID", Account: "payee@example.com",
		AccountName: "张三", Amount: 1234, Currency: "CNY", Reason: "佣金结算",
	})
	if err != nil {
		t.Fatal(err)
	}
	if captured.Get("method") != "alipay.fund.trans.uni.transfer" {
		t.Fatalf("unexpected Alipay method %q", captured.Get("method"))
	}
	var biz struct {
		OutBizNo    string `json:"out_biz_no"`
		TransAmount string `json:"trans_amount"`
		ProductCode string `json:"product_code"`
		BizScene    string `json:"biz_scene"`
		SceneName   string `json:"transfer_scene_name"`
		PayeeInfo   struct {
			IdentityType string `json:"identity_type"`
			Identity     string `json:"identity"`
			Name         string `json:"name"`
		} `json:"payee_info"`
	}
	if err = json.Unmarshal([]byte(captured.Get("biz_content")), &biz); err != nil {
		t.Fatal(err)
	}
	if biz.OutBizNo != transferNo || biz.TransAmount != "12.34" || biz.ProductCode != "TRANS_ACCOUNT_NO_PWD" || biz.BizScene != "DIRECT_TRANSFER" || biz.SceneName != "佣金报酬" || biz.PayeeInfo.IdentityType != "ALIPAY_LOGON_ID" || biz.PayeeInfo.Identity != "payee@example.com" || biz.PayeeInfo.Name != "张三" {
		t.Fatalf("unexpected unified transfer request: %+v", biz)
	}
	if result.Status != contract.TransferSuccess || result.ProviderTransferNo != "202612041234567890" || result.SuccessAt.IsZero() || !result.BeneficiaryVerified {
		t.Fatalf("unexpected provider fact: %+v", result)
	}
}

func mustJSON(t *testing.T, v string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAlipayTransferReadyRequiresApprovedScene(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	a := Scan{AppID: "app", SellerID: "seller", PrivateKey: key, AlipayKey: &key.PublicKey}
	if a.TransferReady() {
		t.Fatal("transfer adapter must remain unavailable without a declared transfer scene")
	}
	a.TransferSceneName = "佣金报酬"
	if !a.TransferReady() {
		t.Fatal("valid transfer scene should enable the adapter")
	}
	a.TransferSceneName = strings.Repeat("x", 8)
	if a.TransferReady() {
		t.Fatal("unrecognized transfer scene must not enable the adapter")
	}
}
