package presentation

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestChannelNamesPreserveNumbersAndResolveNestedAuthorizedReferences(t *testing.T) {
	raw := json.RawMessage(`{"amount":9007199254740993,"items":[{"channel_id":7},{"ChannelID":"7","fixed_channel_id":8}],"other_id":99}`)
	calls := 0
	result := withChannelNames(raw, func(ids []uint64) (map[string]string, error) {
		calls++
		if !reflect.DeepEqual(ids, []uint64{7, 8}) {
			t.Fatalf("unexpected lookup ids: %v", ids)
		}
		return map[string]string{"7": "支付宝官方通道", "8": "备用通道"}, nil
	})
	if calls != 1 || !strings.Contains(string(result), `"amount":9007199254740993`) {
		t.Fatalf("exact financial number changed: %s", result)
	}
	var value struct {
		Items []map[string]any `json:"items"`
	}
	if e := json.Unmarshal(result, &value); e != nil {
		t.Fatal(e)
	}
	if value.Items[0]["channel_name"] != "支付宝官方通道" || value.Items[1]["fixed_channel_name"] != "备用通道" {
		t.Fatalf("nested names missing: %s", result)
	}
	if value.Items[0]["channel_id"] != float64(7) {
		t.Fatal("original channel ID changed")
	}
}
func TestChannelNamesFailureAndMissingReferencesDoNotBreakReads(t *testing.T) {
	raw := json.RawMessage(`{"channel_id":7,"amount":100}`)
	if got := withChannelNames(raw, func([]uint64) (map[string]string, error) { return nil, errors.New("unavailable") }); string(got) != string(raw) {
		t.Fatalf("failed lookup altered response: %s", got)
	}
	raw = json.RawMessage(`{"merchant_id":7,"channel_id":0}`)
	if got := withChannelNames(raw, func([]uint64) (map[string]string, error) {
		t.Fatal("looked up an unrelated identifier")
		return nil, nil
	}); string(got) != string(raw) {
		t.Fatal("unrelated response changed")
	}
}
func TestChannelNamesBoundsEachLookupBatch(t *testing.T) {
	rows := make([]map[string]uint64, 1001)
	for i := range rows {
		rows[i] = map[string]uint64{"channel_id": uint64(i + 1)}
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		t.Fatal(e)
	}
	var sizes []int
	withChannelNames(raw, func(ids []uint64) (map[string]string, error) { sizes = append(sizes, len(ids)); return nil, nil })
	if !reflect.DeepEqual(sizes, []int{500, 500, 1}) {
		t.Fatalf("unbounded lookup: %v", sizes)
	}
}
