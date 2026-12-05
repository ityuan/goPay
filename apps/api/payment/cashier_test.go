package payment

import (
	"testing"
	"time"
)

func TestCashierToken(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	now := time.Now()
	tok, e := IssueCashier(key, 7, "B123", now.Add(time.Minute))
	if e != nil {
		t.Fatal(e)
	}
	c, e := VerifyCashier(key, tok, now)
	if e != nil || c.MerchantID != 7 || c.OrderNo != "B123" {
		t.Fatal(c, e)
	}
	if _, e = VerifyCashier(key, tok+"x", now); e == nil {
		t.Fatal("tampered token")
	}
	if _, e = VerifyCashier(key, tok, now.Add(time.Minute)); e == nil {
		t.Fatal("expired token")
	}
}
