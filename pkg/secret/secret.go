package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
)

func Seal(key, plaintext, aad []byte) (string, error) {
	if len(key) != 32 {
		return "", errors.New("invalid encryption key")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return "", e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return "", e
	}
	nonce := make([]byte, g.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return "", e
	}
	return base64.RawStdEncoding.EncodeToString(g.Seal(nonce, nonce, plaintext, aad)), nil
}

func Open(key []byte, encoded string, aad []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid encryption key")
	}
	b, e := base64.RawStdEncoding.DecodeString(encoded)
	if e != nil {
		return nil, e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	n := g.NonceSize()
	if len(b) < n {
		return nil, errors.New("invalid ciphertext")
	}
	return g.Open(nil, b[:n], b[n:], aad)
}
