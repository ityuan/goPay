package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("trade", "127.0.0.1:9114", "private trade worker RPC")
	keyPath := flag.String("worker-key", "./secrets/worker.key", "private worker RPC key")
	flag.Parse()
	key, e := bootstrap.Key(*keyPath)
	if e != nil {
		log.Fatal(e)
	}
	c, e := rpcwire.Dial(*addr, key)
	if e != nil {
		log.Fatal(e)
	}
	defer c.Conn.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		callCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
		var out struct {
			RetryCategories []string `json:"retry_categories"`
		}
		e := c.Call(callCtx, "worker.tick", struct{}{}, &out)
		cancel()
		if e != nil {
			log.Print("worker RPC unavailable; retry scheduled")
		} else if len(out.RetryCategories) > 0 {
			log.Printf("retry categories: %v", out.RetryCategories)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
