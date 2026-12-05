// Package payment exposes the native merchant API. It authenticates before
// forwarding a merchant identity, never accepting merchant IDs from clients.
package payment

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/trade"
	"github.com/ityuan/goPay/pkg/payment/openauth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Gateway struct {
	Merchant, Trade, System, Ledger, Channel rpcwire.Client
	CashierKey                               []byte
	TrustedProxies                           []netip.Prefix
}

func write(w http.ResponseWriter, httpCode int, data any, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(httpCode)
	code := httpCode
	if httpCode < 300 {
		code = 0
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message, "data": data})
}

func fail(w http.ResponseWriter, e error) {
	n := 500
	msg := "operation failed"
	switch status.Code(e) {
	case codes.Unauthenticated:
		n = 401
		msg = "invalid authentication"
	case codes.PermissionDenied:
		n = 403
		msg = "permission denied"
	case codes.AlreadyExists, codes.Aborted:
		n = 409
		msg = "duplicate or conflicting request"
	case codes.InvalidArgument:
		n = 400
		msg = "invalid request"
	case codes.NotFound:
		n = 404
		msg = "payment not found"
	case codes.FailedPrecondition, codes.Unavailable, codes.DeadlineExceeded:
		n = 503
		msg = "payment service unavailable"
	}
	write(w, n, nil, msg)
}

func header(r *http.Request, k string) string {
	v := r.Header.Values(k)
	if len(v) != 1 {
		return ""
	}
	return v[0]
}

func (g Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health/live" && r.Method == "GET" {
		write(w, 200, map[string]string{"service": "payment-api"}, "success")
		return
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/portal/v1/") {
		g.portal(w, r)
		return
	}
	if r.Method == "POST" && strings.HasPrefix(path, "/callback/v1/") && strings.Count(path, "/") == 3 && openauth.ValidPath(path) && r.URL.EscapedPath() == path && r.URL.RawQuery == "" {
		g.callback(w, r)
		return
	}
	if path == "/cashier/v1/payment" && r.Method == "GET" && r.URL.RawQuery == "" {
		g.cashier(w, r)
		return
	}
	if path == "/cashier/v1/methods" || path == "/cashier/v1/select" {
		g.cashierMethod(w, r)
		return
	}
	if _, ok := merchantReadRoutes[path]; ok && r.Method == "GET" {
		g.merchantRead(w, r)
		return
	}
	if strings.HasPrefix(path, "/open/v1/refunds") {
		g.refund(w, r)
		return
	}
	create := r.Method == "POST" && path == "/open/v1/payments"
	query := r.Method == "GET" && strings.HasPrefix(path, "/open/v1/payments/") && strings.Count(path, "/") == 4
	if !create && !query || !openauth.ValidPath(path) || r.URL.EscapedPath() != path || r.URL.RawQuery != "" {
		write(w, 404, nil, "not found")
		return
	}
	if create {
		ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || ct != "application/json" {
			write(w, 415, nil, "JSON required")
			return
		}
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if e != nil {
		write(w, 400, nil, "invalid body")
		return
	}
	auth := openauth.Request{SourceIP: g.sourceIP(r), APIKey: header(r, "X-Api-Key"), Timestamp: header(r, "X-Timestamp"), Nonce: header(r, "X-Nonce"), Signature: header(r, "X-Signature"), Method: r.Method, Path: path, Body: body, IdempotencyKey: header(r, "Idempotency-Key")}
	if e = auth.Validate(time.Now()); e != nil {
		write(w, 401, nil, "invalid API authentication")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var identity struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if e = g.Merchant.Call(ctx, "open.authenticate", auth, &identity); e != nil {
		fail(w, e)
		return
	}
	var out json.RawMessage
	if query {
		e = g.Trade.Call(ctx, "open.query", map[string]any{"merchant_id": identity.MerchantID, "order_no": strings.TrimPrefix(path, "/open/v1/payments/")}, &out)
	} else {
		var p trade.CreatePayment
		if e = rpcwire.Decode(body, &p); e != nil {
			fail(w, e)
			return
		}
		var configs []struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		}
		if e = g.System.Call(ctx, "config.list", struct{}{}, &configs); e != nil {
			fail(w, e)
			return
		}
		enabled := false
		for _, c := range configs {
			if c.Key == "payment.enabled" {
				_ = json.Unmarshal(c.Value, &enabled)
			}
		}
		if !enabled {
			write(w, 503, nil, "payment execution disabled")
			return
		}
		e = g.Trade.Call(ctx, "open.create", trade.CreateRequest{MerchantID: identity.MerchantID, IdempotencyKey: auth.IdempotencyKey, Payment: p, ClientIP: p.PayerClientIP}, &out)
	}
	if e != nil {
		fail(w, e)
		return
	}
	var v trade.PaymentView
	if e = json.Unmarshal(out, &v); e != nil {
		fail(w, e)
		return
	}
	result := struct {
		trade.PaymentView
		CashierURL string `json:"cashier_url,omitempty"`
	}{PaymentView: v}
	if expiry := v.ExpiresAt.Add(time.Hour); expiry.After(time.Now()) {
		tok, e := IssueCashier(g.CashierKey, identity.MerchantID, v.OrderNo, expiry)
		if e != nil {
			fail(w, e)
			return
		}
		result.CashierURL = "/#/cashier/" + tok
	}
	write(w, 200, result, "success")
}

func (g Gateway) refund(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	create := r.Method == "POST" && path == "/open/v1/refunds"
	query := r.Method == "GET" && strings.HasPrefix(path, "/open/v1/refunds/") && strings.Count(path, "/") == 4
	if !create && !query || !openauth.ValidPath(path) || r.URL.EscapedPath() != path || r.URL.RawQuery != "" {
		write(w, 404, nil, "not found")
		return
	}
	if create {
		ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || ct != "application/json" {
			write(w, 415, nil, "JSON required")
			return
		}
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if e != nil {
		write(w, 400, nil, "invalid body")
		return
	}
	auth := openauth.Request{SourceIP: g.sourceIP(r), APIKey: header(r, "X-Api-Key"), Timestamp: header(r, "X-Timestamp"), Nonce: header(r, "X-Nonce"), Signature: header(r, "X-Signature"), Method: r.Method, Path: path, Body: body, IdempotencyKey: header(r, "Idempotency-Key")}
	if e = auth.Validate(time.Now()); e != nil {
		write(w, 401, nil, "invalid API authentication")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var identity struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if e = g.Merchant.Call(ctx, "open.authenticate", auth, &identity); e != nil {
		fail(w, e)
		return
	}
	var out json.RawMessage
	if create {
		var p struct {
			MerchantOrderNo  string `json:"merchant_order_no"`
			MerchantRefundNo string `json:"merchant_refund_no"`
			Amount           int64  `json:"amount"`
			Reason           string `json:"reason"`
		}
		if e = rpcwire.Decode(body, &p); e != nil {
			fail(w, e)
			return
		}
		e = g.Trade.Call(ctx, "refund.create", trade.CreateRefundRequest{MerchantID: identity.MerchantID, IdempotencyKey: auth.IdempotencyKey, MerchantOrderNo: p.MerchantOrderNo, MerchantRefundNo: p.MerchantRefundNo, Amount: p.Amount, Reason: p.Reason}, &out)
	} else {
		e = g.Trade.Call(ctx, "refund.query", map[string]any{"merchant_id": identity.MerchantID, "merchant_refund_no": strings.TrimPrefix(path, "/open/v1/refunds/")}, &out)
	}
	if e != nil {
		fail(w, e)
		return
	}
	write(w, 200, out, "success")
}
