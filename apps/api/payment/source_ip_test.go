package payment

import (
	"net/http/httptest"
	"testing"
)

func TestTrustedSourceIP(t *testing.T) {
	proxies, e := ParseTrustedProxies("127.0.0.1/32,10.1.0.0/24")
	if e != nil {
		t.Fatal(e)
	}
	g := Gateway{TrustedProxies: proxies}
	for _, v := range []struct{ peer, xff, want string }{{"203.0.113.4:1234", "192.0.2.1", "203.0.113.4"}, {"127.0.0.1:1", "192.0.2.55, 203.0.113.4, 10.1.0.2", "203.0.113.4"}, {"127.0.0.1:1", "", ""}, {"127.0.0.1:1", "bad, 10.1.0.2", ""}, {"127.0.0.1:1", "10.1.0.2", ""}, {"[::ffff:203.0.113.4]:1", "", "203.0.113.4"}} {
		r := httptest.NewRequest("GET", "http://local/", nil)
		r.RemoteAddr = v.peer
		if v.xff != "" {
			r.Header.Set("X-Forwarded-For", v.xff)
		}
		if got := g.sourceIP(r); got != v.want {
			t.Fatalf("peer %s got %q want %q", v.peer, got, v.want)
		}
	}
	if _, e = ParseTrustedProxies("0.0.0.0/0"); e == nil {
		t.Fatal("universal proxy trust accepted")
	}
}
