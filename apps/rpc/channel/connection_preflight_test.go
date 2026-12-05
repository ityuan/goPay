package channel

import "testing"

func TestValidCallbackBase(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"https://pay.example.com", true},
		{"https://pay.example.com/gopay", true},
		{"http://pay.example.com", false},
		{"https://", false},
		{"https://user:pass@pay.example.com", false},
		{"https://pay.example.com?token=x", false},
		{"https://pay.example.com#fragment", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := validCallbackBase(tc.value); got != tc.want {
			t.Errorf("validCallbackBase(%q)=%v want %v", tc.value, got, tc.want)
		}
	}
}

func TestConnectionExecutionReadyRequiresEveryGate(t *testing.T) {
	if !connectionExecutionReady(true, true, true, true) {
		t.Fatal("all gates should allow execution")
	}
	cases := [][4]bool{{false, true, true, true}, {true, false, true, true}, {true, true, false, true}, {true, true, true, false}}
	for _, v := range cases {
		if connectionExecutionReady(v[0], v[1], v[2], v[3]) {
			t.Errorf("gate set %v must not allow execution", v)
		}
	}
}
