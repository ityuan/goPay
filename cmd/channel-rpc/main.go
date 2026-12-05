package main

import (
	"flag"
	"log"
	_ "time/tzdata"

	"github.com/ityuan/goPay/apps/rpc/channel"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9103", "loopback address")
	systemAddr := flag.String("system", "127.0.0.1:9101", "system RPC")
	merchantAddr := flag.String("merchant", "127.0.0.1:9102", "merchant RPC")
	executionAddr := flag.String("execution", "127.0.0.1:9113", "private trade execution RPC")
	executionKey := flag.String("execution-key", "./secrets/execution.key", "private trade execution key")
	internal := flag.String("internal-key", "./secrets/internal.key", "private RPC key")
	secret := flag.String("secret-key", "./secrets/channel.key", "private encryption key")
	flag.Parse()
	db, e := bootstrap.DB("mpay_channel")
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	k, e := bootstrap.Key(*internal)
	if e != nil {
		log.Fatal(e)
	}
	sk, e := bootstrap.Key(*secret)
	if e != nil {
		log.Fatal(e)
	}
	m, e := rpcwire.Dial(*merchantAddr, k)
	if e != nil {
		log.Fatal(e)
	}
	defer m.Conn.Close()
	sys, e := rpcwire.Dial(*systemAddr, k)
	if e != nil {
		log.Fatal(e)
	}
	defer sys.Conn.Close()
	ek, e := bootstrap.Key(*executionKey)
	if e != nil {
		log.Fatal(e)
	}
	s := channel.Service{DB: db, Key: sk, Merchant: m, System: sys}
	if e = s.SyncPlugins(); e != nil {
		log.Fatal(e)
	}
	go func() { log.Fatal(rpcwire.Serve(*executionAddr, ek, s.Execute)) }()
	log.Fatal(rpcwire.Serve(*addr, k, s.Handle))
}
