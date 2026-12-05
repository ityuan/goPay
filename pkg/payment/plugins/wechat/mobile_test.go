package wechat

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/provider"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func signedResponse(t *testing.T, req *http.Request, key *rsa.PrivateKey, serial string, body []byte) *http.Response {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "response-nonce"
	signature, err := provider.SignRSA2(key, []byte(ts+"\n"+nonce+"\n"+string(body)+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	h := make(http.Header)
	h.Set("Wechatpay-Timestamp", ts)
	h.Set("Wechatpay-Nonce", nonce)
	h.Set("Wechatpay-Serial", serial)
	h.Set("Wechatpay-Signature", signature)
	h.Set("Content-Type", "application/json")
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: req}
}

func newMobileTestNative(t *testing.T, body []byte, capture ...*[]byte) *Native {
	t.Helper()
	merchantKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	platformKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	serial := "PUB_KEY_ID_TEST"
	n := &Native{AppID: "wx1234567890", MchID: "1900000001", MerchantSerial: "merchant-serial", NotifyURL: "https://merchant.example/wechat/notify", H5AppName: "Example Merchant", PrivateKey: merchantKey, PlatformKeys: map[string]TrustedKey{serial: {PublicKey: &platformKey.PublicKey, ValidFrom: time.Now().Add(-time.Hour)}}, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.mch.weixin.qq.com" {
			t.Fatalf("unexpected provider host %s", req.URL.Host)
		}
		if req.Header.Get("Authorization") == "" {
			t.Fatal("missing WeChat request signature")
		}
		if len(capture) > 0 && capture[0] != nil && req.Body != nil {
			raw, readErr := io.ReadAll(req.Body)
			if readErr != nil {
				t.Fatal(readErr)
			}
			*capture[0] = raw
		}
		return signedResponse(t, req, platformKey, serial, body), nil
	})}
	return n
}

func TestMobilePrecreateReturnsSignedJSAPIAndAPPParameters(t *testing.T) {
	for _, scene := range []string{"JSAPI", "APP"} {
		t.Run(scene, func(t *testing.T) {
			n := newMobileTestNative(t, []byte(`{"prepay_id":"wx-prepay-123"}`))
			o := contract.ScanOrder{PayNo: "P123456789", Subject: "test order", PaymentScene: scene, Amount: 1200, Currency: "CNY", ExpiresAt: time.Now().Add(10 * time.Minute)}
			if scene == "JSAPI" {
				o.PayerOpenID = "openid-user-1234567890"
			}
			got, err := n.mobilePrecreate(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			want := "app"
			if scene == "JSAPI" {
				want = "jsapi"
			}
			if got.PresentationType != want {
				t.Fatalf("presentation type %q", got.PresentationType)
			}
			var params map[string]string
			if err = json.Unmarshal([]byte(got.Presentation), &params); err != nil {
				t.Fatal(err)
			}
			message := ""
			if scene == "JSAPI" {
				message = params["appId"] + "\n" + params["timeStamp"] + "\n" + params["nonceStr"] + "\n" + params["package"] + "\n"
			} else {
				message = params["appid"] + "\n" + params["timestamp"] + "\n" + params["noncestr"] + "\n" + params["prepayid"] + "\n"
			}
			signature := params["paySign"]
			if scene == "APP" {
				signature = params["sign"]
			}
			if scene == "APP" && (params["partnerid"] != n.MchID || params["package"] != "Sign=WXPay") {
				t.Fatalf("incomplete APP SDK parameters: %+v", params)
			}
			if err = provider.VerifyRSA2(&n.PrivateKey.PublicKey, []byte(message), signature); err != nil {
				t.Fatalf("invalid client pay signature: %v", err)
			}
		})
	}
}

func TestMobilePrecreateH5RedirectIsProviderPinned(t *testing.T) {
	var requestBody []byte
	n := newMobileTestNative(t, []byte(`{"h5_url":"https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?foo=bar"}`), &requestBody)
	o := contract.ScanOrder{PayNo: "P123456789", Subject: "test order", PaymentScene: "H5", Amount: 1200, Currency: "CNY", ClientIP: "203.0.113.10", ReturnURL: "https://merchant.example/return", ExpiresAt: time.Now().Add(10 * time.Minute)}
	got, err := n.mobilePrecreate(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got.PresentationType != "redirect" {
		t.Fatalf("presentation type %q", got.PresentationType)
	}
	u, err := url.Parse(got.Presentation)
	if err != nil || u.Scheme != "https" || u.Hostname() != "wx.tenpay.com" {
		t.Fatalf("untrusted H5 redirect %q %v", got.Presentation, err)
	}
	if u.Query().Get("redirect_url") != o.ReturnURL {
		t.Fatalf("return URL missing: %s", u.RawQuery)
	}
	var request struct {
		SceneInfo struct {
			H5Info struct {
				AppName string `json:"app_name"`
				AppURL  string `json:"app_url"`
			} `json:"h5_info"`
		} `json:"scene_info"`
	}
	if err = json.Unmarshal(requestBody, &request); err != nil {
		t.Fatal(err)
	}
	if request.SceneInfo.H5Info.AppName != "Example Merchant" || request.SceneInfo.H5Info.AppURL != o.ReturnURL {
		t.Fatalf("unexpected H5 scene info: %+v", request.SceneInfo.H5Info)
	}
}

func TestTransferNameEncryptionUsesWeChatPublicKey(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptTransferName(&key.PublicKey, "收款人")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, key, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "收款人" {
		t.Fatalf("decrypted name %q", plain)
	}
}
