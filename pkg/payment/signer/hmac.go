package signer

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// CanonicalPath and CanonicalQuery must be independently normalized
// by the HTTP adapter (RFC3986). This helper does not authenticate a request.
func Canonical(method, path, query, timestamp, nonce string, body []byte, idempotencyKey string) string {
	digest := sha256.Sum256(body)
	return strings.Join([]string{strings.ToUpper(method), path, query, timestamp, nonce, hex.EncodeToString(digest[:]), idempotencyKey}, "\n")
}

func Sign(secret []byte, canonical string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func Verify(secret []byte, canonical, signature string) bool {
	supplied, err := hex.DecodeString(signature)
	if err != nil || len(secret) == 0 {
		return false
	}
	expected, _ := hex.DecodeString(Sign(secret, canonical))
	return hmac.Equal(expected, supplied)
}
