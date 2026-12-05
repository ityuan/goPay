// Package provider contains provider signing primitives, not enabled payment
// adapters. Callers must authenticate key identity, order, amount and merchant.
package provider

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

func SignRSA2(key *rsa.PrivateKey, message []byte) (string, error) {
	if key == nil || key.N == nil || key.N.BitLen() < 2048 {
		return "", errors.New("RSA key too short")
	}
	digest := sha256.Sum256(message)
	b, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func VerifyRSA2(key *rsa.PublicKey, message []byte, signature string) error {
	if key == nil || key.N == nil || key.N.BitLen() < 2048 {
		return errors.New("RSA key too short")
	}
	b, e := base64.StdEncoding.DecodeString(signature)
	if e != nil {
		return e
	}
	digest := sha256.Sum256(message)
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], b)
}
