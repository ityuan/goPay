package alipay

import (
	"crypto/rand"
	"crypto/rsa"
	"net/url"
	"testing"

	"github.com/ityuan/goPay/pkg/payment/provider"
)

func TestNotifySignature(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	p := map[string]string{"out_trade_no": "P1", "total_amount": "1.00", "sign_type": "RSA2"}
	sig, e := provider.SignRSA2(key, []byte(Canonical(p, true)))
	if e != nil {
		t.Fatal(e)
	}
	v := url.Values{}
	for k, x := range p {
		v.Set(k, x)
	}
	v.Set("sign", sig)
	if e = VerifyNotify(&key.PublicKey, v); e != nil {
		t.Fatal(e)
	}
	v.Set("total_amount", "2.00")
	if VerifyNotify(&key.PublicKey, v) == nil {
		t.Fatal("tampered amount accepted")
	}
}
