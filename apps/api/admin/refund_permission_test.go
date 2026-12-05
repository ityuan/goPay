package admin

import (
	"github.com/ityuan/goPay/apps/rpc/system"
	"testing"
)

func TestRefundCreationRequiresRoot(t *testing.T) {
	route, ok := routes["refund.create"]
	if !ok || route.Service != "trade" {
		t.Fatal("refund route missing")
	}
	if permitted(system.Identity{Permissions: []string{"trade:read", "trade:refund:create"}}, route) {
		t.Fatal("non-root administrator can create a refund")
	}
	if !permitted(system.Identity{Root: true}, route) {
		t.Fatal("root refund denied")
	}
}
