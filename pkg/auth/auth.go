package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

var (
	enc        = base64.RawURLEncoding
	ErrInvalid = errors.New("invalid credentials")
)

func PasswordHash(password string) (string, error) {
	if len(password) < 12 || len(password) > 256 {
		return "", errors.New("password must be 12–256 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return "argon2id-v1$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(hash), nil
}

func CheckPassword(password, stored string) bool {
	if len(password) > 256 {
		return false
	}
	p := strings.Split(stored, "$")
	if len(p) != 3 || p[0] != "argon2id-v1" {
		return false
	}
	salt, e := enc.DecodeString(p[1])
	if e != nil || len(salt) != 16 {
		return false
	}
	expected, e := enc.DecodeString(p[2])
	if e != nil || len(expected) != 32 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 64*1024, 2, 32)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func Random(n int) (string, error) {
	b := make([]byte, n)
	_, e := rand.Read(b)
	return enc.EncodeToString(b), e
}

type Claims struct {
	Subject  uint64 `json:"sub"`
	Version  uint64 `json:"ver"`
	ID       string `json:"jti"`
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Issued   int64  `json:"iat"`
	Expiry   int64  `json:"exp"`
}

var header = enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func signature(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

func Issue(key []byte, id, version uint64, now time.Time, ttl time.Duration) (string, Claims, error) {
	if len(key) != 32 || id == 0 || ttl <= 0 || ttl > 24*time.Hour {
		return "", Claims{}, ErrInvalid
	}
	jti, e := Random(24)
	if e != nil {
		return "", Claims{}, e
	}
	c := Claims{id, version, jti, "gopay-system", "gopay-admin", now.Unix(), now.Add(ttl).Unix()}
	b, e := json.Marshal(c)
	if e != nil {
		return "", Claims{}, e
	}
	s := header + "." + enc.EncodeToString(b)
	return s + "." + enc.EncodeToString(signature(key, s)), c, nil
}

func Verify(key []byte, token string, now time.Time) (Claims, error) {
	var c Claims
	if len(key) != 32 || len(token) > 4096 {
		return c, ErrInvalid
	}
	p := strings.Split(token, ".")
	if len(p) != 3 || p[0] != header {
		return c, ErrInvalid
	}
	sig, e := enc.DecodeString(p[2])
	if e != nil || !hmac.Equal(sig, signature(key, p[0]+"."+p[1])) {
		return c, ErrInvalid
	}
	b, e := enc.DecodeString(p[1])
	if e != nil || json.Unmarshal(b, &c) != nil {
		return c, ErrInvalid
	}
	if c.Subject == 0 || c.ID == "" || c.Issuer != "gopay-system" || c.Audience != "gopay-admin" || c.Issued > now.Unix()+30 || c.Expiry <= now.Unix() || c.Expiry-c.Issued > 86400 {
		return Claims{}, ErrInvalid
	}
	return c, nil
}
