package main

import (
	"flag"
	"log"

	"github.com/ityuan/goPay/apps/rpc/trade"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9104", "loopback address")
	workerAddr := flag.String("worker", "127.0.0.1:9114", "private worker RPC")
	internal := flag.String("internal-key", "./secrets/internal.key", "private RPC key")
	executionKey := flag.String("execution-key", "./secrets/execution.key", "private execution RPC key")
	workerKey := flag.String("worker-key", "./secrets/worker.key", "private worker RPC key")
	channelAddr := flag.String("channel", "127.0.0.1:9103", "channel RPC")
	execAddr := flag.String("execution", "127.0.0.1:9113", "channel execution RPC")
	systemAddr := flag.String("system", "127.0.0.1:9101", "system RPC")
	ledgerAddr := flag.String("ledger", "127.0.0.1:9105", "ledger RPC")
	ledgerKey := flag.String("ledger-key", "./secrets/ledger.key", "ledger RPC key")
	secretKey := flag.String("secret-key", "./secrets/trade.key", "trade encryption key")
	merchantAddr := flag.String("merchant", "127.0.0.1:9102", "merchant RPC")
	flag.Parse()
	db, e := bootstrap.DB("mpay_trade")
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	key, e := bootstrap.Key(*internal)
	if e != nil {
		log.Fatal(e)
	}
	ek, e := bootstrap.Key(*executionKey)
	if e != nil {
		log.Fatal(e)
	}
	wk, e := bootstrap.Key(*workerKey)
	if e != nil {
		log.Fatal(e)
	}
	lk, e := bootstrap.Key(*ledgerKey)
	if e != nil {
		log.Fatal(e)
	}
	sk, e := bootstrap.Key(*secretKey)
	if e != nil {
		log.Fatal(e)
	}
	channel, e := rpcwire.Dial(*channelAddr, key)
	if e != nil {
		log.Fatal(e)
	}
	defer channel.Conn.Close()
	exec, e := rpcwire.Dial(*execAddr, ek)
	if e != nil {
		log.Fatal(e)
	}
	defer exec.Conn.Close()
	sys, e := rpcwire.Dial(*systemAddr, key)
	if e != nil {
		log.Fatal(e)
	}
	defer sys.Conn.Close()
	merchant, e := rpcwire.Dial(*merchantAddr, key)
	if e != nil {
		log.Fatal(e)
	}
	defer merchant.Conn.Close()
	ledger, e := rpcwire.Dial(*ledgerAddr, lk)
	if e != nil {
		log.Fatal(e)
	}
	defer ledger.Conn.Close()
	rt := trade.NewRuntime(db, channel, exec, sys, merchant, ledger)
	rt.Key = sk
	s := trade.Service{DB: db, Runtime: rt, Key: sk}
	go func() { log.Fatal(rpcwire.Serve(*workerAddr, wk, rt.WorkerHandle)) }()
	log.Fatal(rpcwire.Serve(*addr, key, s.Handle))
}
