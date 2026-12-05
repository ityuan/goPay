package payment

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/payment/openauth"
	"github.com/ityuan/goPay/pkg/presentation"
)

type merchantReadRoute struct {
	action  string
	service string
	allowed map[string]bool
}

var merchantReadRoutes = map[string]merchantReadRoute{
	"/open/v1/dashboard":      {action: "dashboard.overview", service: "dashboard", allowed: map[string]bool{"from_date": true, "to_date": true}},
	"/open/v1/payment-orders": {action: "payment-order.list", service: "trade", allowed: map[string]bool{"status": true, "channel_id": true, "from_date": true, "to_date": true, "limit": true, "before_created_at": true, "before_no": true, "timezone": true, "time_basis": true}},
	"/open/v1/payment-order":  {action: "payment-order.get", service: "trade", allowed: map[string]bool{"biz_no": true}},
	"/open/v1/overview":       {action: "trade.stats.overview", service: "trade", allowed: map[string]bool{"from_date": true, "to_date": true}},
	"/open/v1/orders":         {action: "bizorder.list", service: "trade", allowed: map[string]bool{"status": true, "from_date": true, "to_date": true, "limit": true, "before_created_at": true, "before_no": true}},
	"/open/v1/payments":       {action: "payorder.list", service: "trade", allowed: map[string]bool{"status": true, "from_date": true, "to_date": true, "limit": true, "before_created_at": true, "before_no": true, "channel_id": true}},
	"/open/v1/refunds":        {action: "refund.list", service: "trade", allowed: map[string]bool{"status": true, "biz_no": true, "limit": true, "channel_id": true, "from_date": true, "to_date": true, "timezone": true, "time_basis": true, "status_group": true}},
	"/open/v1/notifications":  {action: "notify.list", service: "trade", allowed: map[string]bool{"state": true, "limit": true}},
	"/open/v1/balance":        {action: "ledger.balance", service: "ledger", allowed: map[string]bool{"currency": true}},
	"/open/v1/journals":       {action: "ledger.journal.list", service: "ledger", allowed: map[string]bool{"biz_no": true, "pay_no": true, "channel_id": true, "from_date": true, "to_date": true, "timezone": true, "event_type": true}},
	"/open/v1/payouts":        {action: "ledger.merchant-payout.list", service: "ledger", allowed: map[string]bool{}},
}

func parseMerchantReadArgs(raw string, route merchantReadRoute) (map[string]any, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	args := map[string]any{}
	for key, list := range values {
		if !route.allowed[key] || len(list) != 1 {
			return nil, errors.New("unsupported or repeated query parameter")
		}
		value := list[0]
		switch key {
		case "limit":
			n, e := strconv.Atoi(value)
			if e != nil || n < 1 || n > 500 {
				return nil, errors.New("invalid limit")
			}
			args[key] = n
		case "channel_id":
			n, e := strconv.ParseUint(value, 10, 64)
			if e != nil || n == 0 {
				return nil, errors.New("invalid channel_id")
			}
			args[key] = n
		default:
			args[key] = value
		}
	}
	return args, nil
}

func (g Gateway) merchantRead(w http.ResponseWriter, r *http.Request) {
	route, ok := merchantReadRoutes[r.URL.Path]
	if !ok || r.Method != "GET" || !openauth.ValidPath(r.URL.Path) || r.URL.EscapedPath() != r.URL.Path {
		write(w, 404, nil, "not found")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil || len(body) != 0 {
		write(w, 400, nil, "GET body must be empty")
		return
	}
	auth := openauth.Request{SourceIP: g.sourceIP(r), APIKey: header(r, "X-Api-Key"), Timestamp: header(r, "X-Timestamp"), Nonce: header(r, "X-Nonce"), Signature: header(r, "X-Signature"), Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body}
	if err = auth.Validate(time.Now()); err != nil {
		write(w, 401, nil, "invalid API authentication")
		return
	}
	args, err := parseMerchantReadArgs(r.URL.RawQuery, route)
	if err != nil {
		write(w, 400, nil, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var identity struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if err = g.Merchant.Call(ctx, "open.authenticate", auth, &identity); err != nil {
		fail(w, err)
		return
	}
	if identity.MerchantID == 0 {
		write(w, 401, nil, "invalid API authentication")
		return
	}
	if route.service == "dashboard" {
		raw, _ := json.Marshal(args)
		var q dashboard.Query
		_ = json.Unmarshal(raw, &q)
		result, e := dashboard.Load(ctx, q, dashboard.Access{MerchantID: identity.MerchantID, Orders: true, Refunds: true, Notifications: true, Funds: true}, dashboard.Clients{Trade: g.Trade, Ledger: g.Ledger, Channel: g.Channel, Merchant: g.Merchant})
		if e != nil {
			fail(w, e)
			return
		}
		write(w, 200, result, "success")
		return
	}
	args["merchant_id"] = identity.MerchantID
	var out any
	var raw json.RawMessage
	if route.service == "ledger" {
		if g.Ledger.Conn == nil {
			write(w, 503, nil, "ledger service unavailable")
			return
		}
		if err = g.Ledger.Call(ctx, route.action, args, &raw); err != nil {
			fail(w, err)
			return
		}
	} else {
		if err = g.Trade.Call(ctx, route.action, args, &raw); err != nil {
			fail(w, err)
			return
		}
	}
	out = presentation.MerchantNames(ctx, presentation.ChannelNames(ctx, raw, g.Channel), g.Merchant)
	write(w, 200, out, "success")
}
