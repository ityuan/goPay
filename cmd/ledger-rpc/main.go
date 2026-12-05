package main

import (
	"flag"
	"log"

	"github.com/ityuan/goPay/apps/rpc/ledger"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9105", "loopback ledger RPC")
	keyPath := flag.String("key", "./secrets/ledger.key", "private ledger RPC key")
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
	log.Fatal(rpcwire.Serve(*addr, key, (ledger.Service{DB: db}).Handle))
}
