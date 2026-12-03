package tradelimit

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestDailyLimitErrorClassification(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	c := Config{Daily: DailyLimit{Enabled: true, MaxAmount: 100}}
	for _, tc := range []struct {
		name   string
		usage  Usage
		amount int64
	}{
		{"success exceeds limit", Usage{SuccessAmount: 101}, 1},
		{"pending exceeds remaining", Usage{SuccessAmount: 20, PendingAmount: 81}, 1},
		{"new amount exceeds remaining", Usage{SuccessAmount: 20, PendingAmount: 70}, 11},
		{"large amount", Usage{PendingAmount: 1}, math.MaxInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Check(c, tc.usage, tc.amount, now); !errors.Is(err, ErrLimit) {
				t.Fatalf("expected ErrLimit, got %v", err)
			}
			if err := CheckBoth(c, Config{}, tc.usage, Usage{}, tc.amount, now); !errors.Is(err, ErrLimit) {
				t.Fatalf("platform error lost ErrLimit: %v", err)
			}
			if err := CheckBoth(Config{}, c, Usage{}, tc.usage, tc.amount, now); !errors.Is(err, ErrLimit) {
				t.Fatalf("merchant error lost ErrLimit: %v", err)
			}
		})
	}
	if err := Check(c, Usage{SuccessAmount: 20, PendingAmount: 70}, 10, now); err != nil {
		t.Fatalf("exact limit should pass: %v", err)
	}
}
