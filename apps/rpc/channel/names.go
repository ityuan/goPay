package channel

import (
	"context"
	"fmt"
	"strings"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

// Internal RPC only; public gateways resolve names from authorized result IDs.
func (s Service) channelNames(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		IDs []uint64 `json:"ids"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if len(q.IDs) < 1 || len(q.IDs) > 500 {
		return nil, rpcwire.Bad("1 to 500 channel ids required")
	}
	args := make([]any, len(q.IDs))
	for i, id := range q.IDs {
		if id == 0 {
			return nil, rpcwire.Bad("invalid channel id")
		}
		args[i] = id
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,channel_name FROM payment_channel WHERE id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+")", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id uint64
		var name string
		if e = rows.Scan(&id, &name); e != nil {
			return nil, e
		}
		names[fmt.Sprint(id)] = name
	}
	return names, rows.Err()
}
