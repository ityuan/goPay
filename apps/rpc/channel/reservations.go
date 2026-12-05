package channel

import (
	"context"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) quotaReservations(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		ChannelID  uint64 `json:"channel_id"`
		PayNo      string `json:"pay_no"`
		State      string `json:"state"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.PayNo != "" && !execNo.MatchString(q.PayNo) || q.State != "" && q.State != "RESERVED" && q.State != "CONFIRMED" && q.State != "RELEASED" {
		return nil, rpcwire.Bad("invalid reservation filter")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT pay_no,merchant_id,channel_id,amount,status,reserved_at,confirmed_at,released_at FROM channel_quota_reservation WHERE (?=0 OR merchant_id=?) AND (?=0 OR channel_id=?) AND (?='' OR pay_no=?) AND (?='' OR status=?) ORDER BY reserved_at DESC,pay_no DESC LIMIT 200", q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID, q.PayNo, q.PayNo, q.State, q.State)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var no, state string
		var mid, cid uint64
		var amt int64
		var reserved time.Time
		var confirmed, released *time.Time
		if e = rows.Scan(&no, &mid, &cid, &amt, &state, &reserved, &confirmed, &released); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"pay_no": no, "merchant_id": mid, "channel_id": cid, "amount": amt, "state": state, "reserved_at": reserved, "confirmed_at": confirmed, "released_at": released})
	}
	return out, rows.Err()
}
