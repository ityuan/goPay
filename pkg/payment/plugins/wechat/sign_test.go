package wechat

import (
	"crypto/rand"
	"crypto/rsa"
	"strconv"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/provider"
)

func TestSignedMessage(t *testing.T) {
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	ts := strconv.FormatInt(now.Unix(), 10)
	body := []byte("{\"amount\":100}")
	sig, e := provider.SignRSA2(k, []byte(ts+"\nnonce\n"+string(body)+"\n"))
	if e != nil {
		t.Fatal(e)
	}
	if e = VerifyMessage(&k.PublicKey, ts, "nonce", sig, body, now); e != nil {
		t.Fatal(e)
	}
	if VerifyMessage(&k.PublicKey, ts, "nonce", sig, body, now.Add(6*time.Minute)) == nil {
		t.Fatal("stale message accepted")
	}
	if VerifyMessage(&k.PublicKey, ts, "nonce", sig, []byte("{}"), now) == nil {
		t.Fatal("tampered message accepted")
	}
}
