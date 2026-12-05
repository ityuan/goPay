package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/presentation"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/storageconfig"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Route struct {
	Service, Permission string
	Root                bool
}

var routes = map[string]Route{
	"health.overview":              {"system", "system:health:read", false},
	"config.list":                  {"system", "system:config:read", false},
	"config.storage.get":           {"system", "system:config:storage:read", false},
	"config.storage.save":          {"system", "system:config:storage:write", false},
	"config.storage.test":          {"system", "system:config:storage:test", false},
	"config.storage.status":        {"system", "system:config:storage:read", false},
	"channel.connection-test":      {"channel", "channel:write", false},
	"channel.connection-preflight": {"channel", "channel:write", false},
	"file.list":                    {"system", "system:file:read", false},
	"file.upload":                  {"system", "system:file:write", false},
	"file.download":                {"system", "system:file:read", false},
	"config.update":                {"system", "system:config:write", false},
	"config.update-batch":          {"system", "system:config:write", false},
	"role.list":                    {"system", "system:role:read", false},
	// Root only: delegated administrators cannot grant themselves permissions.
	"role.save":                              {"system", "system:role:write", true},
	"admin.list":                             {"system", "system:admin:read", false},
	"admin.save":                             {"system", "system:admin:write", true},
	"merchant.list":                          {"merchant", "merchant:read", false},
	"merchant.get":                           {"merchant", "merchant:read", false},
	"portal.admin.users":                     {"merchant", "merchant:read", true},
	"portal.admin.owner.save":                {"merchant", "merchant:write", true},
	"merchant.profile.get":                   {"merchant", "merchant:read", false},
	"merchant.profile.save":                  {"merchant", "merchant:write", false},
	"merchant.settlement-policy.get":         {"merchant", "ledger:account:read", false},
	"merchant.settlement-policy.save":        {"merchant", "ledger:payout:prepare", true},
	"merchant.create":                        {"merchant", "merchant:write", false},
	"merchant.save":                          {"merchant", "merchant:write", false},
	"credential.list":                        {"merchant", "merchant:credential:write", false},
	"credential.create":                      {"merchant", "merchant:credential:write", false},
	"credential.revoke":                      {"merchant", "merchant:credential:write", false},
	"plugin.list":                            {"channel", "channel:read", false},
	"method.list":                            {"channel", "channel:read", false},
	"method.save":                            {"channel", "channel:write", false},
	"channel.get":                            {"channel", "channel:read", false},
	"channel.list":                           {"channel", "channel:read", false},
	"channel.stats":                          {"channel", "channel:read", false},
	"channel.save":                           {"channel", "channel:write", false},
	"group.list":                             {"channel", "channel:read", false},
	"route.preview":                          {"channel", "channel:read", false},
	"group.save":                             {"channel", "channel:write", false},
	"authorization.list":                     {"channel", "channel:read", false},
	"authorization.allocate":                 {"channel", "channel:write", false},
	"authorization.save":                     {"channel", "channel:write", false},
	"paymentconfig.list":                     {"channel", "channel:read", false},
	"paymentconfig.save":                     {"channel", "channel:write", false},
	"quota.get":                              {"channel", "channel:read", false},
	"providerkey.list":                       {"channel", "channel:read", false},
	"providerkey.save":                       {"channel", "channel:write", false},
	"payment-order.list":                     {"trade", "trade:read", false},
	"payment-order.get":                      {"trade", "trade:read", false},
	"bizorder.list":                          {"trade", "trade:read", false},
	"payorder.list":                          {"trade", "trade:read", false},
	"dashboard.overview":                     {"trade", "trade:read", false},
	"trade.stats.overview":                   {"trade", "trade:read", false},
	"bizorder.get":                           {"trade", "trade:read", false},
	"payorder.get":                           {"trade", "trade:read", false},
	"payorder.events":                        {"trade", "trade:read", false},
	"payorder.query-audit":                   {"trade", "trade:read", false},
	"payorder.query-upstream":                {"trade", "trade:query", false},
	"callback.list":                          {"trade", "trade:read", false},
	"notify.attempts":                        {"trade", "trade:read", false},
	"exception.list":                         {"trade", "trade:read", false},
	"exception.get":                          {"trade", "trade:read", false},
	"exception.process":                      {"trade", "trade:exception:manage", false},
	"refund.create":                          {"trade", "trade:refund:create", true},
	"refund.list":                            {"trade", "trade:read", false},
	"transfer.list":                          {"trade", "trade:read", false},
	"transfer.get":                           {"trade", "trade:read", false},
	"transfer.process":                       {"trade", "trade:transfer:review", false},
	"refund.get":                             {"trade", "trade:read", false},
	"notify.list":                            {"trade", "trade:read", false},
	"notify.retry.history":                   {"trade", "trade:read", false},
	"notify.retry":                           {"trade", "trade:notify:retry", false},
	"ledger.reconcile.case.list":             {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.get":              {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.events":           {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.evidence":         {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.download":         {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.metrics":          {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.report":           {"ledger", "ledger:reconcile:read", false},
	"ledger.reconcile.case.create-from-item": {"ledger", "ledger:reconcile:create", false},
	"ledger.reconcile.case.assign":           {"ledger", "ledger:reconcile:manage", false},
	"ledger.reconcile.case.add-note":         {"ledger", "ledger:reconcile:manage", false},
	"ledger.reconcile.case.submit-approval":  {"ledger", "ledger:reconcile:manage", false},
	"ledger.reconcile.case.resolve":          {"ledger", "ledger:reconcile:manage", false},
	"ledger.reconcile.case.reopen":           {"ledger", "ledger:reconcile:manage", false},
	"ledger.reconcile.case.approve":          {"ledger", "ledger:reconcile:approve", false},
	"ledger.reconcile.case.reject":           {"ledger", "ledger:reconcile:approve", false},
	"ledger.reconcile.case.add-evidence":     {"ledger", "ledger:reconcile:evidence", false},
	"ledger.adjustment.list":                 {"ledger", "ledger:adjustment:read", false},
	"ledger.adjustment.report":               {"ledger", "ledger:adjustment:read", false},
	"ledger.adjustment.accounts":             {"ledger", "ledger:adjustment:read", false},
	"ledger.adjustment.get":                  {"ledger", "ledger:adjustment:read", false},
	"ledger.adjustment.create":               {"ledger", "ledger:adjustment:create", false},
	"ledger.adjustment.update":               {"ledger", "ledger:adjustment:create", false},
	"ledger.adjustment.submit":               {"ledger", "ledger:adjustment:create", false},
	"ledger.adjustment.cancel":               {"ledger", "ledger:adjustment:create", false},
	"ledger.adjustment.approve":              {"ledger", "ledger:adjustment:approve", false},
	"ledger.adjustment.reject":               {"ledger", "ledger:adjustment:approve", false},
	"ledger.adjustment.post":                 {"ledger", "ledger:adjustment:post", false},
	"ledger.accounting-period.create":        {"ledger", "ledger:accounting:period:create", false},
	"ledger.accounting-period.close":         {"ledger", "ledger:accounting:period:close", false},
	"ledger.accounting-period.reopen":        {"ledger", "ledger:accounting:period:reopen", false},
	"ledger.trial-balance.snapshot":          {"ledger", "ledger:trial-balance:snapshot", false},
	"ledger.trial-balance.report":            {"ledger", "ledger:trial-balance:read", false},
	"ledger.adjustment.audit-export":         {"ledger", "ledger:adjustment:audit-export", false},
	"ledger.balance":                         {"ledger", "ledger:account:read", false},
	"ledger.hold.list":                       {"ledger", "ledger:payout:read", false},
	"ledger.hold.get":                        {"ledger", "ledger:payout:read", false},
	"quota.reservations":                     {"channel", "channel:read", false},
	"ledger.funds.overview":                  {"ledger", "ledger:account:read", false},
	"ledger.journal.list":                    {"ledger", "ledger:journal:read", false},
	"ledger.journal.detail":                  {"ledger", "ledger:journal:read", false},
	"ledger.account.activity":                {"ledger", "ledger:account:read", false},
	"ledger.settlement.import":               {"ledger", "ledger:settlement:write", false},
	"ledger.settlement.import-csv":           {"ledger", "ledger:settlement:write", false},
	"ledger.settlement.post":                 {"ledger", "ledger:settlement:write", false},
	"ledger.settlement-task.create":          {"ledger", "ledger:settlement:write", false},
	"ledger.settlement-task.list":            {"ledger", "ledger:settlement:read", false},
	"ledger.settlement-plan.list":            {"ledger", "ledger:payout:read", false},
	"ledger.settlement-plan.review":          {"ledger", "ledger:payout:prepare", false},
	"ledger.settlement.list":                 {"ledger", "ledger:settlement:read", false},
	"ledger.settlement.get":                  {"ledger", "ledger:settlement:read", false},
	"ledger.settlement.lines":                {"ledger", "ledger:settlement:read", false},
	"ledger.reconcile.run":                   {"ledger", "ledger:reconcile:run", false},
	"ledger.reconcile.list":                  {"ledger", "ledger:settlement:read", false},
	"ledger.reconcile.items":                 {"ledger", "ledger:settlement:read", false},
	"ledger.merchant-payout.list":            {"ledger", "ledger:payout:read", false},
	"ledger.merchant-payout.prepare":         {"ledger", "ledger:payout:prepare", false},
	"ledger.merchant-payout.confirm":         {"ledger", "ledger:payout:confirm", false},
	"ledger.merchant-payout.fail":            {"ledger", "ledger:payout:fail", false},
}

// Only workflow commands accept the trusted operator envelope. Ordinary
// ledger queries and statement commands have strict, separate request types.
func ledgerOperatorAction(action string) bool {
	return strings.HasPrefix(action, "ledger.reconcile.case.") ||
		strings.HasPrefix(action, "ledger.adjustment.") ||
		strings.HasPrefix(action, "ledger.accounting-period.") ||
		strings.HasPrefix(action, "ledger.trial-balance.")
}

type Gateway struct {
	Clients       map[string]rpcwire.Client
	EvidenceStore EvidenceObjectStore
	Storage       *StorageManager
	mu            sync.Mutex
	loginWindow   time.Time
	loginCount    int
}

func (g *Gateway) allowLogin() bool {
	// Conservative gateway-wide development guard. Account lockouts live in
	// MySQL; distributed IP/device throttling is required before public access.
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if now.Sub(g.loginWindow) >= time.Minute {
		g.loginWindow = now
		g.loginCount = 0
	}
	if g.loginCount >= 30 {
		return false
	}
	g.loginCount++
	return true
}

func permitted(i system.Identity, r Route) bool {
	if i.Root {
		return true
	}
	if r.Root {
		return false
	}
	for _, p := range i.Permissions {
		if p == r.Permission {
			return true
		}
	}
	return false
}

func respond(w http.ResponseWriter, code int, data any, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
}

func fail(w http.ResponseWriter, e error) {
	st := status.Convert(e)
	n := 500
	msg := "operation failed"
	switch st.Code() {
	case codes.InvalidArgument:
		n = 400
		msg = st.Message()
	case codes.Unauthenticated:
		n = 401
		msg = "authentication required or invalid credentials"
	case codes.PermissionDenied:
		n = 403
		msg = "permission denied"
	case codes.NotFound:
		n = 404
		msg = st.Message()
	case codes.AlreadyExists, codes.Aborted, codes.FailedPrecondition:
		n = 409
		msg = st.Message()
	case codes.ResourceExhausted:
		n = 429
		msg = "too many requests"
	case codes.Unavailable, codes.DeadlineExceeded:
		n = 503
		msg = "service unavailable"
	}
	respond(w, n, nil, msg)
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/admin/v1/file.upload" {
		g.uploadFile(w, r)
		return
	}
	if r.URL.Path == "/admin/v1/file.download" {
		g.downloadFile(w, r)
		return
	}
	if r.URL.Path == "/admin/v1/ledger.reconcile.case.upload" {
		g.uploadEvidence(w, r)
		return
	}
	if r.URL.Path == "/admin/v1/ledger.reconcile.case.download" {
		g.downloadEvidence(w, r)
		return
	}
	if r.URL.Path == "/health/live" && r.Method == http.MethodGet {
		respond(w, 200, map[string]string{"service": "admin-api", "status": "alive"}, "ok")
		return
	}
	if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/admin/v1/") {
		respond(w, 404, nil, "not found")
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/admin/v1/")
	ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || ct != "application/json" {
		respond(w, 415, nil, "JSON required")
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 256*1024))
	if e != nil {
		respond(w, 400, nil, "invalid or oversized body")
		return
	}
	var body json.RawMessage
	if e = json.Unmarshal(b, &body); e != nil || len(body) == 0 || body[0] != '{' {
		respond(w, 400, nil, "JSON object required")
		return
	}
	timeout := 12 * time.Second
	if action == "config.storage.test" {
		timeout = 65 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	sys := g.Clients["system"]
	var out json.RawMessage
	if action == "login" {
		if !g.allowLogin() {
			respond(w, 429, nil, "too many login attempts")
			return
		}
		if e = sys.Call(ctx, "login", body, &out); e != nil {
			fail(w, e)
			return
		}
		respond(w, 200, out, "ok")
		return
	}
	route, known := routes[action]
	ownMFA := action == "mfa.status" || action == "mfa.begin" || action == "mfa.confirm" || action == "mfa.disable"
	if !known && !ownMFA && action != "me" && action != "logout" {
		respond(w, 404, nil, "not found")
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" || len(token) > 4096 {
		respond(w, 401, nil, "authentication required")
		return
	}
	authBody := map[string]string{"token": token}
	var identity system.Identity
	if e = sys.Call(ctx, "authorize", authBody, &identity); e != nil {
		fail(w, e)
		return
	}
	if action == "me" {
		respond(w, 200, identity, "ok")
		return
	}
	if action == "logout" {
		if e = sys.Call(ctx, "logout", authBody, &out); e != nil {
			fail(w, e)
			return
		}
		respond(w, 200, out, "ok")
		return
	}
	if ownMFA {
		var q struct {
			Password string `json:"password"`
			Factor   string `json:"factor"`
		}
		if e = rpcwire.Decode(body, &q); e != nil {
			fail(w, e)
			return
		}
		if e = sys.Call(ctx, action, map[string]string{"token": token, "password": q.Password, "factor": q.Factor}, &out); e != nil {
			fail(w, e)
			return
		}
		respond(w, 200, out, "ok")
		return
	}
	if !permitted(identity, route) {
		respond(w, 403, nil, "permission denied")
		return
	}
	// Creating a merchant must not bypass the root-only settlement-policy editor.
	if action == "merchant.create" && !identity.Root {
		var q struct {
			Cycle int `json:"settlement_cycle_days"`
		}
		if e = json.Unmarshal(body, &q); e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
		if q.Cycle != 0 {
			respond(w, 403, nil, "settlement policy requires root administrator")
			return
		}
	}
	if action == "dashboard.overview" {
		var q dashboard.Query
		if e = rpcwire.Decode(body, &q); e != nil {
			fail(w, e)
			return
		}
		allowed := func(permission string) bool { return permitted(identity, Route{Permission: permission}) }
		access := dashboard.Access{Admin: true, Orders: true, Refunds: true, Notifications: true, Transfers: allowed("trade:transfer:review"), Channels: allowed("channel:read"), Merchants: allowed("merchant:read"), Reconciliation: allowed("ledger:reconcile:read"), Health: allowed("system:health:read")}
		result, e := dashboard.Load(ctx, q, access, dashboard.Clients{Trade: g.Clients["trade"], Ledger: g.Clients["ledger"], Channel: g.Clients["channel"], Merchant: g.Clients["merchant"], Health: g.healthOverview})
		if e != nil {
			fail(w, e)
			return
		}
		respond(w, 200, result, "ok")
		return
	}
	if action == "health.overview" {
		respond(w, 200, g.healthOverview(ctx), "ok")
		return
	}
	if action == "config.storage.status" {
		respond(w, 200, g.storageStatus(ctx), "ok")
		return
	}
	if action == "config.storage.test" {
		var q storageconfig.SaveRequest
		if e = rpcwire.Decode(body, &q); e != nil {
			fail(w, e)
			return
		}
		if e = g.Storage.Test(ctx, q); e != nil {
			respond(w, 503, nil, "storage test failed; verify endpoint, existing buckets, permissions, credentials and encryption")
			return
		}
		respond(w, 200, map[string]string{"status": "READY"}, "storage connection verified; settings not saved")
		return
	}
	if action == "ledger.settlement-task.create" || action == "ledger.settlement-plan.review" {
		var payload map[string]json.RawMessage
		if e = json.Unmarshal(body, &payload); e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
		actor, _ := json.Marshal(fmt.Sprintf("admin_%d", identity.ID))
		payload["actor_id"] = actor
		body, e = json.Marshal(payload)
		if e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
	}
	if route.Service == "trade" && (action == "notify.retry" || action == "payorder.query-upstream" || action == "exception.process" || action == "transfer.process") {
		var payload map[string]json.RawMessage
		if e = json.Unmarshal(body, &payload); e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
		actor, _ := json.Marshal(fmt.Sprintf("admin_%d", identity.ID))
		payload["actor_id"] = actor
		body, e = json.Marshal(payload)
		if e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
	}
	if route.Service == "ledger" && ledgerOperatorAction(action) {
		var payload map[string]json.RawMessage
		if e = json.Unmarshal(body, &payload); e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
		// Never trust operator identity or permission claims supplied by the browser.
		actor, _ := json.Marshal(fmt.Sprintf("admin_%d", identity.ID))
		perms := []string{"ledger.reconcile.case.read"}
		if identity.Root {
			perms = append(perms, "ledger.reconcile.case.admin", "ledger.adjustment.admin", "ledger.adjustment.approve.high_value", "ledger.adjustment.account.equity", "ledger.adjustment.account.revenue", "ledger.adjustment.account.expense", "ledger.accounting.period.create", "ledger.accounting.period.close", "ledger.accounting.period.reopen", "ledger.trial_balance.snapshot", "ledger.trial_balance.read", "ledger.adjustment.audit_export")
		} else {
			for _, p := range identity.Permissions {
				switch p {
				case "ledger:reconcile:create":
					perms = append(perms, "ledger.reconcile.case.create")
				case "ledger:reconcile:manage":
					perms = append(perms, "ledger.reconcile.case.manage")
				case "ledger:reconcile:approve":
					perms = append(perms, "ledger.reconcile.case.approve")
				case "ledger:reconcile:evidence":
					perms = append(perms, "ledger.reconcile.case.evidence")
				case "ledger:adjustment:read":
					perms = append(perms, "ledger.adjustment.read")
				case "ledger:adjustment:create":
					perms = append(perms, "ledger.adjustment.create")
				case "ledger:adjustment:approve":
					perms = append(perms, "ledger.adjustment.approve")
				case "ledger:adjustment:post":
					perms = append(perms, "ledger.adjustment.post")
				case "ledger:adjustment:approve:high-value":
					perms = append(perms, "ledger.adjustment.approve.high_value")
				case "ledger:adjustment:account:equity":
					perms = append(perms, "ledger.adjustment.account.equity")
				case "ledger:adjustment:account:revenue":
					perms = append(perms, "ledger.adjustment.account.revenue")
				case "ledger:adjustment:account:expense":
					perms = append(perms, "ledger.adjustment.account.expense")
				case "ledger:accounting:period:create":
					perms = append(perms, "ledger.accounting.period.create")
				case "ledger:accounting:period:close":
					perms = append(perms, "ledger.accounting.period.close")
				case "ledger:accounting:period:reopen":
					perms = append(perms, "ledger.accounting.period.reopen")
				case "ledger:trial-balance:snapshot":
					perms = append(perms, "ledger.trial_balance.snapshot")
				case "ledger:trial-balance:read":
					perms = append(perms, "ledger.trial_balance.read")
				case "ledger:adjustment:audit-export":
					perms = append(perms, "ledger.adjustment.audit_export")
				}
			}
		}
		permissionBytes, _ := json.Marshal(perms)
		payload["actor_id"] = actor
		payload["permissions"] = permissionBytes
		if action == "ledger.reconcile.case.assign" {
			payload["assignee_id"] = actor
		}
		body, e = json.Marshal(payload)
		if e != nil {
			respond(w, 400, nil, "invalid request")
			return
		}
	}
	if e = g.Clients[route.Service].Call(ctx, action, body, &out); e != nil {
		fail(w, e)
		return
	}
	if action == "config.storage.save" {
		log.Printf("storage configuration saved actor_id=%d", identity.ID)
	}
	switch action {
	case "channel.get", "channel.list", "group.list", "authorization.list", "channel.stats", "quota.get", "quota.reservations", "route.preview", "channel.connection-test", "channel.connection-preflight",
		"payorder.list", "payorder.get", "payment-order.list", "payment-order.get", "refund.list", "refund.get", "exception.list", "exception.get", "transfer.list", "transfer.get",
		"ledger.balance", "ledger.account.activity", "ledger.journal.list", "ledger.journal.detail", "ledger.settlement.list", "ledger.settlement.get", "ledger.reconcile.list", "ledger.reconcile.items", "ledger.reconcile.case.list":
		out = presentation.ChannelNames(ctx, out, g.Clients["channel"])
	}
	if action == "channel.stats" {
		var query struct {
			MerchantID uint64 `json:"merchant_id"`
		}
		_ = json.Unmarshal(body, &query)
		out = presentation.ChannelStatsNames(ctx, out, query.MerchantID, g.Clients["merchant"])
	}
	out = presentation.MerchantNames(ctx, out, g.Clients["merchant"])
	respond(w, 200, out, "ok")
}
