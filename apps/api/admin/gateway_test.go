package admin

import (
	"testing"

	"github.com/ityuan/goPay/apps/rpc/system"
)

func TestRBAC(t *testing.T) {
	i := system.Identity{Permissions: []string{"merchant:read", "system:role:write"}}
	if !permitted(i, routes["merchant.list"]) || permitted(i, routes["merchant.save"]) || permitted(i, routes["role.save"]) {
		t.Fatal("RBAC failed")
	}
	if !permitted(system.Identity{Root: true}, routes["role.save"]) {
		t.Fatal("root denied")
	}
	for _, a := range []string{"quota.reserve", "quota.confirm", "quota.release", "merchant.exists", "authorize"} {
		if _, ok := routes[a]; ok {
			t.Fatal("internal action exposed", a)
		}
	}
}

func TestReconciliationRBACAndTrustedOperatorInjection(t *testing.T) {
	i := system.Identity{ID: 42, Permissions: []string{"ledger:reconcile:read", "ledger:reconcile:approve"}}
	if !permitted(i, routes["ledger.reconcile.case.list"]) {
		t.Fatal("case reader denied")
	}
	if permitted(i, routes["ledger.reconcile.case.assign"]) {
		t.Fatal("read-only operator may manage cases")
	}
	if !permitted(i, routes["ledger.reconcile.case.approve"]) {
		t.Fatal("approver denied")
	}
	if permitted(i, routes["ledger.reconcile.case.add-evidence"]) {
		t.Fatal("operator without evidence permission may upload")
	}
	payload := operatorPayload(i)
	if payload["actor_id"] != "admin_42" {
		t.Fatalf("unexpected actor identity: %#v", payload["actor_id"])
	}
	perms := payload["permissions"].([]string)
	foundRead, foundApprove := false, false
	for _, p := range perms {
		if p == "ledger.reconcile.case.read" {
			foundRead = true
		}
		if p == "ledger.reconcile.case.approve" {
			foundApprove = true
		}
	}
	if !foundRead || !foundApprove {
		t.Fatalf("trusted permissions not injected: %#v", perms)
	}
	root := operatorPayload(system.Identity{ID: 1, Root: true})
	if root["actor_id"] != "admin_1" {
		t.Fatal("root actor id not injected")
	}
	foundRootCaseAdmin := false
	for _, p := range root["permissions"].([]string) {
		if p == "ledger.reconcile.case.admin" {
			foundRootCaseAdmin = true
		}
	}
	if !foundRootCaseAdmin {
		t.Fatal("root case admin permission missing")
	}
}

func TestLedgerOperationalRoutesArePermissionGated(t *testing.T) {
	reader := system.Identity{Permissions: []string{"ledger:account:read", "ledger:journal:read", "ledger:settlement:read", "ledger:payout:read"}}
	for _, action := range []string{"ledger.balance", "ledger.journal.list", "ledger.reconcile.list", "ledger.reconcile.items", "ledger.merchant-payout.list"} {
		route, ok := routes[action]
		if !ok {
			t.Fatalf("missing operational route %s", action)
		}
		if !permitted(reader, route) {
			t.Fatalf("read permission denied for %s", action)
		}
	}
	if permitted(reader, routes["ledger.settlement.post"]) {
		t.Fatal("read-only operator may post settlement")
	}
	if permitted(reader, routes["ledger.merchant-payout.confirm"]) {
		t.Fatal("read-only operator may confirm payout")
	}
	if permitted(reader, routes["ledger.merchant-payout.prepare"]) {
		t.Fatal("read-only operator may prepare payout")
	}
}

func TestTradeOperationalRoutesAreReadProtected(t *testing.T) {
	reader := system.Identity{Permissions: []string{"trade:read"}}
	for _, action := range []string{"bizorder.list", "bizorder.get", "payorder.list", "payorder.get", "trade.stats.overview", "refund.list", "notify.list"} {
		route, ok := routes[action]
		if !ok {
			t.Fatalf("missing trade route %s", action)
		}
		if !permitted(reader, route) {
			t.Fatalf("trade reader denied %s", action)
		}
	}
	if permitted(system.Identity{Permissions: []string{"merchant:read"}}, routes["trade.stats.overview"]) {
		t.Fatal("merchant reader may read trade operations")
	}
}

func TestChannelStatsRouteUsesChannelReadPermission(t *testing.T) {
	if !permitted(system.Identity{Permissions: []string{"channel:read"}}, routes["channel.stats"]) {
		t.Fatal("channel reader denied stats")
	}
	if permitted(system.Identity{Permissions: []string{"trade:read"}}, routes["channel.stats"]) {
		t.Fatal("trade reader granted channel stats")
	}
}

