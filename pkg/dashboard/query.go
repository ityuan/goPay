package dashboard

import (
	"github.com/ityuan/goPay/pkg/rpcwire"
	"time"
)

// Query flags and AsOf are assigned by authenticated gateways, never by the browser.
type Query struct {
	GlobalTodos    bool      `json:"global_todos"`
	Channels       bool      `json:"include_channels"`
	FromDate       string    `json:"from_date"`
	ToDate         string    `json:"to_date"`
	MerchantID     uint64    `json:"merchant_id"`
	ChannelID      uint64    `json:"channel_id"`
	AsOf           time.Time `json:"as_of"`
	Orders         bool      `json:"include_orders"`
	Refunds        bool      `json:"include_refunds"`
	Notifications  bool      `json:"include_notifications"`
	Transfers      bool      `json:"include_transfers"`
	Ranking        bool      `json:"include_ranking"`
	Funds          bool      `json:"include_funds"`
	Reconciliation bool      `json:"include_reconciliation"`
}
type Window struct {
	Start, End, PreviousStart, PreviousEnd time.Time
	Days                                   int
	Hourly                                 bool
}

var Zone = time.FixedZone("Asia/Shanghai", 8*3600)

func (q Query) Window() (Window, error) {
	now := q.AsOf
	if now.IsZero() {
		now = time.Now()
	}
	now = now.In(Zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, Zone)
	from, to := today, today
	var e error
	if q.FromDate != "" {
		from, e = time.ParseInLocation("2006-01-02", q.FromDate, Zone)
		if e != nil {
			return Window{}, rpcwire.Bad("invalid from_date")
		}
	}
	if q.ToDate != "" {
		to, e = time.ParseInLocation("2006-01-02", q.ToDate, Zone)
		if e != nil {
			return Window{}, rpcwire.Bad("invalid to_date")
		}
	}
	if to.Before(from) || to.After(today) || from.After(today) {
		return Window{}, rpcwire.Bad("invalid date range or future date")
	}
	days := int(to.Sub(from)/(24*time.Hour)) + 1
	if days > 90 {
		return Window{}, rpcwire.Bad("dashboard range must be 1 to 90 days")
	}
	end := to.AddDate(0, 0, 1)
	if now.Before(end) {
		end = now
	}
	prev := from.AddDate(0, 0, -days)
	return Window{Start: from.UTC(), End: end.UTC(), PreviousStart: prev.UTC(), PreviousEnd: prev.Add(end.Sub(from)).UTC(), Days: days, Hourly: days == 1}, nil
}
