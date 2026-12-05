package merchant

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

var readScopes = []string{"overview:read", "orders:read", "refunds:read", "notifications:read", "funds:read", "channels:read", "transfers:read"}

func validScopes(scopes []string) bool {
	seen := map[string]bool{}
	for _, s := range scopes {
		if seen[s] {
			return false
		}
		seen[s] = true
		found := false
		for _, v := range readScopes {
			if s == v {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (i PortalIdentity) Allows(scope string) bool {
	if scope == "" {
		return false
	}
	if i.Role == "OWNER" {
		return true
	}
	for _, v := range i.Scopes {
		if v == scope {
			return true
		}
	}
	return false
}

func loadScopes(ctx context.Context, tx *sql.Tx, i *PortalIdentity) error {
	i.Scopes = append([]string{}, readScopes...)
	if i.Role == "OWNER" {
		i.Scopes = append(i.Scopes, "refunds:write", "transfers:write")
		return nil
	}
	var raw []byte
	e := tx.QueryRowContext(ctx, "SELECT scopes FROM merchant_portal_scope WHERE user_id=?", i.ID).Scan(&raw)
	if e == sql.ErrNoRows {
		i.Scopes = append([]string{}, readScopes[:6]...)
		return nil
	}
	if e != nil {
		return e
	}
	var v []string
	if e = json.Unmarshal(raw, &v); e != nil {
		return e
	}
	if !validScopes(v) {
		return rpcwire.Bad("invalid stored scopes")
	}
	i.Scopes = append([]string{}, v...)
	return nil
}

func canonicalPrefixes(raw []string) ([]string, error) {
	if len(raw) > 32 {
		return nil, rpcwire.Bad("too many IP prefixes")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, v := range raw {
		v = strings.TrimSpace(v)
		p, e := netip.ParsePrefix(v)
		if e != nil {
			a, x := netip.ParseAddr(v)
			if x != nil || a.Zone() != "" {
				return nil, rpcwire.Bad("invalid IP prefix")
			}
			a = a.Unmap()
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if p.Addr().Is4In6() || p.Bits() == 0 || p.Addr().Zone() != "" {
			return nil, rpcwire.Bad("invalid IP prefix")
		}
		v = p.Masked().String()
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

func allowsSource(prefixes []string, source string) bool {
	if len(prefixes) == 0 {
		return true
	}
	a, e := netip.ParseAddr(source)
	if e != nil || a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	for _, v := range prefixes {
		p, e := netip.ParsePrefix(v)
		if e != nil {
			return false
		}
		if p.Contains(a) {
			return true
		}
	}
	return false
}
