package routing

import "testing"

func TestStrategies(t *testing.T) {
	a := []Candidate{{ChannelID: 3, Weight: 1, SortOrder: 2}, {ChannelID: 1, Weight: 5, SortOrder: 1}}
	if c, e := Ordered("FIXED", 1, 0, a); e != nil || c.ChannelID != 1 {
		t.Fatal(c, e)
	}
	if _, e := Ordered("FIXED", 2, 0, a); e == nil {
		t.Fatal("fixed fallback")
	}
	if c, e := Ordered("ROUND_ROBIN", 0, 1, a); e != nil || c.ChannelID != 3 {
		t.Fatal(c, e)
	}
	if c, e := Ordered("ROUND_ROBIN", 0, 3, a); e != nil || c.ChannelID != 1 {
		t.Fatal(c, e)
	}
	for range 30 {
		if c, e := Ordered("WEIGHTED_RANDOM", 0, 0, a); e != nil || c.ChannelID != 1 && c.ChannelID != 3 {
			t.Fatal(c, e)
		}
	}
}
