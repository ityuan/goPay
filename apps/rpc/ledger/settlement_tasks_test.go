package ledger

import (
	"testing"
	"time"
)

func TestPlanDue(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	p := SettlementPolicySnapshot{MerchantID: 1, Version: 1, Cycle: 3, Minimum: 100, UpdatedAt: base}
	if _, ok := planDue(p, base.Add(71*time.Hour)); ok {
		t.Fatal("early plan")
	}
	d, ok := planDue(p, base.Add(145*time.Hour))
	if !ok || !d.Equal(base.Add(144*time.Hour)) {
		t.Fatal(d, ok)
	}
	p.Cycle = 0
	if _, ok = planDue(p, base); ok {
		t.Fatal("invalid cycle")
	}
}
