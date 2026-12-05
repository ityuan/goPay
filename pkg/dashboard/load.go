package dashboard

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/ityuan/goPay/pkg/presentation"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

type Access struct {
	Admin          bool   `json:"admin"`
	MerchantID     uint64 `json:"-"`
	Orders         bool   `json:"orders"`
	Refunds        bool   `json:"refunds"`
	Notifications  bool   `json:"notifications"`
	Transfers      bool   `json:"transfers"`
	Funds          bool   `json:"funds"`
	Channels       bool   `json:"channels"`
	Merchants      bool   `json:"merchants"`
	Reconciliation bool   `json:"reconciliation"`
	Health         bool   `json:"health"`
}
type Clients struct {
	Trade, Ledger, Channel, Merchant rpcwire.Client
	Health                           func(context.Context) any
}
type Module struct {
	State string          `json:"state"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}
type Response struct {
	Trade    Module    `json:"trade"`
	Ledger   Module    `json:"ledger"`
	Channels Module    `json:"channels"`
	Merchant Module    `json:"merchant"`
	Health   Module    `json:"health"`
	Access   Access    `json:"access"`
	AsOf     time.Time `json:"as_of"`
	Timezone string    `json:"timezone"`
}

func fetch(ctx context.Context, client rpcwire.Client, action string, body any) Module {
	if client.Conn == nil {
		return Module{State: "error", Error: "服务暂不可用，请稍后重试"}
	}
	call, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var data json.RawMessage
	if e := client.Call(call, action, body, &data); e != nil {
		return Module{State: "error", Error: "数据加载失败，请重试"}
	}
	return Module{State: "ready", Data: data}
}
func Load(ctx context.Context, q Query, a Access, c Clients) (Response, error) {
	q.AsOf = time.Now().UTC()
	q.GlobalTodos = a.Admin
	if !a.Admin {
		q.MerchantID = a.MerchantID
		if q.MerchantID == 0 {
			return Response{}, rpcwire.Bad("merchant required")
		}
	}
	q.Orders = a.Orders
	q.Refunds = a.Refunds
	q.Notifications = a.Notifications
	q.Transfers = a.Transfers
	q.Ranking = a.Admin && a.Merchants
	q.Channels = a.Admin && a.Channels
	q.Funds = a.Funds && !a.Admin
	q.Reconciliation = a.Admin && a.Reconciliation
	if _, e := q.Window(); e != nil {
		return Response{}, e
	}
	out := Response{Access: a, AsOf: q.AsOf, Timezone: "Asia/Shanghai", Channels: Module{State: "forbidden"}, Merchant: Module{State: "forbidden"}, Health: Module{State: "forbidden"}}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		out.Trade = fetch(ctx, c.Trade, "trade.dashboard", q)
		if out.Trade.State != "ready" {
			return
		}
		out.Trade.Data = presentation.ChannelNames(ctx, out.Trade.Data, c.Channel)
		// Resolve a bounded ranking by domain RPC, not a cross-schema query or a capped dictionary.
		if q.Ranking {
			var data map[string]json.RawMessage
			if json.Unmarshal(out.Trade.Data, &data) != nil {
				return
			}
			var rows []map[string]json.RawMessage
			if json.Unmarshal(data["ranking"], &rows) != nil {
				return
			}
			for _, row := range rows {
				var id uint64
				_ = json.Unmarshal(row["merchant_id"], &id)
				m := fetch(ctx, c.Merchant, "merchant.get", map[string]uint64{"id": id})
				if m.State != "ready" {
					continue
				}
				var merchant struct {
					Name string `json:"name"`
				}
				if json.Unmarshal(m.Data, &merchant) == nil {
					row["merchant_name"], _ = json.Marshal(merchant.Name)
				}
			}
			data["ranking"], _ = json.Marshal(rows)
			out.Trade.Data, _ = json.Marshal(data)
		}
	}()
	go func() { defer wg.Done(); out.Ledger = fetch(ctx, c.Ledger, "ledger.dashboard", q) }()
	if !a.Admin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Merchant = fetch(ctx, c.Merchant, "merchant.get", map[string]uint64{"id": q.MerchantID})
		}()
	}
	if a.Health && c.Health != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, e := json.Marshal(c.Health(ctx))
			if e != nil {
				out.Health = Module{State: "error", Error: "服务检查暂不可用"}
			} else {
				out.Health = Module{State: "ready", Data: data}
			}
		}()
	}
	wg.Wait()
	if a.Admin && a.Channels {
		var trade struct {
			Amounts []struct {
				ID uint64 `json:"channel_id"`
			} `json:"channel_amounts"`
			Attempts []struct {
				ID uint64 `json:"channel_id"`
			} `json:"channels"`
		}
		_ = json.Unmarshal(out.Trade.Data, &trade)
		ids := []uint64{}
		seen := map[uint64]bool{}
		for _, group := range [][]struct {
			ID uint64 `json:"channel_id"`
		}{trade.Amounts, trade.Attempts} {
			for _, item := range group {
				if item.ID > 0 && !seen[item.ID] && len(ids) < 20 {
					seen[item.ID] = true
					ids = append(ids, item.ID)
				}
			}
		}
		out.Channels = fetch(ctx, c.Channel, "channel.dashboard", map[string]any{"merchant_id": q.MerchantID, "channel_id": q.ChannelID, "ids": ids})
	}
	return out, nil
}
