package channel

import (
	"context"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) collectionList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	rows, e := s.DB.QueryContext(ctx, `SELECT pm.code,pm.name,mc.fee_bp,c.id,c.channel_name,c.plugin_code,mc.status,pm.status,g.status,a.status,c.status
 FROM merchant_payment_config mc JOIN payment_method pm ON pm.id=mc.payment_method_id JOIN channel_group g ON g.id=mc.channel_group_id
 JOIN channel_group_item gi ON gi.group_id=g.id JOIN payment_channel c ON c.id=gi.channel_id
 JOIN merchant_payment_channel a ON a.channel_id=c.id AND a.merchant_id=mc.merchant_id
 WHERE mc.merchant_id=? AND c.payment_method_id=mc.payment_method_id ORDER BY pm.code,c.id LIMIT 500`, q.MerchantID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var method, name, channel, plugin string
		var id uint64
		var fee, config, methodStatus, groupStatus, authorization, channelStatus int
		if e = rows.Scan(&method, &name, &fee, &id, &channel, &plugin, &config, &methodStatus, &groupStatus, &authorization, &channelStatus); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"method": method, "method_name": name, "fee_bp": fee, "channel_id": id, "channel_name": channel, "plugin_code": plugin, "configured_enabled": config == 1 && methodStatus == 1 && groupStatus == 1 && authorization == 1 && channelStatus == 1})
	}
	return out, rows.Err()
}
