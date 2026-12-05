package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/ityuan/goPay/apps/rpc/ledger"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	merchant := flag.String("merchant", "127.0.0.1:9102", "merchant RPC")
	keyPath := flag.String("internal-key", "./secrets/internal.key", "RPC key")
	flag.Parse()
	db, e := bootstrap.DB("mpay_ledger")
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	key, e := bootstrap.Key(*keyPath)
	if e != nil {
		log.Fatal(e)
	}
	m, e := rpcwire.Dial(*merchant, key)
	if e != nil {
		log.Fatal(e)
	}
	defer m.Conn.Close()
	s := ledger.Service{DB: db}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	nextPlan := time.Time{}
	for {
		call, cancel := context.WithTimeout(ctx, 40*time.Second)
		if e = s.RunSettlementTask(call); e != nil {
			log.Print("settlement task needs retry or review")
		}
		cancel()
		if time.Now().After(nextPlan) {
			call, cancel = context.WithTimeout(ctx, 40*time.Second)
			var after uint64
			for call.Err() == nil {
				var rows []ledger.SettlementPolicySnapshot
				if e = m.Call(call, "merchant.settlement-policy.list-due", map[string]uint64{"after_id": after}, &rows); e != nil {
					log.Print("merchant policy scan unavailable")
					break
				}
				if len(rows) == 0 {
					break
				}
				for _, p := range rows {
					if e = s.SnapshotMerchantPlan(call, p, time.Now()); e != nil {
						log.Print("merchant plan snapshot unavailable")
					}
					after = p.MerchantID
				}
				if len(rows) < 100 {
					break
				}
			}
			cancel()
			nextPlan = time.Now().Add(time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
