package merchant

import (
	"context"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) listSettlementPolicies(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		AfterID uint64 `json:"after_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT p.merchant_id,p.version,p.settlement_cycle_days,p.minimum_payout_minor,p.updated_at FROM merchant_settlement_policy p JOIN merchant m ON m.id=p.merchant_id WHERE m.status=1 AND p.merchant_id>? ORDER BY p.merchant_id LIMIT 100", q.AfterID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ver uint64
		var cycle int
		var min int64
		var at time.Time
		if e = rows.Scan(&id, &ver, &cycle, &min, &at); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"merchant_id": id, "version": ver, "settlement_cycle_days": cycle, "minimum_payout_minor": min, "updated_at": at})
	}
	return out, rows.Err()
}
