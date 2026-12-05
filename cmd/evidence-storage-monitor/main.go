package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/ityuan/goPay/apps/api/admin"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/storageconfig"
)

var state atomic.Value

func current() storageconfig.Status {
	if v := state.Load(); v != nil {
		return v.(storageconfig.Status)
	}
	return storageconfig.Status{State: "PENDING", IntervalSeconds: 300}
}

func metrics() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		s := current()
		if s.State != "READY" && s.State != "DISABLED" {
			http.Error(w, "object storage unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(s.State + "\n"))
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(current())
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		s := current()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "gopay_evidence_s3_healthy %d\n", boolInt(s.State == "READY"))
		_, _ = fmt.Fprintf(w, "gopay_evidence_s3_disabled %d\n", boolInt(s.State == "DISABLED"))
		ts := int64(0)
		if !s.CheckedAt.IsZero() {
			ts = s.CheckedAt.Unix()
		}
		_, _ = fmt.Fprintf(w, "gopay_evidence_monitor_last_check_timestamp_seconds %d\n", ts)
	})
	return mux
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func check(ctx context.Context, manager *admin.StorageManager) storageconfig.Status {
	store, cfg, err := manager.Resolve(ctx)
	result := storageconfig.Status{State: "UNAVAILABLE", IntervalSeconds: cfg.MonitorIntervalSeconds}
	if result.IntervalSeconds < 30 || result.IntervalSeconds > 3600 {
		result.IntervalSeconds = 30
	}
	if errors.Is(err, admin.ErrStorageDisabled) {
		result.State = "DISABLED"
	} else if err == nil && store.HealthCheck(ctx) == nil {
		result.State = "READY"
	}
	result.CheckedAt = time.Now().UTC()
	return result
}

func main() {
	addr := flag.String("system-storage", "127.0.0.1:9115", "storage runtime RPC")
	keyPath := flag.String("storage-runtime-key", "./secrets/storage-runtime.key", "private runtime RPC key")
	flag.Parse()
	host, _, addrErr := net.SplitHostPort(*addr)
	ip := net.ParseIP(host)
	if addrErr != nil || ip == nil || !ip.IsLoopback() {
		log.Fatal("storage runtime RPC must be a literal loopback address")
	}
	key, err := bootstrap.Key(*keyPath)
	if err != nil {
		log.Fatal(err)
	}
	rpc, err := rpcwire.Dial(*addr, key)
	if err != nil {
		log.Fatal(err)
	}
	defer rpc.Conn.Close()
	manager := admin.NewStorageManager(rpc, os.Getenv("GOPAY_STORAGE_ALLOWED_ENDPOINTS"))
	metricsAddr := os.Getenv("GOPAY_EVIDENCE_METRICS_ADDR")
	if metricsAddr == "" {
		metricsAddr = "127.0.0.1:9092"
	}
	srv := &http.Server{Addr: metricsAddr, Handler: metrics(), ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Fatal("storage metrics listener failed")
		}
	}()
	for {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		result := check(c, manager)
		cancel()
		state.Store(result)
		log.Printf("object storage health: %s", result.State)
		time.Sleep(time.Duration(result.IntervalSeconds) * time.Second)
	}
}
