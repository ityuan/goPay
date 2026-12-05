package main

import (
	"flag"
	"log"

	"github.com/ityuan/goPay/apps/rpc/merchant"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9102", "loopback address")
	internal := flag.String("internal-key", "./secrets/internal.key", "private RPC key")
	secret := flag.String("secret-key", "./secrets/merchant.key", "private encryption key")
	flag.Parse()
	db, e := bootstrap.DB("mpay_merchant")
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
	s := merchant.Service{DB: db, Key: sk}
	log.Fatal(rpcwire.Serve(*addr, k, s.Handle))
}
