package merchant

import (
	"encoding/json"
	"testing"
)

func TestValidateNotificationEvent(t *testing.T) {
	tests := []struct {
		name      string
		eventID   string
		body      string
		wantError bool
	}{
		{
			name:    "payment succeeded",
			eventID: "P123:paid",
			body:    `{"event_id":"P123:paid","event_type":"payment.succeeded"}`,
		},
		{
			name:    "payment refunded",
			eventID: "R123:refunded",
			body:    `{"event_id":"R123:refunded","event_type":"payment.refunded"}`,
		},
		{
			name:      "event id mismatch",
			eventID:   "P123:paid",
			body:      `{"event_id":"other","event_type":"payment.succeeded"}`,
			wantError: true,
		},
		{
			name:      "unsupported event",
			eventID:   "P123:failed",
			body:      `{"event_id":"P123:failed","event_type":"payment.failed"}`,
			wantError: true,
		},
		{
			name:      "invalid json",
			eventID:   "P123:paid",
			body:      `{"event_id":`,
			wantError: true,
		},
		{
			name:      "empty event id",
			body:      `{"event_id":"","event_type":"payment.refunded"}`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body json.RawMessage = []byte(tt.body)
			err := validateNotificationEvent(tt.eventID, body)
			if (err != nil) != tt.wantError {
				t.Fatalf("validateNotificationEvent() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}
