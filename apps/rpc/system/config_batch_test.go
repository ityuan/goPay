package system

import (
	"encoding/json"
	"testing"
)

func TestValidateConfigBatch(t *testing.T) {
	a := configChange{Key: "site.name", Value: json.RawMessage(`"GoPay"`), Version: 1}
	b := configChange{Key: "payment.enabled", Value: json.RawMessage(`true`), Version: 1}
	if e := validateConfigBatch([]configChange{a}); e != nil {
		t.Fatal(e)
	}
	for _, v := range [][]configChange{nil, {a, a}, {a, b}, {{Key: a.Key, Value: a.Value}}} {
		if e := validateConfigBatch(v); e == nil {
			t.Fatal("invalid batch accepted", v)
		}
	}
}
