package wechat

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/provider"
)

func TestResourceAndFact(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	block, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(block)
	nonce := "abcdefghijkl"
	aad := "transaction"
	plain := []byte("test")
	r := resource{Algorithm: "AEAD_AES_256_GCM", Nonce: nonce, AAD: aad, Ciphertext: base64.StdEncoding.EncodeToString(g.Seal(nil, []byte(nonce), plain, []byte(aad)))}
	b, e := decrypt(key, r)
	if e != nil || string(b) != "test" {
		t.Fatal(e)
	}
	r.AAD = "changed"
	if _, e = decrypt(key, r); e == nil {
		t.Fatal("tampered accepted")
	}
	n := Native{AppID: "app", MchID: "mch"}
	o := contract.ScanOrder{PayNo: "P1", Amount: 100, Currency: "CNY"}
	b = []byte(`{"appid":"app","mchid":"mch","out_trade_no":"P1","transaction_id":"WX1","trade_state":"SUCCESS","trade_type":"NATIVE","success_time":"2026-12-03T08:00:00+08:00","amount":{"total":100,"currency":"CNY"}}`)
	if v, e := n.fact(o, b); e != nil || v.Status != contract.Success {
		t.Fatal(v, e)
	}
	o.Amount = 101
	if _, e = n.fact(o, b); e == nil {
		t.Fatal("amount mismatch")
	}
}

func TestPlatformKeyRotationSelectsSerialAndValidity(t *testing.T) {
	key1, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	key2, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC().Truncate(time.Second)
	timestamp := strconv.FormatInt(now.Unix(), 10)
	nonce := "rotation-nonce"
	body := []byte(`{"code":0}`)
	sig, e := provider.SignRSA2(key2, []byte(timestamp+"\n"+nonce+"\n"+string(body)+"\n"))
	if e != nil {
		t.Fatal(e)
	}
	n := Native{PlatformKeys: map[string]TrustedKey{
		"old": {PublicKey: &key1.PublicKey, ValidFrom: now.Add(-time.Hour)},
		"new": {PublicKey: &key2.PublicKey, ValidFrom: now.Add(-time.Minute), ValidUntil: timePtr(now.Add(time.Hour))},
	}}
	h := http.Header{"Wechatpay-Serial": []string{"new"}, "Wechatpay-Timestamp": []string{timestamp}, "Wechatpay-Nonce": []string{nonce}, "Wechatpay-Signature": []string{sig}}
	if e = n.verify(h, body); e != nil {
		t.Fatal(e)
	}
	h.Set("Wechatpay-Serial", "unknown")
	if e = n.verify(h, body); e == nil {
		t.Fatal("unknown serial accepted")
	}
	n.PlatformKeys["new"] = TrustedKey{PublicKey: &key2.PublicKey, ValidFrom: now.Add(time.Hour)}
	h.Set("Wechatpay-Serial", "new")
	if e = n.verify(h, body); e == nil {
		t.Fatal("future key accepted")
	}
}
func timePtr(t time.Time) *time.Time { return &t }
