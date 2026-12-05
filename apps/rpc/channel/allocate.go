package channel

import (
	"context"
	"database/sql"
	"sort"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

// allocateChannels only adds new grants. Existing grants and their limits are never overwritten.
func (s Service) allocateChannels(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64   `json:"merchant_id"`
		ChannelIDs []uint64 `json:"channel_ids"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if len(q.ChannelIDs) < 1 || len(q.ChannelIDs) > 100 {
		return nil, rpcwire.Bad("select 1 to 100 channels")
	}
	seen := map[uint64]bool{}
	for _, id := range q.ChannelIDs {
		if id == 0 || seen[id] {
			return nil, rpcwire.Bad("invalid or duplicate channel")
		}
		seen[id] = true
	}
	if e := s.merchantExists(ctx, q.MerchantID); e != nil {
		return nil, e
	}
	sort.Slice(q.ChannelIDs, func(i, j int) bool { return q.ChannelIDs[i] < q.ChannelIDs[j] })
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	added := 0
	for _, id := range q.ChannelIDs {
		var enabled int
		if e = tx.QueryRowContext(ctx, "SELECT status FROM payment_channel WHERE id=? FOR UPDATE", id).Scan(&enabled); e != nil {
			return nil, notFound(e, "channel")
		}
		if enabled != 1 {
			return nil, rpcwire.Bad("only enabled channels can be allocated")
		}
		var present int
		e = tx.QueryRowContext(ctx, "SELECT status FROM merchant_payment_channel WHERE merchant_id=? AND channel_id=? FOR UPDATE", q.MerchantID, id).Scan(&present)
		if e == nil {
			continue
		}
		if e != sql.ErrNoRows {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_payment_channel(merchant_id,channel_id,trade_limit,status) VALUES(?,?,'{}',1)", q.MerchantID, id); e != nil {
			return nil, e
		}
		added++
	}
	return map[string]int{"added": added}, tx.Commit()
}
