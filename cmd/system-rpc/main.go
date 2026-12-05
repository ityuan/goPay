package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:9101", "loopback RPC address")
	internal := flag.String("internal-key", "./secrets/internal.key", "private key file")
	runtimeAddr := flag.String("storage-runtime", "127.0.0.1:9115", "dedicated storage runtime RPC")
	runtimeKeyPath := flag.String("storage-runtime-key", "./secrets/storage-runtime.key", "dedicated runtime service key")
	jwt := flag.String("jwt-key", "./secrets/jwt.key", "private JWT key file")
	install := flag.String("install", "", "initial administrator username (CLI only)")
	flag.Parse()
	runtimeHost, _, runtimeAddrErr := net.SplitHostPort(*runtimeAddr)
	runtimeIP := net.ParseIP(runtimeHost)
	if runtimeAddrErr != nil || runtimeIP == nil || !runtimeIP.IsLoopback() {
		log.Fatal("storage runtime RPC must bind to a literal loopback address")
	}
	db, e := bootstrap.DB("mpay_system")
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	key, e := bootstrap.Key(*jwt)
	if e != nil {
		log.Fatal(e)
	}
	s := system.Service{DB: db, JWTKey: key}
	if *install != "" {
		// Read password from stdin; use a silent terminal prompt or secret pipe.
		fmt.Fprintln(os.Stderr, "Read initial administrator password from stdin")
		scan := bufio.NewScanner(os.Stdin)
		if !scan.Scan() {
			log.Fatal("password required")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if e = s.Install(ctx, *install, strings.TrimSuffix(scan.Text(), "\r")); e != nil {
			log.Fatal(e)
		}
		fmt.Println("Installation complete")
		return
	}
	k, e := bootstrap.Key(*internal)
	if e != nil {
		log.Fatal(e)
	}
	configKey, e := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("GOPAY_CONFIG_ENCRYPTION_KEY")))
	if e != nil || len(configKey) != 32 || bytes.Equal(configKey, make([]byte, 32)) {
		log.Fatal("GOPAY_CONFIG_ENCRYPTION_KEY must contain 32 random bytes encoded as Base64")
	}
	runtimeKey, e := bootstrap.Key(*runtimeKeyPath)
	if e != nil {
		log.Fatal(e)
	}
	if bytes.Equal(runtimeKey, k) || bytes.Equal(runtimeKey, configKey) || bytes.Equal(runtimeKey, key) || bytes.Equal(configKey, key) || bytes.Equal(configKey, k) || bytes.Equal(key, k) {
		log.Fatal("JWT, internal RPC, configuration and storage runtime keys must be independent")
	}
	s.ConfigKey = configKey
	s.StorageAllowed = os.Getenv("GOPAY_STORAGE_ALLOWED_ENDPOINTS")
	go func() { log.Fatal(rpcwire.Serve(*runtimeAddr, runtimeKey, s.RuntimeHandle)) }()
	log.Fatal(rpcwire.Serve(*addr, k, s.Handle))
}
