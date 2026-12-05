package main

import (
	"testing"
	"time"
)

func TestNextRunUsesConfiguredTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Taipei")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, loc)
	got, err := nextRun(now, loc, "23:55")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 3, 23, 55, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestNextRunSchedulesNextDayAfterCutoff(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 3, 23, 56, 0, 0, loc)
	got, err := nextRun(now, loc, "23:55")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 4, 23, 55, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}
