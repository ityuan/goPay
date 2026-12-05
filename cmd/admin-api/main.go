package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/ityuan/goPay/apps/api/admin"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "loopback HTTP address")
	system := flag.String("system", "127.0.0.1:9101", "system RPC")
	merchant := flag.String("merchant", "127.0.0.1:9102", "merchant RPC")
	channel := flag.String("channel", "127.0.0.1:9103", "channel RPC")
	trade := flag.String("trade", "127.0.0.1:9104", "trade RPC")
	ledger := flag.String("ledger", "127.0.0.1:9105", "ledger RPC")
	storageAddr := flag.String("system-storage", "127.0.0.1:9115", "storage runtime RPC")
	storageKeyPath := flag.String("storage-runtime-key", "./secrets/storage-runtime.key", "private runtime RPC key")
	ledgerKeyPath := flag.String("ledger-key", "./secrets/ledger.key", "private ledger RPC key")

	internal := flag.String("internal-key", "./secrets/internal.key", "private RPC key")
	flag.Parse()
	host, _, e := net.SplitHostPort(*addr)
	if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("development API must bind to loopback")
	}
	storageHost, _, e := net.SplitHostPort(*storageAddr)
	if e != nil || net.ParseIP(storageHost) == nil || !net.ParseIP(storageHost).IsLoopback() {
		log.Fatal("storage runtime RPC must be a literal loopback address")
	}
	k, e := bootstrap.Key(*internal)
	if e != nil {
		log.Fatal(e)
	}
	clients := map[string]rpcwire.Client{}
	for name, address := range map[string]string{"system": *system, "merchant": *merchant, "channel": *channel, "trade": *trade} {
		c, e := rpcwire.Dial(address, k)
		if e != nil {
			log.Fatal(e)
		}
		defer c.Conn.Close()
		clients[name] = c
	}
	ledgerKey, e := bootstrap.Key(*ledgerKeyPath)
	if e != nil {
		log.Fatal(e)
	}
	ledgerClient, e := rpcwire.Dial(*ledger, ledgerKey)
	if e != nil {
		log.Fatal(e)
	}
	defer ledgerClient.Conn.Close()
	clients["ledger"] = ledgerClient
	storageKey, e := bootstrap.Key(*storageKeyPath)
	if e != nil {
		log.Fatal(e)
	}
	storageRPC, e := rpcwire.Dial(*storageAddr, storageKey)
	if e != nil {
		log.Fatal(e)
	}
	defer storageRPC.Conn.Close()
	storage := admin.NewStorageManager(storageRPC, os.Getenv("GOPAY_STORAGE_ALLOWED_ENDPOINTS"))
	// Explicit HTTP limits and no request-body logging (credentials).
	s := http.Server{Addr: *addr, Handler: &admin.Gateway{Clients: clients, Storage: storage}, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 90 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	log.Fatal(s.ListenAndServe())
}
