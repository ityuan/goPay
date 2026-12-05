package system

import (
	"testing"
	"time"
)

func TestTOTPAndReplay(t *testing.T) {
	key := []byte("12345678901234567890")
	now := time.Unix(59, 0)
	if v := totpCode(key, 1); v != "287082" {
		t.Fatal(v)
	}
	step, ok := matchTOTP(key, "287082", now, -1)
	if !ok || step != 1 {
		t.Fatal(step, ok)
	}
	if _, ok = matchTOTP(key, "287082", now, step); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok = matchTOTP(key, "000000", now, -1); ok {
		t.Fatal("wrong code accepted")
	}
}
