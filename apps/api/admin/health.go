package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/ityuan/goPay/pkg/storageconfig"
)

type healthItem struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
}

func (g *Gateway) healthOverview(ctx context.Context) any {
	names := []string{"system", "merchant", "channel", "trade", "ledger"}
	rows := make([]healthItem, len(names)+1)
	rows[0] = healthItem{Name: "admin-api", Status: "READY"}
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			started := time.Now()
			item := healthItem{Name: name, Status: "UNAVAILABLE"}
			client, ok := g.Clients[name]
			if ok && client.Conn != nil {
				call, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				var result map[string]string
				if e := client.Call(call, "health.ready", struct{}{}, &result); e == nil && result["status"] == "READY" {
					item.Status = "READY"
				}
			}
			item.DurationMS = time.Since(started).Milliseconds()
			rows[i+1] = item
		}(i, name)
	}
	wg.Wait()
	storage := g.storageStatus(ctx)
	rows = append(rows, healthItem{Name: "object-storage", Status: storage.State})
	return map[string]any{"checked_at": time.Now().UTC(), "items": rows, "scope": "RPC_DATABASE_READINESS_AND_STORAGE_MONITOR"}
}

func (g *Gateway) storageStatus(ctx context.Context) storageconfig.Status {
	fallback := storageconfig.Status{State: "UNAVAILABLE"}
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(c, http.MethodGet, "http://127.0.0.1:9092/status", nil)
	if e != nil {
		return fallback
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, e := client.Do(req)
	if e != nil {
		return fallback
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fallback
	}
	var s storageconfig.Status
	if e = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&s); e != nil {
		return fallback
	}
	if s.State != "READY" && s.State != "DISABLED" && s.State != "PENDING" && s.State != "UNAVAILABLE" {
		return fallback
	}
	if s.State == "PENDING" {
		return s
	}
	if s.CheckedAt.IsZero() || s.IntervalSeconds < 30 || s.IntervalSeconds > 3600 || time.Since(s.CheckedAt) > time.Duration(s.IntervalSeconds*2+120)*time.Second {
		return fallback
	}
	return s
}
