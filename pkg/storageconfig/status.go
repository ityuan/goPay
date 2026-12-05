package storageconfig

import "time"

// Status contains no connection credentials.
type Status struct {
	State           string    `json:"state"`
	CheckedAt       time.Time `json:"checked_at"`
	IntervalSeconds int       `json:"interval_seconds"`
}
