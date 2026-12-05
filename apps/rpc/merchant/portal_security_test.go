package merchant

import (
	"testing"
	"time"
)

func TestPortalSecurityPolicies(t *testing.T) {
	p, e := canonicalPrefixes([]string{"203.0.113.3/24", "203.0.113.0/24", "2001:db8::1"})
	if e != nil || len(p) != 2 || p[0] != "203.0.113.0/24" {
		t.Fatal(p, e)
	}
	if !allowsSource(p, "203.0.113.9") || !allowsSource(p, "2001:db8::1") || allowsSource(p, "192.0.2.1") || allowsSource(p, "") {
		t.Fatal("network enforcement")
	}
	if _, e = canonicalPrefixes([]string{"0.0.0.0/0"}); e == nil {
		t.Fatal("universal prefix accepted")
	}
	i := PortalIdentity{Role: "READER", Scopes: []string{"orders:read"}}
	if !i.Allows("orders:read") || i.Allows("refunds:write") || i.Allows("funds:read") || validScopes([]string{"transfers:write"}) {
		t.Fatal("scope escalation")
	}
	key := []byte("12345678901234567890")
	now := time.Unix(59, 0)
	if totpCode(key, 1) != "287082" {
		t.Fatal("TOTP vector")
	}
	if _, ok := matchTOTP(key, "287082", now, 1); ok {
		t.Fatal("replay accepted")
	}
}
