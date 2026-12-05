package payment

import "testing"

func TestMerchantReadQueryValidation(t *testing.T) {
	route := merchantReadRoutes["/open/v1/payments"]
	args, err := parseMerchantReadArgs("status=SUCCESS&limit=100&channel_id=12", route)
	if err != nil || args["status"] != "SUCCESS" || args["limit"] != 100 || args["channel_id"] != uint64(12) {
		t.Fatalf("valid merchant query rejected: %#v %v", args, err)
	}
	for _, query := range []string{
		"merchant_id=999",
		"unknown=x",
		"status=SUCCESS&status=FAILED",
		"limit=501",
		"channel_id=0",
		"channel_id=not-a-number",
	} {
		if _, err = parseMerchantReadArgs(query, route); err == nil {
			t.Errorf("invalid merchant query accepted: %s", query)
		}
	}
}

func TestMerchantReadRoutesAreReadOnlyAndScoped(t *testing.T) {
	for _, path := range []string{"/open/v1/overview", "/open/v1/orders", "/open/v1/payments", "/open/v1/refunds", "/open/v1/notifications", "/open/v1/balance", "/open/v1/journals", "/open/v1/payouts"} {
		if _, ok := merchantReadRoutes[path]; !ok {
			t.Fatalf("missing merchant read route %s", path)
		}
	}
	if merchantReadRoutes["/open/v1/balance"].service != "ledger" || merchantReadRoutes["/open/v1/orders"].service != "trade" {
		t.Fatal("merchant read route wired to wrong service")
	}
}

func TestUnifiedPaymentOrderRoutesAreMerchantScoped(t *testing.T) {
	for _, path := range []string{"/open/v1/payment-orders", "/open/v1/payment-order"} {
		route, ok := merchantReadRoutes[path]
		if !ok || route.service != "trade" {
			t.Fatalf("missing route %s", path)
		}
		if _, err := parseMerchantReadArgs("merchant_id=2", route); err == nil {
			t.Fatalf("browser-selected merchant accepted: %s", path)
		}
	}
	if portalScope("payment-orders") != "orders:read" || portalScope("payment-order") != "orders:read" {
		t.Fatal("unified order routes must require order read scope")
	}
	args, err := parseMerchantReadArgs("biz_no=B123", merchantReadRoutes["/open/v1/payment-order"])
	if err != nil || args["biz_no"] != "B123" {
		t.Fatal(args, err)
	}
}

func TestDashboardRejectsBrowserMerchantAndPrivilegedFlags(t *testing.T) {
	route := merchantReadRoutes["/open/v1/dashboard"]
	if route.service != "dashboard" || portalScope("dashboard") != "overview:read" {
		t.Fatal("dashboard scope missing")
	}
	for _, query := range []string{"merchant_id=99", "channel_id=1", "global_todos=true", "include_ranking=true", "include_funds=true", "as_of=2026-12-05"} {
		if _, e := parseMerchantReadArgs(query, route); e == nil {
			t.Fatal("accepted privileged argument", query)
		}
	}
	if _, e := parseMerchantReadArgs("from_date=2026-12-05&to_date=2026-12-05", route); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/open/v1/payment-orders", "/open/v1/refunds", "/open/v1/journals"} {
		if _, e := parseMerchantReadArgs("merchant_id=99", merchantReadRoutes[path]); e == nil {
			t.Fatal("drilldown merchant override", path)
		}
	}
}
