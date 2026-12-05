package presentation

import (
	"encoding/json"
	"testing"
)

func TestChannelStatsNamesScopedAndExact(t *testing.T) {
	raw := json.RawMessage(`{"daily":[{"merchant_id":0,"success_amount":9007199254740993},{"merchant_id":7},{"merchant_id":8}],"pending":[{"merchant_id":7}]}`)
	calls := 0
	out := withChannelStatsNames(raw, 7, func(id uint64) string {
		calls++
		if id != 7 {
			t.Fatal("unselected merchant lookup")
		}
		return "演示商户"
	})
	var data map[string][]map[string]json.RawMessage
	if e := json.Unmarshal(out, &data); e != nil {
		t.Fatal(e)
	}
	if calls != 1 || string(data["daily"][0]["merchant_name"]) != `"平台汇总"` || string(data["daily"][1]["merchant_name"]) != `"演示商户"` || string(data["pending"][0]["merchant_name"]) != `"演示商户"` || string(data["daily"][0]["success_amount"]) != "9007199254740993" {
		t.Fatal(string(out), calls)
	}
	out = withChannelStatsNames(raw, 0, func(uint64) string { t.Fatal("platform must not look up merchants"); return "" })
	if !json.Valid(out) {
		t.Fatal("invalid JSON")
	}
}
