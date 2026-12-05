package system

import (
	"encoding/json"
	"testing"
)

func TestValidConfigValue(t *testing.T) {
	cases := []struct {
		key, value string
		valid      bool
	}{
		{"payment.callback_base", `"https://pay.example.com"`, true},
		{"payment.callback_base", `"http://pay.example.com"`, false},
		{"payment.callback_base", `"https://user:pass@pay.example.com"`, false},
		{"payment.callback_base", `"https://pay.example.com/?token=x"`, false},
		{"notify.retry_seconds", `[10,30,60,300]`, true},
		{"notify.retry_seconds", `[10,10,30]`, false},
		{"payment.enabled", `true`, false},
		{"transfer.enabled", `true`, false},
	}
	for _, tc := range cases {
		got := validConfigValue(tc.key, json.RawMessage(tc.value))
		if got != tc.valid {
			t.Errorf("%s %s: got %v want %v", tc.key, tc.value, got, tc.valid)
		}
	}
}
