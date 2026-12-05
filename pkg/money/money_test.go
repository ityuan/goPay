package money

import "testing"

func TestParseYuan(t *testing.T) {
	for _, c := range []struct {
		input string
		want  int64
	}{{"99.00", 9900}, {"0.01", 1}, {"1.2", 120}, {"0", 0}} {
		got, err := ParseYuan(c.input)
		if err != nil || got != c.want {
			t.Fatalf("%s: %d %v", c.input, got, err)
		}
	}
	for _, s := range []string{"-1", "1.001", "1e3", "1.", "92233720368547758.08"} {
		if _, err := ParseYuan(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}
