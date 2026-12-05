package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

// Only liveness endpoints are exposed at this stage. RPC and payment
// routes must not be exposed until authentication and persistence exist.
func main() {
	name := flag.String("name", "admin-api", "API service name")
	host := flag.String("host", "127.0.0.1", "deployment bind address")
	port := flag.Int("port", 8080, "deployment port")
	flag.Parse()
	switch *name {
	case "admin-api", "merchant-api", "payment-api":
	default:
		fmt.Fprintln(os.Stderr, "unsupported API service")
		os.Exit(2)
	}
	server := rest.MustNewServer(rest.RestConf{Host: *host, Port: *port})
	defer server.Stop()
	server.AddRoutes([]rest.Route{{
		Method: http.MethodGet,
		Path:   "/health/live",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			httpx.OkJson(w, map[string]string{"service": *name, "status": "alive", "stage": "bootstrap"})
		},
	}})
	server.Start()
}
