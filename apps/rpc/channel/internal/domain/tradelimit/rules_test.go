package tradelimit

import (
	"strings"
	"testing"
	"time"
)

func TestDualLimits(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	p := Config{Daily: DailyLimit{true, 10000000}, Single: SingleLimit{true, 100, 500000}}
	m := Config{Daily: DailyLimit{true, 3000000}, Single: SingleLimit{true, 1000, 200000}}
	pu := Usage{SuccessAmount: 7500000, PendingAmount: 500000}
	mu := Usage{SuccessAmount: 1500000, PendingAmount: 300000}
	if err := CheckBoth(p, m, pu, mu, 200000, now); err != nil {
		t.Fatal(err)
	}
	if err := CheckBoth(p, m, pu, mu, 200001, now); err == nil || !strings.Contains(err.Error(), "merchant") {
		t.Fatal(err)
	}
	m.Daily.Enabled = false
	pu.PendingAmount = 2500000
	if err := CheckBoth(p, m, pu, mu, 1000, now); err == nil || !strings.Contains(err.Error(), "platform") {
		t.Fatal(err)
	}
}

func TestPeriodsAndFrequency(t *testing.T) {
	c := Config{Periods: []Period{{"22:00", "02:00"}}, Frequency: Frequency{Inside: FrequencyRule{true, 1, 10}, Outside: FrequencyRule{true, 5, 2}}}
	for _, tc := range []struct{ hour, want int }{{22, 1}, {0, 1}, {2, 5}, {12, 5}} {
		now := time.Date(2026, 12, 2, tc.hour, 0, 0, 0, time.UTC)
		r, e := c.ActiveRule(now)
		if e != nil || r.WindowMinutes != tc.want {
			t.Fatal(r, e)
		}
		if e := Check(c, Usage{WindowCount: r.MaxOrders}, 1, now); e == nil {
			t.Fatal("frequency accepted")
		}
	}
	c.Periods = append(c.Periods, Period{"01:00", "03:00"})
	if c.Validate() == nil {
		t.Fatal("overlap accepted")
	}
}
