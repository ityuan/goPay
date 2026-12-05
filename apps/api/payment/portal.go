package payment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/merchant"
	"github.com/ityuan/goPay/apps/rpc/trade"
	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/presentation"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (g Gateway) portal(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path {
		write(w, 404, nil, "not found")
		return
	}
	ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || ct != "application/json" {
		write(w, 415, nil, "JSON required")
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if e != nil {
		write(w, 400, nil, "invalid body")
		return
	}
	var args map[string]json.RawMessage
	if e = json.Unmarshal(b, &args); e != nil || args == nil {
		write(w, 400, nil, "JSON object required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	action := strings.TrimPrefix(r.URL.Path, "/portal/v1/")
	var out json.RawMessage
	if action == "login" {
		if e = g.Merchant.Call(ctx, "portal.login", args, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	token, ok := strings.CutPrefix(header(r, "Authorization"), "Bearer ")
	if !ok || len(token) != 43 {
		write(w, 401, nil, "merchant session required")
		return
	}
	tokenRaw, _ := json.Marshal(token)
	switch action {
	case "mfa.status", "mfa.begin", "mfa.confirm", "mfa.disable", "authorize", "logout", "password", "users", "user.save", "credentials", "credential.create", "credential.revoke":
		args["token"] = tokenRaw
		if e = g.Merchant.Call(ctx, "portal."+action, args, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	var who merchant.PortalIdentity
	if e = g.Merchant.Call(ctx, "portal.authorize", map[string]string{"token": token}, &who); e != nil {
		fail(w, e)
		return
	}
	if who.MerchantID == 0 {
		write(w, 401, nil, "merchant session required")
		return
	}
	if action == "beneficiaries" {
		if !who.Allows("transfers:read") {
			write(w, 403, nil, "transfer read scope denied")
			return
		}
		if len(args) != 0 {
			write(w, 400, nil, "invalid query")
			return
		}
		if e = g.Trade.Call(ctx, "transfer.beneficiary.list", map[string]any{"merchant_id": who.MerchantID}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	if action == "beneficiary.create" {
		var q struct {
			BeneficiaryRef string `json:"beneficiary_ref"`
			ChannelID      uint64 `json:"channel_id"`
			ProviderCode   string `json:"provider_code"`
			AccountType    string `json:"account_type"`
			Account        string `json:"account"`
			AccountName    string `json:"account_name"`
			Password       string `json:"password"`
			Factor         string `json:"factor"`
		}
		if e = rpcwire.Decode(b, &q); e != nil {
			fail(w, e)
			return
		}
		if !who.Allows("transfers:write") {
			write(w, 403, nil, "transfer write scope required")
			return
		}
		var confirmed merchant.PortalIdentity
		if e = g.Merchant.Call(ctx, "portal.reauthenticate", map[string]string{"token": token, "password": q.Password, "factor": q.Factor}, &confirmed); e != nil {
			fail(w, e)
			return
		}
		if confirmed.ID != who.ID || confirmed.MerchantID != who.MerchantID || !confirmed.Allows("transfers:write") {
			write(w, 403, nil, "transfer scope required")
			return
		}
		if g.Channel.Conn == nil {
			write(w, 503, nil, "channel service unavailable")
			return
		}
		var channels []struct {
			Method            string `json:"method"`
			PluginCode        string `json:"plugin_code"`
			ChannelID         uint64 `json:"channel_id"`
			ConfiguredEnabled bool   `json:"configured_enabled"`
		}
		if e = g.Channel.Call(ctx, "collection.list", map[string]uint64{"merchant_id": confirmed.MerchantID}, &channels); e != nil {
			fail(w, e)
			return
		}
		expected := "alipay_api"
		if q.ProviderCode == "wechat" {
			expected = "wechat_api"
		}
		allowed := false
		for _, channel := range channels {
			if channel.ChannelID == q.ChannelID && channel.Method == q.ProviderCode && channel.PluginCode == expected && channel.ConfiguredEnabled {
				allowed = true
				break
			}
		}
		if !allowed {
			write(w, 400, nil, "beneficiary channel is not an active authorized provider")
			return
		}
		if e = g.Trade.Call(ctx, "transfer.beneficiary.create", trade.BeneficiaryCreateRequest{MerchantID: confirmed.MerchantID, BeneficiaryRef: q.BeneficiaryRef, ChannelID: q.ChannelID, ProviderCode: q.ProviderCode, AccountType: q.AccountType, Account: q.Account, AccountName: q.AccountName}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, out, "beneficiary saved; provider verification occurs during transfer execution")
		return
	}
	if action == "beneficiary.revoke" {
		var q struct {
			BeneficiaryRef string `json:"beneficiary_ref"`
			Version        uint64 `json:"version"`
			Password       string `json:"password"`
			Factor         string `json:"factor"`
		}
		if e = rpcwire.Decode(b, &q); e != nil {
			fail(w, e)
			return
		}
		if !who.Allows("transfers:write") {
			write(w, 403, nil, "transfer write scope required")
			return
		}
		var confirmed merchant.PortalIdentity
		if e = g.Merchant.Call(ctx, "portal.reauthenticate", map[string]string{"token": token, "password": q.Password, "factor": q.Factor}, &confirmed); e != nil {
			fail(w, e)
			return
		}
		if confirmed.ID != who.ID || confirmed.MerchantID != who.MerchantID || !confirmed.Allows("transfers:write") {
			write(w, 403, nil, "transfer scope required")
			return
		}
		if e = g.Trade.Call(ctx, "transfer.beneficiary.revoke", map[string]any{"merchant_id": confirmed.MerchantID, "beneficiary_ref": q.BeneficiaryRef, "version": q.Version}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	if action == "transfer.create" {
		var q struct {
			MerchantTransferNo string `json:"merchant_transfer_no"`
			BeneficiaryRef     string `json:"beneficiary_ref"`
			Amount             int64  `json:"amount"`
			Currency           string `json:"currency"`
			Reason             string `json:"reason"`
			Password           string `json:"password"`
			Factor             string `json:"factor"`
		}
		if e = rpcwire.Decode(b, &q); e != nil {
			fail(w, e)
			return
		}
		if !who.Allows("transfers:write") {
			write(w, 403, nil, "transfer write scope required")
			return
		}
		var confirmed merchant.PortalIdentity
		if e = g.Merchant.Call(ctx, "portal.reauthenticate", map[string]string{"token": token, "password": q.Password, "factor": q.Factor}, &confirmed); e != nil {
			fail(w, e)
			return
		}
		if confirmed.ID != who.ID || confirmed.MerchantID != who.MerchantID || !confirmed.Allows("transfers:write") {
			write(w, 403, nil, "transfer scope required")
			return
		}
		if e = g.Trade.Call(ctx, "transfer.create", trade.TransferRequest{MerchantID: confirmed.MerchantID, MerchantTransferNo: q.MerchantTransferNo, BeneficiaryRef: q.BeneficiaryRef, Amount: q.Amount, Currency: q.Currency, Reason: q.Reason, ActorID: fmt.Sprintf("merchant_%d", confirmed.ID)}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, out, "request recorded; not executed")
		return
	}
	if action == "transfers" || action == "transfer-detail" {
		if !who.Allows("transfers:read") {
			write(w, 403, nil, "transfer scope denied")
			return
		}
		rpc := "transfer.list"
		if action == "transfer-detail" {
			rpc = "transfer.get"
			if len(args) != 1 || args["transfer_no"] == nil {
				write(w, 400, nil, "invalid detail")
				return
			}
		} else {
			for k := range args {
				if k != "state" {
					write(w, 400, nil, "unsupported filter")
					return
				}
			}
		}
		mid, _ := json.Marshal(who.MerchantID)
		args["merchant_id"] = mid
		if e = g.Trade.Call(ctx, rpc, args, &out); e != nil {
			fail(w, e)
			return
		}
		out = presentation.ChannelNames(ctx, out, g.Channel)
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	if action == "refund.create" {
		var q struct {
			MerchantOrderNo  string `json:"merchant_order_no"`
			MerchantRefundNo string `json:"merchant_refund_no"`
			Amount           int64  `json:"amount"`
			Reason           string `json:"reason"`
			Password         string `json:"password"`
			Factor           string `json:"factor"`
		}
		if e = rpcwire.Decode(b, &q); e != nil {
			fail(w, e)
			return
		}
		if !who.Allows("refunds:write") {
			write(w, 403, nil, "refund write scope required")
			return
		}
		var confirmed merchant.PortalIdentity
		if e = g.Merchant.Call(ctx, "portal.reauthenticate", map[string]string{"token": token, "password": q.Password, "factor": q.Factor}, &confirmed); e != nil {
			fail(w, e)
			return
		}
		if confirmed.MerchantID != who.MerchantID || confirmed.ID != who.ID || !confirmed.Allows("refunds:write") {
			write(w, 403, nil, "refund write scope required")
			return
		}
		// Same stable key as HMAC UI, preserving original refund-number idempotency.
		hash := sha256.Sum256([]byte(strings.ToLower(q.MerchantRefundNo)))
		idem := "rf_" + hex.EncodeToString(hash[:])
		if e = g.Trade.Call(ctx, "refund.create", trade.CreateRefundRequest{MerchantID: confirmed.MerchantID, IdempotencyKey: idem, MerchantOrderNo: q.MerchantOrderNo, MerchantRefundNo: q.MerchantRefundNo, Amount: q.Amount, Reason: q.Reason}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	if !who.Allows(portalScope(action)) {
		write(w, 403, nil, "merchant scope denied")
		return
	}
	if action == "payment-detail" || action == "refund-detail" {
		var field, rpc string
		if action == "payment-detail" {
			field = "order_no"
			rpc = "open.query"
		} else {
			field = "merchant_refund_no"
			rpc = "refund.query"
		}
		if len(args) != 1 || args[field] == nil {
			write(w, 400, nil, "invalid query")
			return
		}
		mid, _ := json.Marshal(who.MerchantID)
		args["merchant_id"] = mid
		if e = g.Trade.Call(ctx, rpc, args, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	if action == "collection-channels" {
		if !who.Allows("transfers:read") && !who.Allows("channels:read") {
			write(w, 403, nil, "channel or transfer read scope required")
			return
		}
		if len(args) != 0 {
			write(w, 400, nil, "invalid query")
			return
		}
		if g.Channel.Conn == nil {
			write(w, 503, nil, "channel service unavailable")
			return
		}
		if e = g.Channel.Call(ctx, "collection.list", map[string]uint64{"merchant_id": who.MerchantID}, &out); e != nil {
			fail(w, e)
			return
		}
		write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
		return
	}
	// Only the fixed read-only allowlist can reach trade and ledger services.
	// No arbitrary RPC action, merchant_id, actor or permission is forwarded.
	route, ok := merchantReadRoutes["/open/v1/"+action]
	if !ok {
		write(w, 404, nil, "not found")
		return
	}
	for k := range args {
		if !route.allowed[k] {
			write(w, 400, nil, "unsupported query field")
			return
		}
	}
	if route.service == "dashboard" {
		raw, _ := json.Marshal(args)
		var q dashboard.Query
		_ = json.Unmarshal(raw, &q)
		a := dashboard.Access{MerchantID: who.MerchantID, Orders: who.Allows("orders:read"), Refunds: who.Allows("refunds:read"), Notifications: who.Allows("notifications:read"), Transfers: who.Allows("transfers:read"), Funds: who.Allows("funds:read")}
		result, e := dashboard.Load(ctx, q, a, dashboard.Clients{Trade: g.Trade, Ledger: g.Ledger, Channel: g.Channel, Merchant: g.Merchant})
		if e != nil {
			fail(w, e)
			return
		}
		write(w, 200, result, "success")
		return
	}
	mid, _ := json.Marshal(who.MerchantID)
	args["merchant_id"] = mid
	client := g.Trade
	if route.service == "ledger" {
		client = g.Ledger
	}
	if client.Conn == nil {
		write(w, 503, nil, "service unavailable")
		return
	}
	if e = client.Call(ctx, route.action, args, &out); e != nil {
		fail(w, e)
		return
	}
	out = presentation.ChannelNames(ctx, out, g.Channel)
	write(w, 200, presentation.MerchantNames(ctx, out, g.Merchant), "success")
}
