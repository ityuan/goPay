package dashboard

import (
	"context"
	"encoding/json"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"net"
	"sync"
	"testing"
	"time"
)

func TestWindowBeijingAndEqualProgress(t *testing.T) {
	now := time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC)
	w, e := (Query{AsOf: now}).Window()
	if e != nil {
		t.Fatal(e)
	}
	if !w.Start.Equal(time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)) || w.End.Sub(w.Start) != 30*time.Minute || w.PreviousEnd.Sub(w.PreviousStart) != 30*time.Minute || !w.Hourly {
		t.Fatalf("wrong Shanghai boundary: %+v", w)
	}
	w, e = (Query{AsOf: now, FromDate: "2026-11-29", ToDate: "2026-12-05"}).Window()
	if e != nil || w.Days != 7 || w.Hourly || w.Start.Sub(w.PreviousStart) != 7*24*time.Hour || w.End.Sub(w.Start) != w.PreviousEnd.Sub(w.PreviousStart) {
		t.Fatalf("unequal prior: %+v %v", w, e)
	}
	for _, q := range []Query{{FromDate: "2026-12-06"}, {FromDate: "2026-01-01"}, {FromDate: "2026-12-05", ToDate: "2026-12-04"}, {FromDate: "invalid"}} {
		q.AsOf = now
		if _, e = q.Window(); e == nil {
			t.Fatalf("accepted %+v", q)
		}
	}
	a, b, e := DateBounds("2026-12-05", "2026-12-05", "Asia/Shanghai")
	if e != nil || !a.Equal(time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)) || b.Sub(a) != 24*time.Hour {
		t.Fatal(a, b, e)
	}
	if _, _, e = DateBounds("2026-12-05", "2026-12-05", "browser arbitrary timezone"); e == nil {
		t.Fatal("accepted timezone")
	}
}
func TestLoadAssignsScopeAndIsolatesModuleFailures(t *testing.T) {
	var mu sync.Mutex
	captured := map[string]Query{}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	key := make([]byte, 32)
	server := rpcwire.NewServer(key, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action == "merchant.get" {
			var body map[string]uint64
			if e := json.Unmarshal(c.Body, &body); e != nil {
				return nil, e
			}
			if body["id"] != 42 {
				t.Error("wrong merchant")
			}
			return map[string]any{"id": 42, "name": "测试商户"}, nil
		}
		var q Query
		if e := rpcwire.Decode(c.Body, &q); e != nil {
			return nil, e
		}
		mu.Lock()
		captured[c.Action] = q
		mu.Unlock()
		return map[string]any{"current": map[string]any{"amount": "0"}}, nil
	})
	go server.Serve(listener)
	defer server.Stop()
	client, e := rpcwire.Dial(listener.Addr().String(), key)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Conn.Close()
	out, e := Load(context.Background(), Query{MerchantID: 99, GlobalTodos: true, Orders: true, Refunds: true, Ranking: true, Channels: true, Funds: true, Reconciliation: true}, Access{MerchantID: 42, Orders: true}, Clients{Trade: client, Merchant: client})
	if e != nil {
		t.Fatal(e)
	}
	if out.Trade.State != "ready" || out.Ledger.State != "error" || out.Channels.State != "forbidden" || out.Health.State != "forbidden" || out.Merchant.State != "ready" {
		t.Fatalf("module isolation: %+v", out)
	}
	mu.Lock()
	q := captured["trade.dashboard"]
	mu.Unlock()
	if q.MerchantID != 42 || q.GlobalTodos || q.Ranking || q.Channels || q.Funds || q.Reconciliation || q.Refunds || !q.Orders || q.AsOf.IsZero() {
		t.Fatalf("untrusted flags escaped: %+v", q)
	}
	if _, e = Load(context.Background(), Query{MerchantID: 99}, Access{}, Clients{}); e == nil {
		t.Fatal("merchant zero allowed")
	}
}
