package dashboard

import (
	"github.com/ityuan/goPay/pkg/rpcwire"
	"time"
)

func DateBounds(from, to, zone string) (time.Time, time.Time, error) {
	location := time.UTC
	if zone != "" && zone != "UTC" {
		if zone != "Asia/Shanghai" {
			return time.Time{}, time.Time{}, rpcwire.Bad("invalid timezone")
		}
		location = Zone
	}
	var start, end time.Time
	var e error
	if from != "" {
		start, e = time.ParseInLocation("2006-01-02", from, location)
		if e != nil {
			return start, end, rpcwire.Bad("invalid from_date")
		}
	}
	if to != "" {
		end, e = time.ParseInLocation("2006-01-02", to, location)
		if e != nil {
			return start, end, rpcwire.Bad("invalid to_date")
		}
		end = end.AddDate(0, 0, 1)
	}
	if !start.IsZero() && !end.IsZero() && (!end.After(start) || end.Sub(start) > 366*24*time.Hour) {
		return start, end, rpcwire.Bad("date range must be 1 to 366 days")
	}
	return start.UTC(), end.UTC(), nil
}
