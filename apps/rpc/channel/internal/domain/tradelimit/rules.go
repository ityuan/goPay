// Package tradelimit is a pure domain rule engine. A repository must
// load both scopes and reserve quota atomically under MySQL locks.
package tradelimit

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

const MaxWindowMinutes = 1440

var ErrLimit = errors.New("trade limit exceeded")

type DailyLimit struct {
	Enabled   bool  `json:"enabled"`
	MaxAmount int64 `json:"max_amount"`
}
type SingleLimit struct {
	Enabled   bool  `json:"enabled"`
	MinAmount int64 `json:"min_amount"`
	MaxAmount int64 `json:"max_amount"`
}
type Period struct {
	Start string `json:"start"`
	End   string `json:"end"`
}
type FrequencyRule struct {
	Enabled       bool  `json:"enabled"`
	WindowMinutes int   `json:"window_minutes"`
	MaxOrders     int64 `json:"max_orders"`
}
type Frequency struct {
	Inside  FrequencyRule `json:"inside"`
	Outside FrequencyRule `json:"outside"`
}
type Config struct {
	Daily     DailyLimit  `json:"daily_limit"`
	Single    SingleLimit `json:"single_limit"`
	Periods   []Period    `json:"trade_periods"`
	Frequency Frequency   `json:"frequency"`
}
type segment struct{ start, end int }

func minute(s string) (int, error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, errors.New("time must be HH:mm")
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("invalid time")
		}
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h > 23 || m > 59 {
		return 0, errors.New("invalid time")
	}
	return h*60 + m, nil
}

func (c Config) segments() ([]segment, error) {
	var out []segment
	for _, p := range c.Periods {
		a, e := minute(p.Start)
		if e != nil {
			return nil, e
		}
		b, e := minute(p.End)
		if e != nil {
			return nil, e
		}
		if a == b {
			return nil, errors.New("empty period")
		}
		if a < b {
			out = append(out, segment{a, b})
		} else {
			out = append(out, segment{a, 1440})
			if b > 0 {
				out = append(out, segment{0, b})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	for i := 1; i < len(out); i++ {
		if out[i].start < out[i-1].end {
			return nil, errors.New("overlapping trade periods")
		}
	}
	return out, nil
}

func (c Config) Validate() error {
	if c.Daily.Enabled && c.Daily.MaxAmount <= 0 {
		return errors.New("invalid daily limit")
	}
	if c.Single.Enabled && (c.Single.MinAmount <= 0 || c.Single.MaxAmount < c.Single.MinAmount) {
		return errors.New("invalid single limit")
	}
	for _, r := range []FrequencyRule{c.Frequency.Inside, c.Frequency.Outside} {
		if r.Enabled && (r.WindowMinutes < 1 || r.WindowMinutes > MaxWindowMinutes || r.MaxOrders < 1) {
			return errors.New("invalid frequency rule")
		}
	}
	_, err := c.segments()
	return err
}

// ActiveRule uses the caller's business-zone time; periods are half-open.
// Empty periods mean all day; outside periods are not a trading ban.
func (c Config) ActiveRule(now time.Time) (FrequencyRule, error) {
	if err := c.Validate(); err != nil {
		return FrequencyRule{}, err
	}
	segs, _ := c.segments()
	if len(segs) == 0 {
		return c.Frequency.Inside, nil
	}
	m := now.Hour()*60 + now.Minute()
	for _, s := range segs {
		if m >= s.start && m < s.end {
			return c.Frequency.Inside, nil
		}
	}
	return c.Frequency.Outside, nil
}

type Usage struct {
	SuccessAmount int64
	PendingAmount int64
	// Include all prior accepted attempts, even released or refunded.
	WindowCount int64
}

func Check(c Config, u Usage, amount int64, now time.Time) error {
	if amount <= 0 || u.SuccessAmount < 0 || u.PendingAmount < 0 || u.WindowCount < 0 {
		return errors.New("invalid amount or usage")
	}
	r, err := c.ActiveRule(now)
	if err != nil {
		return err
	}
	if c.Single.Enabled && (amount < c.Single.MinAmount || amount > c.Single.MaxAmount) {
		return fmt.Errorf("%w: single_limit", ErrLimit)
	}
	// Subtraction avoids int64 overflow.
	if c.Daily.Enabled {
		left := c.Daily.MaxAmount
		if u.SuccessAmount > left {
			return fmt.Errorf("%w: daily_limit", ErrLimit)
		}
		left -= u.SuccessAmount
		if u.PendingAmount > left || amount > left-u.PendingAmount {
			return fmt.Errorf("%w: daily_limit", ErrLimit)
		}
	}
	if r.Enabled && u.WindowCount >= r.MaxOrders {
		return fmt.Errorf("%w: frequency_limit", ErrLimit)
	}
	return nil
}

// Each usage.WindowCount must be independently loaded using ActiveRule.
func CheckBoth(platform, merchant Config, p, m Usage, amount int64, now time.Time) error {
	if err := Check(platform, p, amount, now); err != nil {
		return fmt.Errorf("platform: %w", err)
	}
	if err := Check(merchant, m, amount, now); err != nil {
		return fmt.Errorf("merchant: %w", err)
	}
	return nil
}
