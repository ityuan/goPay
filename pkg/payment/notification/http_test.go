package notification

import (
	"net/netip"
	"testing"
)

func TestRejectNonPublic(t *testing.T) {
	for _, v := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "::1", "::ffff:127.0.0.1", "64:ff9b::a00:1", "2002:7f00:1::", "192.0.2.1"} {
		if public(netip.MustParseAddr(v)) {
			t.Fatal("accepted", v)
		}
	}
	if !public(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public rejected")
	}
	if _, e := Parse("https://example.com:8443/notify"); e == nil {
		t.Fatal("unexpected port")
	}
}