func TestLedgerAccountActivityRoutesAreReadProtected(t *testing.T) {
	reader := system.Identity{Permissions: []string{"ledger:account:read", "ledger:journal:read"}}
	for _, action := range []string{"ledger.account.activity", "ledger.journal.detail"} {
		route, ok := routes[action]
		if !ok {
			t.Fatalf("missing route %s", action)
		}
		if !permitted(reader, route) {
			t.Fatalf("read permission denied %s", action)
		}
	}
	if permitted(system.Identity{Permissions: []string{"ledger:reconcile:read"}}, routes["ledger.account.activity"]) {
		t.Fatal("reconciliation reader may read account activity without account permission")
	}
}

func TestNotificationRetryRequiresDedicatedPermission(t *testing.T) {
	reader := system.Identity{Permissions: []string{"trade:read"}}
	if !permitted(reader, routes["notify.list"]) {
		t.Fatal("trade reader denied notification list")
	}
	if !permitted(reader, routes["notify.retry.history"]) {
		t.Fatal("trade reader denied retry history")
	}
	if permitted(reader, routes["notify.retry"]) {
		t.Fatal("trade reader can retry exhausted notifications")
	}
	operator := system.Identity{Permissions: []string{"trade:notify:retry"}}
	if !permitted(operator, routes["notify.retry"]) {
		t.Fatal("dedicated notification operator denied retry")
	}
}

func TestPrototypeReadRoutesAndLedgerEnvelope(t *testing.T) {
	for action, permission := range map[string]string{"route.preview": "channel:read", "refund.get": "trade:read", "ledger.settlement.list": "ledger:settlement:read", "ledger.settlement.get": "ledger:settlement:read", "ledger.settlement.lines": "ledger:settlement:read"} {
		r, ok := routes[action]
		if !ok || !permitted(system.Identity{Permissions: []string{permission}}, r) || permitted(system.Identity{Permissions: []string{"merchant:read"}}, r) {
			t.Fatalf("invalid route permission: %s", action)
		}
	}
	for _, a := range []string{"ledger.balance", "ledger.journal.detail", "ledger.settlement.import-csv", "ledger.settlement.list", "ledger.settlement.get", "ledger.settlement.lines", "ledger.merchant-payout.list", "ledger.reconcile.run"} {
		if ledgerOperatorAction(a) {
			t.Fatal("unexpected envelope", a)
		}
	}
	for _, a := range []string{"ledger.reconcile.case.assign", "ledger.adjustment.get", "ledger.accounting-period.create", "ledger.trial-balance.report"} {
		if !ledgerOperatorAction(a) {
			t.Fatal("missing trusted envelope", a)
		}
	}
}

func TestTradeAuditReadPermissions(t *testing.T) {
	for _, a := range []string{"payorder.events", "callback.list", "notify.attempts", "exception.list"} {
		r, ok := routes[a]
		if !ok || !permitted(system.Identity{Permissions: []string{"trade:read"}}, r) || permitted(system.Identity{Permissions: []string{"merchant:read"}}, r) {
			t.Fatal("incorrect audit permission", a)
		}
	}
}

func TestNewFileAndMerchantOwnerPermissions(t *testing.T) {
	if permitted(system.Identity{Permissions: []string{"system:file:read"}}, routes["file.upload"]) {
		t.Fatal("reader can upload")
	}
	if !permitted(system.Identity{Permissions: []string{"system:file:read"}}, routes["file.download"]) {
		t.Fatal("file reader denied")
	}
	if permitted(system.Identity{Permissions: []string{"merchant:write"}}, routes["portal.admin.owner.save"]) {
		t.Fatal("delegated operator can reset owner")
	}
	for _, a := range []string{"file.register", "file.get", "portal.login", "portal.credential.create", "cashier.select"} {
		if _, ok := routes[a]; ok {
			t.Fatal("internal action exposed", a)
		}
	}
}

func TestDashboardReadPermission(t *testing.T) {
	if !permitted(system.Identity{Permissions: []string{"trade:read"}}, routes["dashboard.overview"]) {
		t.Fatal("trade reader dashboard denied")
	}
	if permitted(system.Identity{Permissions: []string{"merchant:read"}}, routes["dashboard.overview"]) {
		t.Fatal("unrelated reader dashboard allowed")
	}
	if !permitted(system.Identity{Permissions: []string{"channel:read"}}, routes["channel.get"]) {
		t.Fatal("channel detail reader denied")
	}
	for _, action := range []string{"trade.dashboard", "ledger.dashboard", "channel.dashboard"} {
		if _, ok := routes[action]; ok {
			t.Fatal("raw trusted dashboard RPC exposed", action)
		}
	}
}
