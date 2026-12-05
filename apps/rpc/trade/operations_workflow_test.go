package trade

import "testing"

func TestOperationalStateBoundaries(t *testing.T) {
	if _, _, ok := exceptionTransition("ESCALATED", "review", "admin_1", "admin_1"); ok {
		t.Fatal("self review accepted")
	}
	if next, _, ok := exceptionTransition("ESCALATED", "review", "admin_1", "admin_2"); !ok || next != "REVIEWED" {
		t.Fatal("independent review denied")
	}
	if _, _, ok := exceptionTransition("OPEN", "mark_success", "", "admin_1"); ok {
		t.Fatal("fake fact accepted")
	}
	if _, ok := transferTransition("REQUESTED", "review", "admin_1", "admin_1"); ok {
		t.Fatal("self review accepted")
	}
	if next, ok := transferTransition("REQUESTED", "review", "merchant_1", "admin_1"); !ok || next != "REVIEWED_WAITING_EXECUTOR" {
		t.Fatal("review failed")
	}
	if _, ok := transferTransition("REVIEWED_WAITING_EXECUTOR", "success", "merchant_1", "admin_1"); ok {
		t.Fatal("execution fabricated")
	}
}
