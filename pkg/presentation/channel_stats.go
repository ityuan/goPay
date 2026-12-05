package presentation

import (
	"context"
	"encoding/json"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"time"
)

// ChannelStatsNames labels the platform aggregate and resolves only the selected
// merchant already present in the authorized response. No merchant list is read.
func ChannelStatsNames(ctx context.Context, raw json.RawMessage, selected uint64, client rpcwire.Client) json.RawMessage {
	return withChannelStatsNames(raw, selected, func(id uint64) string {
		if client.Conn == nil {
			return ""
		}
		call, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var merchant struct {
			Name string `json:"name"`
		}
		if client.Call(call, "merchant.get", map[string]uint64{"id": id}, &merchant) != nil {
			return ""
		}
		return merchant.Name
	})
}
func withChannelStatsNames(raw json.RawMessage, selected uint64, lookup func(uint64) string) json.RawMessage {
	var data map[string][]map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		return raw
	}
	name := ""
	resolved := false
	for _, key := range []string{"daily", "pending"} {
		for _, row := range data[key] {
			var id uint64
			if json.Unmarshal(row["merchant_id"], &id) != nil {
				continue
			}
			label := "商户名称暂不可用"
			if id == 0 {
				label = "平台汇总"
			} else if id == selected {
				if !resolved {
					name = lookup(id)
					resolved = true
				}
				if name != "" {
					label = name
				}
			}
			row["merchant_name"], _ = json.Marshal(label)
		}
	}
	result, e := json.Marshal(data)
	if e != nil {
		return raw
	}
	return result
}
