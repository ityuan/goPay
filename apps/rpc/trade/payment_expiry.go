package trade

import (
	"context"
	"encoding/json"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Resolve only for a genuinely new order, after idempotency lookups. The original
// merchant request remains the hashed payload; config changes cannot turn a replay
// into a conflict or move the deadline of an already-created order.
func (s Service) paymentExpiry(ctx context.Context, requested int) (int, error) {
	limit := 900 // Standalone domain usage without a runtime uses the bootstrap default.
	if s.Runtime != nil {
		unavailable := status.Error(codes.Unavailable, "payment expiry configuration unavailable")
		if s.Runtime.System.Conn == nil {
			return 0, unavailable
		}
		call, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var items []struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		}
		if e := s.Runtime.System.Call(call, "config.list", struct{}{}, &items); e != nil {
			return 0, unavailable
		}
		found := false
		for _, item := range items {
			if item.Key == "payment.expire_seconds" {
				if json.Unmarshal(item.Value, &limit) != nil || limit < 60 || limit > 86400 {
					return 0, unavailable
				}
				found = true
				break
			}
		}
		if !found {
			return 0, unavailable
		}
	}
	if requested == 0 || requested > limit {
		return limit, nil
	}
	return requested, nil
}
