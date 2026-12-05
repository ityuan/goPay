package channel

import (
	"testing"
	"time"
)

func TestParseChannelStatsRange(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.FixedZone("local", 8*3600))
	from, to, err := parseChannelStatsRange(ChannelStatsQuery{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if from.Format("2006-01-02") != "2026-11-04" || to.Format("2006-01-02") != "2026-12-04" {
		t.Fatalf("unexpected default range %s %s", from, to)
	}
	_, _, err = parseChannelStatsRange(ChannelStatsQuery{FromDate: "2026-12-04", ToDate: "2026-12-03"}, now)
	if err == nil {
		t.Fatal("reversed date range accepted")
	}
	_, _, err = parseChannelStatsRange(ChannelStatsQuery{FromDate: "2026-01-01", ToDate: "2026-04-02"}, now)
	if err == nil {
		t.Fatal("range over 90 days accepted")
	}
}
