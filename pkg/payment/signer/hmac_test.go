package signer

import "testing"

func TestSign(t *testing.T) {
	canonical := Canonical("post", "/open/v1/payments", "", "1796000000", "nonce", []byte("{}"), "req1")
	secret := []byte("test-only")
	sig := Sign(secret, canonical)
	if !Verify(secret, canonical, sig) || Verify(secret, canonical+"x", sig) || Verify(nil, canonical, sig) {
		t.Fatal("signature verification")
	}
}
