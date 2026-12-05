package trade

import "testing"

func TestTransferTransitionRequiresIndependentReviewAndLocksTerminalStates(t *testing.T) {
	tests := []struct {
		name, state, action, requester, actor, want string
		ok                                          bool
	}{
		{"requester cannot approve own transfer", "REQUESTED", "review", "merchant_1", "merchant_1", "REQUESTED", false},
		{"independent operator can review", "REQUESTED", "review", "merchant_1", "admin_2", "REVIEWED_WAITING_EXECUTOR", true},
		{"requester cannot reject own transfer", "REQUESTED", "reject", "merchant_1", "merchant_1", "REQUESTED", false},
		{"independent operator can reject", "REQUESTED", "reject", "merchant_1", "admin_2", "REJECTED", true},
		{"requester can cancel pending request", "REQUESTED", "cancel", "merchant_1", "merchant_1", "CANCELLED", true},
		{"reviewed transfer cannot be cancelled", "REVIEWED_WAITING_EXECUTOR", "cancel", "merchant_1", "merchant_1", "REVIEWED_WAITING_EXECUTOR", false},
		{"executing transfer cannot be reviewed again", "EXECUTING", "review", "merchant_1", "admin_2", "EXECUTING", false},
		{"unknown transfer cannot be rejected", "UNKNOWN", "reject", "merchant_1", "admin_2", "UNKNOWN", false},
		{"success is terminal", "SUCCESS", "cancel", "merchant_1", "admin_2", "SUCCESS", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := transferTransition(tt.state, tt.action, tt.requester, tt.actor)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("transferTransition() = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}
