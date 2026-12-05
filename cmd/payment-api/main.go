package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/ityuan/goPay/apps/api/payment"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8081", "development HTTP address")
	merchant := flag.String("merchant", "127.0.0.1:9102", "merchant RPC")
	trade := flag.String("trade", "127.0.0.1:9104", "trade RPC")
	system := flag.String("system", "127.0.0.1:9101", "system RPC")
	channel := flag.String("channel", "127.0.0.1:9103", "channel RPC")
	ledger := flag.String("ledger", "127.0.0.1:9105", "ledger RPC")
	ledgerKeyPath := flag.String("ledger-key", "./secrets/ledger.key", "ledger RPC key file")
	cashierPath := flag.String("cashier-key", "./secrets/cashier.key", "cashier signing key file")
	keyPath := flag.String("internal-key", "./secrets/internal.key", "RPC key file")
	trustedProxyCIDRs := flag.String("trusted-proxy-cidrs", "", "comma-separated trusted ingress CIDRs; default no forwarding trust")
	flag.Parse()
	proxies, e := payment.ParseTrustedProxies(*trustedProxyCIDRs)
	if e != nil {
		log.Fatal(e)
	}
	host, _, e := net.SplitHostPort(*addr)
	if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("development API must bind to loopback")
	}
	key, e := bootstrap.Key(*keyPath)
	if e != nil {
		log.Fatal(e)
	}
	ck, e := bootstrap.Key(*cashierPath)
	if e != nil {
		log.Fatal(e)
	}
	lk, e := bootstrap.Key(*ledgerKeyPath)
	if e != nil {
		log.Fatal(e)
	}
	m, e := rpcwire.Dial(*merchant, key)
	if e != nil {
		log.Fatal(e)
	}
	defer m.Conn.Close()
	t, e := rpcwire.Dial(*trade, key)
	if e != nil {
		log.Fatal(e)
	}
	defer t.Conn.Close()
	s, e := rpcwire.Dial(*system, key)
	if e != nil {
		log.Fatal(e)
	}
	defer s.Conn.Close()
	ch, e := rpcwire.Dial(*channel, key)
	if e != nil {
		log.Fatal(e)
	}
	defer ch.Conn.Close()
	l, e := rpcwire.Dial(*ledger, lk)
	if e != nil {
		log.Fatal(e)
	}
	defer l.Conn.Close()
	srv := http.Server{Addr: *addr, Handler: payment.Gateway{Merchant: m, Trade: t, System: s, Ledger: l, Channel: ch, CashierKey: ck, TrustedProxies: proxies}, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	log.Fatal(srv.ListenAndServe())
}
