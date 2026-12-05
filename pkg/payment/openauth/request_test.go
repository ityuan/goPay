package openauth

import (
	"strconv"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/signer"
)

func TestCanonicalAndReplayWindow(t *testing.T) {
	q, e := CanonicalQuery("z=hello+world&a=1")
	if e != nil || q != "a=1&z=hello%20world" {
		t.Fatal(q, e)
	}
	if _, e = CanonicalQuery("a=1&a=2"); e == nil {
		t.Fatal("duplicate query accepted")
	}
	now := time.Now()
	r := Request{APIKey: "mpay_abcdefghijklmnop", Timestamp: strconv.FormatInt(now.Unix(), 10), Nonce: "abcdefghijk12345678", Method: "POST", Path: "/open/v1/payments", Body: []byte("{}"), IdempotencyKey: "abcdefghijklmnop"}
	key := []byte("test-secret")
	r.Signature = signer.Sign(key, signer.Canonical(r.Method, r.Path, r.Query, r.Timestamp, r.Nonce, r.Body, r.IdempotencyKey))
	if e = r.Validate(now); e != nil || !r.Verify(key) {
		t.Fatal(e)
	}
	if r.Validate(now.Add(6*time.Minute)) == nil {
		t.Fatal("expired request accepted")
	}
	r.Body = []byte("{ }")
	if r.Verify(key) {
		t.Fatal("body tamper accepted")
	}
	if ValidPath("/open/v1/%2Fpayments") {
		t.Fatal("encoded path accepted")
	}
}
