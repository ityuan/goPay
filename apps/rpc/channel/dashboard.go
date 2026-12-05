package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/ityuan/goPay/apps/rpc/channel/internal/repository"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) dashboard(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64   `json:"merchant_id"`
		ChannelID  uint64   `json:"channel_id"`
		IDs        []uint64 `json:"ids"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if len(q.IDs) > 20 {
		return nil, rpcwire.Bad("too many channel ids")
	}
	// Combine the period's leading channels with current configured channels.
	args := []any{q.ChannelID, q.ChannelID, q.MerchantID, q.MerchantID}
	order := "c.status DESC,c.id DESC"
	if len(q.IDs) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(q.IDs)), ",")
		order = "(c.id IN (" + marks + ")) DESC," + order
		for _, id := range q.IDs {
			if id == 0 {
				return nil, rpcwire.Bad("invalid channel")
			}
			args = append(args, id)
		}
	}
	rows, e := s.DB.QueryContext(ctx, `SELECT c.id,c.channel_name,c.channel_code,c.status,m.name,m.code FROM payment_channel c JOIN payment_method m ON m.id=c.payment_method_id WHERE (?=0 OR c.id=?) AND (?=0 OR EXISTS(SELECT 1 FROM merchant_payment_channel a WHERE a.channel_id=c.id AND a.merchant_id=?)) ORDER BY `+order+` LIMIT 20`, args...)
	if e != nil {
		return nil, e
	}
	result := []map[string]any{}
	for rows.Next() {
		var id uint64
		var name, code, method, methodCode string
		var state int
		if e = rows.Scan(&id, &name, &code, &state, &method, &methodCode); e != nil {
			rows.Close()
			return nil, e
		}
		result = append(result, map[string]any{"channel_id": id, "channel_name": name, "channel_code": code, "status": state, "method_name": method, "payment_method": methodCode})
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	zone, e := s.businessZone(ctx)
	if e != nil {
		return nil, e
	}
	checkedAt := time.Now().UTC()
	for _, row := range result {
		body, _ := json.Marshal(map[string]any{"channel_id": row["channel_id"], "merchant_id": q.MerchantID})
		snapshot, e := s.quota(ctx, body)
		if e != nil {
			row["quota_error"] = "额度暂不可用"
		} else {
			v := snapshot.(repository.Snapshot)
			quota := map[string]any{"business_date": v.Day, "platform": dashboardScope(v.Platform)}
			if v.Merchant != nil {
				quota["merchant"] = dashboardScope(*v.Merchant)
			}
			row["quota"] = quota
		}
	}
	return map[string]any{"checked_at": checkedAt, "timezone": zone.String(), "items": result, "limit": 20, "scope": fmt.Sprint(q.MerchantID)}, nil
}

func dashboardScope(v repository.ScopeSnapshot) map[string]any {
	var remaining any
	if v.Remaining != nil {
		remaining = strconv.FormatInt(*v.Remaining, 10)
	}
	return map[string]any{"daily_enabled": v.DailyEnabled, "limit": strconv.FormatInt(v.Limit, 10), "success_amount": strconv.FormatInt(v.Success, 10), "pending_amount": strconv.FormatInt(v.Pending, 10), "remaining": remaining}
}
