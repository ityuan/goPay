package payment

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Trust is explicit and disabled by default. The configured ingress must
// remove/append forwarding headers and prevent direct access by untrusted
// processes on its trusted addresses. Never trust a broad client subnet.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	out := []netip.Prefix{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	for _, s := range strings.Split(raw, ",") {
		p, e := netip.ParsePrefix(strings.TrimSpace(s))
		if e != nil || p.Bits() == 0 || p.Addr().Is4In6() || len(out) >= 32 {
			return nil, fmt.Errorf("invalid trusted proxy CIDR")
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

func directPeer(r *http.Request) string {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		return ""
	}
	a, e := netip.ParseAddr(host)
	if e != nil || a.Zone() != "" {
		return ""
	}
	return a.Unmap().String()
}

func (g Gateway) sourceIP(r *http.Request) string {
	peer, e := netip.ParseAddr(directPeer(r))
	if e != nil {
		return ""
	}
	trusted := func(a netip.Addr) bool {
		for _, p := range g.TrustedProxies {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	if !trusted(peer) {
		return peer.String()
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) != 1 || len(values[0]) > 2048 {
		return ""
	}
	parts := strings.Split(values[0], ",")
	if len(parts) > 32 {
		return ""
	}
	chain := make([]netip.Addr, 0, len(parts))
	for _, s := range parts {
		a, e := netip.ParseAddr(strings.TrimSpace(s))
		if e != nil || a.Zone() != "" {
			return ""
		}
		chain = append(chain, a.Unmap())
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !trusted(chain[i]) {
			return chain[i].String()
		}
	}
	return ""
}
