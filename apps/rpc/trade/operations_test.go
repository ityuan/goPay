package trade

import (
	"testing"
	"time"
)

func TestParseOperationsRange(t *testing.T) {
	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.FixedZone("local", 8*3600))
	from, to, err := parseOperationsRange(OperationsRange{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if from.Format("2006-01-02") != "2026-11-04" || to.Format("2006-01-02") != "2026-12-04" {
		t.Fatalf("unexpected default range %s %s", from, to)
	}
	_, _, err = parseOperationsRange(OperationsRange{FromDate: "2026-12-04", ToDate: "2026-12-03"}, now)
	if err == nil {
		t.Fatal("reversed date range accepted")
	}
	_, _, err = parseOperationsRange(OperationsRange{FromDate: "2025-01-01", ToDate: "2026-12-31"}, now)
	if err == nil {
		t.Fatal("range over 366 days accepted")
	}
}

func TestNotificationRetryIdentifiers(t *testing.T) {
	if !notifyEventIDPattern.MatchString("Pabc_123:SUCCESS") {
		t.Fatal("valid event ID rejected")
	}
	if notifyEventIDPattern.MatchString("Pabc/123:SUCCESS") {
		t.Fatal("unsafe event ID accepted")
	}
	if !notifyActorPattern.MatchString("admin_42") {
		t.Fatal("valid actor ID rejected")
	}
	if notifyActorPattern.MatchString("browser_supplied") {
		t.Fatal("untrusted actor ID accepted")
	}
}

func TestNormalizeOrderListQuery(t *testing.T) {
	allowed := map[string]bool{"SUCCESS": true, "CREATED": true}
	valid := []byte(`{"status":"SUCCESS","limit":50,"from_date":"2026-01-01","to_date":"2026-01-31"}`)
	q, from, to, err := normalizeOrderListQuery(valid, allowed)
	if err != nil || q.Limit != 50 || from.IsZero() || to.IsZero() {
		t.Fatalf("valid query rejected: %#v %v", q, err)
	}
	for _, raw := range [][]byte{
		[]byte(`{"status":"NOT_A_STATE"}`),
		[]byte(`{"limit":501}`),
		[]byte(`{"before_no":"B123"}`),
		[]byte(`{"before_created_at":"2026-01-01T00:00:00Z"}`),
		[]byte(`{"from_date":"2025-01-01","to_date":"2026-12-31"}`),
	} {
		if _, _, _, err = normalizeOrderListQuery(raw, allowed); err == nil {
			t.Errorf("invalid query accepted: %s", raw)
		}
	}
}
