package admin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/rpc/channel"
	"github.com/ityuan/goPay/apps/rpc/ledger"
	"github.com/ityuan/goPay/apps/rpc/merchant"
	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/apps/rpc/trade"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

// Run only on the disposable, newly initialized database used by CI.
func TestAdminRPCMySQL(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable admin test database not configured")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	open := func(schema string) *sql.DB {
		c := cfg.Clone()
		c.DBName = schema
		c.ParseTime = true
		c.Loc = time.UTC
		db, e := sql.Open("mysql", c.FormatDSN())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { db.Close() })
		if e = db.Ping(); e != nil {
			t.Fatal(e)
		}
		return db
	}
	sysDB, merDB, chDB, trDB, ledgerDB := open("mpay_system"), open("mpay_merchant"), open("mpay_channel"), open("mpay_trade"), open("mpay_ledger")
	key := []byte("0123456789abcdef0123456789abcdef")
	sys := system.Service{DB: sysDB, JWTKey: key, ConfigKey: bytes.Repeat([]byte{7}, 32)}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if e = sys.Install(ctx, "ci_root", "ci-only-password-123"); e != nil {
		t.Fatal(e)
	}
	if e = sys.Install(ctx, "another_root", "ci-only-password-123"); e == nil {
		t.Fatal("second installation accepted")
	}
	start := func(h rpcwire.Handler) rpcwire.Client {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		server := rpcwire.NewServer(key, h)
		go server.Serve(l)
		t.Cleanup(func() { server.Stop(); l.Close() })
		c, e := rpcwire.Dial(l.Addr().String(), key)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Conn.Close() })
		return c
	}
	sc := start(sys.Handle)
	mc := start((merchant.Service{DB: merDB, Key: key}).Handle)
	ch := channel.Service{DB: chDB, Key: key, Merchant: mc, System: sc}
	if e = ch.SyncPlugins(); e != nil {
		t.Fatal(e)
	}
	cc := start(ch.Handle)
	tc := start((trade.Service{DB: trDB}).Handle)
	lc := start((ledger.Service{DB: ledgerDB}).Handle)
	srv := httptest.NewServer(&Gateway{Clients: map[string]rpcwire.Client{"system": sc, "merchant": mc, "channel": cc, "trade": tc, "ledger": lc}})
	defer srv.Close()
	hc := srv.Client()
	hc.Timeout = 15 * time.Second
	call := func(token, action string, body any, want int) json.RawMessage {
		t.Helper()
		b, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req, e := http.NewRequest(http.MethodPost, srv.URL+"/admin/v1/"+action, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, e := hc.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s: HTTP %d, want %d", action, resp.StatusCode, want)
		}
		var r struct {
			Data json.RawMessage `json:"data"`
		}
		if e = json.Unmarshal(raw, &r); e != nil {
			t.Fatal(e)
		}
		return r.Data
	}
	login := func(username, password string) string {
		var out struct {
			Token string `json:"token"`
		}
		if e := json.Unmarshal(call("", "login", map[string]string{"username": username, "password": password}, 200), &out); e != nil || out.Token == "" {
			t.Fatal("login failed", e)
		}
		return out.Token
	}
	getID := func(raw json.RawMessage) uint64 {
		var out struct {
			ID uint64 `json:"id"`
		}
		if e := json.Unmarshal(raw, &out); e != nil || out.ID == 0 {
			t.Fatal("missing id", e)
		}
		return out.ID
	}
	call("", "merchant.list", struct{}{}, 401)
	token := login("ci_root", "ci-only-password-123")
	roleID := getID(call(token, "role.save", map[string]any{"name": "CI read-only", "description": "Operational read-only role", "permissions": []string{"merchant:read"}}, 200))
	call(token, "admin.save", map[string]any{"id": 0, "username": "ci_reader", "password": "reader-test-password", "role_id": roleID, "status": 1, "display_name": "CI operator", "phone": "+86 13800000000", "email": "reader@example.com"}, 200)
	var displayName, adminEmail, roleDescription string
	if e = sysDB.QueryRow("SELECT display_name,email FROM sys_admin WHERE username='ci_reader'").Scan(&displayName, &adminEmail); e != nil || displayName != "CI operator" || adminEmail != "reader@example.com" {
		t.Fatal("admin metadata not persisted", e)
	}
	if e = sysDB.QueryRow("SELECT description FROM sys_role WHERE id=?", roleID).Scan(&roleDescription); e != nil || roleDescription != "Operational read-only role" {
		t.Fatal("role description not persisted", e)
	}
	call(token, "admin.save", map[string]any{"username": "ci_invalid_email", "password": "reader-test-password", "role_id": roleID, "status": 1, "email": "invalid"}, 400)
	reader := login("ci_reader", "reader-test-password")
	call(reader, "merchant.list", struct{}{}, 200)
	call(token, "channel.names", map[string]any{"ids": []uint64{1}}, 404)
	call(reader, "merchant.save", map[string]any{}, 403)
	call(reader, "role.save", map[string]any{}, 403)
	mid := getID(call(token, "merchant.save", map[string]any{"id": 0, "code": "CI_MERCHANT", "name": "CI merchant", "status": 1}, 200))
	call(token, "merchant.save", map[string]any{"id": mid, "code": "CI_MERCHANT", "name": "CI updated", "status": 1}, 200)
	call(reader, "merchant.profile.get", map[string]any{"merchant_id": mid}, 200)
	call(reader, "merchant.profile.save", map[string]any{"merchant_id": mid, "legal_name": "CI"}, 403)
	call(token, "merchant.profile.save", map[string]any{"merchant_id": mid, "legal_name": "CI", "contact_email": "contact@example.com", "version": 0}, 200)
	call(token, "merchant.profile.save", map[string]any{"merchant_id": mid, "legal_name": "stale", "version": 0}, 409)
	call(token, "merchant.settlement-policy.save", map[string]any{"merchant_id": mid, "settlement_cycle_days": 7, "minimum_payout_minor": 100, "version": 0}, 200)
	call(token, "merchant.settlement-policy.save", map[string]any{"merchant_id": mid, "settlement_cycle_days": 7, "minimum_payout_minor": 100, "version": 0}, 409)
	call(reader, "merchant.settlement-policy.get", map[string]any{"merchant_id": mid}, 403)
	// New secondary editors must persist metadata and keep atomic creation / permission checks.
	newMerchant := map[string]any{"code": "CI_SECONDARY", "name": "Secondary merchant", "contact_name": "Operations", "contact_phone": "+86 13800000000", "contact_email": "ops@example.com", "settlement_cycle_days": 3, "default_fee_bp": 75, "status": 0}
	call(reader, "merchant.create", newMerchant, 403)
	writerRole := getID(call(token, "role.save", map[string]any{"name": "CI merchant writer", "permissions": []string{"merchant:write"}}, 200))
	call(token, "admin.save", map[string]any{"username": "ci_writer", "password": "writer-test-password", "role_id": writerRole, "status": 1}, 200)
	writer := login("ci_writer", "writer-test-password")
	call(writer, "merchant.create", newMerchant, 403)
	writerMerchant := map[string]any{"code": "CI_BASIC_WRITER", "name": "Basic merchant", "default_fee_bp": 60, "status": 0}
	writerMid := getID(call(writer, "merchant.create", writerMerchant, 200))
	var writerPolicyCount int
	if e = merDB.QueryRow("SELECT COUNT(*) FROM merchant_settlement_policy WHERE merchant_id=?", writerMid).Scan(&writerPolicyCount); e != nil || writerPolicyCount != 0 {
		t.Fatal("merchant writer created financial policy without root", e)
	}
	created := getID(call(token, "merchant.create", newMerchant, 200))
	call(token, "merchant.create", newMerchant, 409)
	var fee, cycle int
	if e = merDB.QueryRow("SELECT p.default_fee_bp,s.settlement_cycle_days FROM merchant_profile p JOIN merchant_settlement_policy s USING(merchant_id) WHERE p.merchant_id=?", created).Scan(&fee, &cycle); e != nil || fee != 75 || cycle != 3 {
		t.Fatal("merchant metadata / policy not created atomically", e)
	}
	newMerchant["code"] = "CI_INVALID_SECONDARY"
	newMerchant["contact_email"] = "invalid"
	call(token, "merchant.create", newMerchant, 400)
	var invalidCount int
	if e = merDB.QueryRow("SELECT COUNT(*) FROM merchant WHERE merchant_code='CI_INVALID_SECONDARY'").Scan(&invalidCount); e != nil || invalidCount != 0 {
		t.Fatal("invalid create left merchant behind", e)
	}
	call(token, "merchant.profile.save", map[string]any{"merchant_id": created, "version": 1, "industry": "Software", "merchant_type": "Platform", "default_fee_bp": 80}, 200)
	var industry string
	if e = merDB.QueryRow("SELECT industry,default_fee_bp FROM merchant_profile WHERE merchant_id=?", created).Scan(&industry, &fee); e != nil || industry != "Software" || fee != 80 {
		t.Fatal("profile metadata not persisted", e)
	}
	call(token, "merchant.profile.save", map[string]any{"merchant_id": created, "version": 1, "default_fee_bp": 80}, 409)
	raw := call(token, "credential.create", map[string]any{"merchant_id": mid}, 200)
	var credential struct {
		ID     uint64 `json:"id"`
		APIKey string `json:"api_key"`
		Secret string `json:"api_secret"`
	}
	if e = json.Unmarshal(raw, &credential); e != nil || credential.Secret == "" {
		t.Fatal("credential creation failed", e)
	}
	var cipher string
	if e = merDB.QueryRow("SELECT secret_cipher FROM merchant_api_credential WHERE id=?", credential.ID).Scan(&cipher); e != nil || cipher == credential.Secret {
		t.Fatal("credential must be encrypted", e)
	}
	raw = call(token, "credential.list", map[string]any{"merchant_id": mid}, 200)
	if bytes.Contains(raw, []byte(credential.Secret)) || bytes.Contains(raw, []byte("api_secret")) {
		t.Fatal("secret leaked on list")
	}
	call(token, "credential.revoke", map[string]any{"merchant_id": mid, "id": credential.ID}, 200)
	methodID := getID(call(token, "method.save", map[string]any{"id": 0, "code": "alipay", "name": "支付宝", "status": 1, "icon_code": "alipay", "sort_order": 10}, 200))
	call(token, "method.save", map[string]any{"code": "invalid_icon", "name": "Invalid", "status": 1, "icon_code": "<script>", "sort_order": 10}, 400)
	var icon string
	var order int
	if e = chDB.QueryRow("SELECT icon_code,sort_order FROM payment_method WHERE id=?", methodID).Scan(&icon, &order); e != nil || icon != "alipay" || order != 10 {
		t.Fatal("method metadata not saved", e)
	}
	limit := map[string]any{"daily_limit": map[string]any{"enabled": true, "max_amount": 10000}}
	chID := getID(call(token, "channel.save", map[string]any{"id": 0, "code": "CI_CH", "name": "CI channel", "method_id": methodID, "plugin_code": "alipay_api", "status": 0, "trade_limit": limit, "version": 0}, 200))
	call(token, "channel.save", map[string]any{"id": chID, "code": "CI_CH", "name": "CI channel", "method_id": methodID, "plugin_code": "alipay_api", "status": 1, "trade_limit": limit, "version": 999}, 409)
	call(token, "authorization.save", map[string]any{"merchant_id": mid, "channel_id": chID, "status": 1, "version": 0, "trade_limit": map[string]any{"daily_limit": map[string]any{"enabled": true, "max_amount": 3000}}}, 200)
	groupID := getID(call(token, "group.save", map[string]any{"id": 0, "name": "CI group", "remark": "Relative weight routing", "method_id": methodID, "strategy": "FIXED", "fixed_channel_id": chID, "status": 1, "members": []map[string]any{{"channel_id": chID, "weight": 1, "sort_order": 1}}}, 200))
	var groupRemark string
	if e = chDB.QueryRow("SELECT remark FROM channel_group WHERE id=?", groupID).Scan(&groupRemark); e != nil || groupRemark != "Relative weight routing" {
		t.Fatal("group remark not persisted", e)
	}
	// Allocation is all-or-nothing and never resets an existing grant's custom limits.
	allocationChannel := getID(call(token, "channel.save", map[string]any{"code": "CI_ALLOCATE", "name": "Allocation channel", "method_id": methodID, "plugin_code": "alipay_api", "status": 1, "trade_limit": map[string]any{}}, 200))
	allocation := map[string]any{"merchant_id": created, "channel_ids": []uint64{allocationChannel, chID}}
	call(reader, "authorization.allocate", allocation, 403)
	call(token, "authorization.allocate", allocation, 400) // chID is disabled.
	allocation["channel_ids"] = []uint64{allocationChannel, 999999999}
	call(token, "authorization.allocate", allocation, 404) // insertion before a later invalid channel must roll back.
	var grantCount int
	if e = chDB.QueryRow("SELECT COUNT(*) FROM merchant_payment_channel WHERE merchant_id=?", created).Scan(&grantCount); e != nil || grantCount != 0 {
		t.Fatalf("allocation partially committed: merchant=%d original=%d channel=%d count=%d error=%v", created, mid, allocationChannel, grantCount, e)
	}
	allocation["channel_ids"] = []uint64{allocationChannel}
	call(token, "authorization.allocate", allocation, 200)
	call(token, "authorization.save", map[string]any{"merchant_id": created, "channel_id": allocationChannel, "status": 0, "version": 1, "trade_limit": map[string]any{"daily_limit": map[string]any{"enabled": true, "max_amount": 1234}}}, 200)
	call(token, "authorization.allocate", allocation, 200) // retries don't re-enable or replace existing grants.
	var grantStatus, grantVersion, grantLimit int
	if e = chDB.QueryRow("SELECT status,config_version,JSON_EXTRACT(trade_limit,'$.daily_limit.max_amount') FROM merchant_payment_channel WHERE merchant_id=? AND channel_id=?", created, allocationChannel).Scan(&grantStatus, &grantVersion, &grantLimit); e != nil || grantStatus != 0 || grantVersion != 2 || grantLimit != 1234 {
		t.Fatal("allocation overwrote existing grant", e)
	}
	call(token, "paymentconfig.save", map[string]any{"merchant_id": mid, "method_id": methodID, "group_id": groupID, "fee_bp": 60, "status": 1}, 200)
	for _, check := range []struct {
		action    string
		id        uint64
		groupName string
	}{
		{"channel.list", chID, ""}, {"group.list", groupID, ""}, {"paymentconfig.list", methodID, "CI group"},
	} {
		var records []struct {
			ID         uint64 `json:"id"`
			MethodID   uint64 `json:"method_id"`
			MethodName string `json:"method_name"`
			GroupName  string `json:"group_name"`
		}
		if e = json.Unmarshal(call(token, check.action, map[string]any{"merchant_id": mid}, 200), &records); e != nil {
			t.Fatal(e)
		}
		found := false
		for _, record := range records {
			id := record.ID
			if check.action == "paymentconfig.list" {
				id = record.MethodID
			}
			if id != check.id {
				continue
			}
			found = true
			if record.MethodName != "支付宝" || record.GroupName != check.groupName {
				t.Fatalf("%s: association names missing or incorrect: %+v", check.action, record)
			}
		}
		if !found {
			t.Fatalf("%s: expected record not found", check.action)
		}
	}

	var channelGrants []struct {
		ChannelName string `json:"channel_name"`
	}
	if e = json.Unmarshal(call(token, "authorization.list", map[string]any{"merchant_id": mid}, 200), &channelGrants); e != nil || len(channelGrants) != 1 || channelGrants[0].ChannelName != "CI channel" {
		t.Fatalf("authorized channel names unavailable: %+v, %v", channelGrants, e)
	}
	var namedGroups []struct {
		ID      uint64 `json:"id"`
		Members []struct {
			ChannelName string `json:"channel_name"`
		} `json:"members"`
	}
	if e = json.Unmarshal(call(token, "group.list", struct{}{}, 200), &namedGroups); e != nil {
		t.Fatal(e)
	}
	for _, group := range namedGroups {
		if group.ID == groupID && (len(group.Members) != 1 || group.Members[0].ChannelName != "CI channel") {
			t.Fatal("group member names missing")
		}
	}
	var quota struct {
		Platform struct {
			Remaining *int64 `json:"remaining"`
		} `json:"platform"`
		Merchant struct {
			Remaining *int64 `json:"remaining"`
		} `json:"merchant"`
	}
	raw = call(token, "quota.get", map[string]any{"channel_id": chID, "merchant_id": mid}, 200)
	if e = json.Unmarshal(raw, &quota); e != nil || quota.Platform.Remaining == nil || *quota.Platform.Remaining != 10000 || quota.Merchant.Remaining == nil || *quota.Merchant.Remaining != 3000 {
		t.Fatal("quota snapshot mismatch", e)
	}
	call(reader, "route.preview", map[string]any{}, 403)
	raw = call(token, "route.preview", map[string]any{"merchant_id": mid, "group_id": groupID, "payment_method": "alipay", "amount": 100}, 200)
	var preview struct {
		Eligible []json.RawMessage `json:"eligible"`
	}
	if e = json.Unmarshal(raw, &preview); e != nil || preview.Eligible == nil || len(preview.Eligible) != 0 {
		t.Fatal("disabled channel eligible", string(raw), e)
	}
	var cursorCount int
	if e = chDB.QueryRow("SELECT COUNT(*) FROM channel_route_cursor WHERE group_id=?", groupID).Scan(&cursorCount); e != nil || cursorCount != 0 {
		t.Fatal("preview mutated route cursor", cursorCount, e)
	}
	call(reader, "ledger.settlement.list", struct{}{}, 403)
	call(token, "ledger.balance", map[string]any{"merchant_id": mid}, 200)
	call(reader, "ledger.funds.overview", map[string]any{"currency": "CNY"}, 403)
	call(token, "ledger.funds.overview", map[string]any{"merchant_id": mid, "currency": "CNY"}, 200)
	call(token, "channel.stats", map[string]any{"channel_id": chID, "platform_only": true}, 200)
	call(token, "channel.stats", map[string]any{"channel_id": chID, "platform_only": true, "merchant_id": mid}, 400)
	call(reader, "config.update-batch", map[string]any{}, 403)
	call(reader, "config.storage.get", struct{}{}, 403)
	call(reader, "config.storage.save", struct{}{}, 403)
	call(reader, "config.storage.test", struct{}{}, 403)
	call(token, "config.runtime.storage", struct{}{}, 404)
	rawStorage := call(token, "config.storage.get", struct{}{}, 200)
	if bytes.Contains(rawStorage, []byte("enc:v1:")) {
		t.Fatal("storage credentials leaked to HTTP")
	}
	if !bytes.Contains(rawStorage, []byte("\"enabled\":false")) {
		t.Fatal("storage should start disabled")
	}
	call(token, "config.storage.status", struct{}{}, 200)
	call(reader, "merchant.get", map[string]any{"id": mid}, 200)
	call(token, "ledger.settlement.list", map[string]any{"channel_id": chID}, 200)
	call(token, "ledger.settlement.get", map[string]any{"batch_no": "NOT_FOUND_CI"}, 404)
	call(token, "refund.get", map[string]any{"refund_no": "NOT_FOUND_CI"}, 404)
	call(token, "quota.reserve", map[string]any{}, 404)
	call(token, "bizorder.list", struct{}{}, 200)
	call(token, "payorder.list", struct{}{}, 200)
	call(reader, "file.list", struct{}{}, 403)
	call(token, "file.list", struct{}{}, 200)
	call(token, "file.register", struct{}{}, 404)
	call(reader, "portal.admin.users", map[string]any{"merchant_id": mid}, 403)
	call(token, "portal.admin.owner.save", map[string]any{"merchant_id": mid, "username": "ci_owner", "password": "ci-owner-password-123"}, 200)
	call(token, "portal.admin.users", map[string]any{"merchant_id": mid}, 200)
	var owner struct {
		Token    string                  `json:"token"`
		Identity merchant.PortalIdentity `json:"identity"`
	}
	if e = mc.Call(ctx, "portal.login", map[string]string{"merchant_code": "CI_MERCHANT", "username": "ci_owner", "password": "ci-owner-password-123"}, &owner); e != nil || owner.Identity.MerchantID != mid || owner.Identity.Role != "OWNER" || owner.Token == "" {
		t.Fatal("owner login failed", e)
	}
	var out json.RawMessage
	if e = mc.Call(ctx, "portal.user.save", map[string]any{"token": owner.Token, "password": "ci-owner-password-123", "new_password": "ci-sub-password-123", "username": "ci_sub", "status": 1, "scopes": []string{"orders:read"}}, &out); e != nil {
		t.Fatal(e)
	}
	var sub struct {
		Token    string                  `json:"token"`
		Identity merchant.PortalIdentity `json:"identity"`
	}
	if e = mc.Call(ctx, "portal.login", map[string]string{"merchant_code": "CI_MERCHANT", "username": "ci_sub", "password": "ci-sub-password-123"}, &sub); e != nil || sub.Identity.Role != "READER" {
		t.Fatal("subaccount login", e)
	}
	if !sub.Identity.Allows("orders:read") || sub.Identity.Allows("funds:read") || sub.Identity.Allows("refunds:write") {
		t.Fatal("subaccount scope isolation")
	}
	call(reader, "health.overview", struct{}{}, 403)
	call(token, "health.overview", struct{}{}, 200)
	if e = mc.Call(ctx, "portal.credential.create", map[string]any{"token": sub.Token, "password": "ci-sub-password-123", "name": "no"}, &out); e == nil {
		t.Fatal("reader created credential")
	}
	if e = mc.Call(ctx, "portal.user.save", map[string]any{"token": owner.Token, "password": "ci-owner-password-123", "id": sub.Identity.ID, "username": "ci_sub", "status": 0}, &out); e != nil {
		t.Fatal("disable reader", e)
	}
	if e = mc.Call(ctx, "portal.authorize", map[string]string{"token": sub.Token}, &out); e == nil {
		t.Fatal("revoked reader session accepted")
	}
	call(token, "portal.admin.owner.save", map[string]any{"merchant_id": mid, "username": "ci_owner", "password": "ci-owner-password-new-123"}, 200)
	if e = mc.Call(ctx, "portal.authorize", map[string]string{"token": owner.Token}, &out); e == nil {
		t.Fatal("owner session not revoked after reset")
	}
	if e = mc.Call(ctx, "portal.login", map[string]string{"merchant_code": "CI_MERCHANT", "username": "ci_owner", "password": "ci-owner-password-new-123"}, &owner); e != nil {
		t.Fatal(e)
	}
	var menroll struct {
		Secret string `json:"secret"`
	}
	if e = mc.Call(ctx, "portal.mfa.begin", map[string]string{"token": owner.Token, "password": "ci-owner-password-new-123"}, &menroll); e != nil {
		t.Fatal(e)
	}
	mkey, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(menroll.Secret)
	if e != nil {
		t.Fatal(e)
	}
	var mcounter [8]byte
	binary.BigEndian.PutUint64(mcounter[:], uint64(time.Now().Unix()/30))
	mmac := hmac.New(sha1.New, mkey)
	mmac.Write(mcounter[:])
	msum := mmac.Sum(nil)
	moff := int(msum[len(msum)-1] & 15)
	motp := fmt.Sprintf("%06d", (binary.BigEndian.Uint32(msum[moff:moff+4])&0x7fffffff)%1000000)
	var mrecovery struct {
		Recovery []string `json:"recovery_codes"`
	}
	if e = mc.Call(ctx, "portal.mfa.confirm", map[string]string{"token": owner.Token, "password": "ci-owner-password-new-123", "factor": motp}, &mrecovery); e != nil || len(mrecovery.Recovery) != 8 {
		t.Fatal("merchant MFA enrollment failed", e)
	}
	if e = mc.Call(ctx, "portal.authorize", map[string]string{"token": owner.Token}, &out); e == nil {
		t.Fatal("merchant enrollment did not revoke session")
	}
	mlogin := map[string]string{"merchant_code": "CI_MERCHANT", "username": "ci_owner", "password": "ci-owner-password-new-123", "factor": motp}
	if e = mc.Call(ctx, "portal.login", mlogin, &owner); e == nil {
		t.Fatal("merchant MFA replay accepted")
	}
	mlogin["factor"] = mrecovery.Recovery[0]
	if e = mc.Call(ctx, "portal.login", mlogin, &owner); e != nil {
		t.Fatal("merchant recovery login", e)
	}
	if e = mc.Call(ctx, "portal.login", mlogin, &owner); e == nil {
		t.Fatal("merchant recovery replay accepted")
	}
	// Enable MFA on a delegated test account. The enrollment code is computed
	// from its test secret; never print recovery credentials.
	var enrollment struct {
		Secret string `json:"secret"`
	}
	if e = json.Unmarshal(call(reader, "mfa.begin", map[string]string{"password": "reader-test-password"}, 200), &enrollment); e != nil {
		t.Fatal(e)
	}
	keyBytes, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrollment.Secret)
	if e != nil {
		t.Fatal(e)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(time.Now().Unix()/30))
	mac := hmac.New(sha1.New, keyBytes)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	off := int(sum[len(sum)-1] & 15)
	otp := fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1000000)
	var mfa struct {
		Recovery []string `json:"recovery_codes"`
	}
	if e = json.Unmarshal(call(reader, "mfa.confirm", map[string]string{"password": "reader-test-password", "factor": otp}, 200), &mfa); e != nil || len(mfa.Recovery) != 8 {
		t.Fatal("MFA enrollment failed", e)
	}
	call(reader, "merchant.list", struct{}{}, 401)
	call("", "login", map[string]string{"username": "ci_reader", "password": "reader-test-password"}, 401)
	call("", "login", map[string]string{"username": "ci_reader", "password": "reader-test-password", "factor": otp}, 401)
	var recovered struct {
		Token string `json:"token"`
	}
	if e = json.Unmarshal(call("", "login", map[string]string{"username": "ci_reader", "password": "reader-test-password", "factor": mfa.Recovery[0]}, 200), &recovered); e != nil || recovered.Token == "" {
		t.Fatal("recovery login failed", e)
	}
	call("", "login", map[string]string{"username": "ci_reader", "password": "reader-test-password", "factor": mfa.Recovery[0]}, 401)
	call(recovered.Token, "mfa.disable", map[string]string{"password": "reader-test-password", "factor": mfa.Recovery[1]}, 200)
	call(recovered.Token, "merchant.list", struct{}{}, 401)
	call(token, "logout", struct{}{}, 200)
	call(token, "merchant.list", struct{}{}, 401)
}
