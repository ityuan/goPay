package openauth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/payment/signer"
)

const Window = 5 * time.Minute

var (
	token   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	segment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

type Request struct {
	APIKey         string `json:"api_key"`
	SourceIP       string `json:"source_ip,omitempty"`
	Timestamp      string `json:"timestamp"`
	Nonce          string `json:"nonce"`
	Signature      string `json:"signature"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	Query          string `json:"query"`
	Body           []byte `json:"body"`
	IdempotencyKey string `json:"idempotency_key"`
}

// Limit routes to ASCII unescaped segments; encoded separators and ambiguous
// paths are rejected, not normalized to a different endpoint.
func ValidPath(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}
	for _, s := range strings.Split(path[1:], "/") {
		if !segment.MatchString(s) {
			return false
		}
	}
	return true
}

func CanonicalQuery(raw string) (string, error) {
	v, e := url.ParseQuery(raw)
	if e != nil {
		return "", e
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	escape := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
	// Reject repeated parameters to eliminate application/signature ambiguity.
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if len(v[k]) != 1 {
			return "", errors.New("repeated query parameter")
		}
		out = append(out, escape(k)+"="+escape(v[k][0]))
	}
	return strings.Join(out, "&"), nil
}

func (r Request) Validate(now time.Time) error {
	if !strings.HasPrefix(r.APIKey, "mpay_") || !token.MatchString(r.APIKey) || !token.MatchString(r.Nonce) || len(r.Body) > 65536 || !ValidPath(r.Path) {
		return errors.New("invalid authentication fields")
	}
	if r.Method != "GET" && r.Method != "POST" {
		return errors.New("unsupported method")
	}
	if r.Method == "POST" && !token.MatchString(r.IdempotencyKey) {
		return errors.New("idempotency key required")
	}
	if r.Method == "GET" && (len(r.Body) != 0 || r.IdempotencyKey != "") {
		return errors.New("invalid GET request")
	}
	n, e := strconv.ParseInt(r.Timestamp, 10, 64)
	if e != nil || strconv.FormatInt(n, 10) != r.Timestamp || n < now.Add(-Window).Unix() || n > now.Add(Window).Unix() {
		return errors.New("stale timestamp")
	}
	if b, e := hex.DecodeString(r.Signature); e != nil || len(b) != sha256.Size {
		return errors.New("invalid signature")
	}
	q, e := CanonicalQuery(r.Query)
	if e != nil || q != r.Query {
		return errors.New("invalid canonical query")
	}
	return nil
}

func (r Request) Verify(key []byte) bool {
	return signer.Verify(key, signer.Canonical(r.Method, r.Path, r.Query, r.Timestamp, r.Nonce, r.Body, r.IdempotencyKey), r.Signature)
}
