package presentation

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestMerchantNamesNestedScopedAndExact(t *testing.T) {
	raw := json.RawMessage(`{"merchant_id":7,"amount":9007199254740993,"orders":[{"MerchantID":7},{"merchant_id":8,"merchant_name":"已有名称"},{"merchant_id":0}],"other":{"merchant_id":9}}`)
	calls := 0
	out := withMerchantNames(raw, func(ids []uint64) (map[string]string, error) {
		calls++
		if fmt.Sprint(ids) != "[7 9]" {
			t.Fatal("unexpected lookup scope", ids)
		}
		return map[string]string{"7": "演示商户"}, nil
	})
	var value map[string]json.RawMessage
	json.Unmarshal(out, &value)
	if calls != 1 || string(value["merchant_id"]) != "7" || string(value["merchant_name"]) != `"演示商户"` || string(value["amount"]) != "9007199254740993" {
		t.Fatal(string(out), calls)
	}
	var rows []map[string]any
	json.Unmarshal(value["orders"], &rows)
	if rows[0]["merchant_name"] != "演示商户" || rows[1]["merchant_name"] != "已有名称" || rows[2]["merchant_name"] != "平台" {
		t.Fatal(rows)
	}
	out = withMerchantNames(raw, func([]uint64) (map[string]string, error) { return nil, errors.New("unavailable") })
	if !json.Valid(out) {
		t.Fatal("lookup failure damaged read")
	}
}
func TestMerchantNamesBatchBound(t *testing.T) {
	rows := []map[string]any{}
	for i := 1; i <= 501; i++ {
		rows = append(rows, map[string]any{"merchant_id": i})
	}
	raw, _ := json.Marshal(rows)
	calls := 0
	out := withMerchantNames(raw, func(ids []uint64) (map[string]string, error) {
		calls++
		if len(ids) > 500 {
			t.Fatal("oversize lookup")
		}
		names := map[string]string{}
		for _, id := range ids {
			names[fmt.Sprint(id)] = "测试商户"
		}
		return names, nil
	})
	if calls != 2 || !json.Valid(out) {
		t.Fatal("batching failed", calls)
	}
}
