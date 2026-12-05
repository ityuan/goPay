package auth

import (
	"testing"
	"time"
)

func TestJWT(t *testing.T) {
	key := make([]byte, 32)
	now := time.Now()
	token, c, e := Issue(key, 1, 2, now, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if got, e := Verify(key, token, now); e != nil || got != c {
		t.Fatal(got, e)
	}
	if _, e = Verify(key, token+"x", now); e == nil {
		t.Fatal("tampered accepted")
	}
	if _, e = Verify(key, token, now.Add(time.Minute)); e == nil {
		t.Fatal("expired accepted")
	}
}

func TestPassword(t *testing.T) {
	h, e := PasswordHash("test-password-123")
	if e != nil {
		t.Fatal(e)
	}
	if !CheckPassword("test-password-123", h) || CheckPassword("wrong-password", h) {
		t.Fatal("password verification failed")
	}
}
