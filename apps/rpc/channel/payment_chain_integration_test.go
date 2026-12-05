package channel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/api/payment"
	"github.com/ityuan/goPay/apps/rpc/merchant"
	"github.com/ityuan/goPay/apps/rpc/trade"
	"github.com/ityuan/goPay/pkg/payment/plugins/alipay"
	"github.com/ityuan/goPay/pkg/payment/provider"
	"github.com/ityuan/goPay/pkg/payment/signer"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
)

type testRT func(*http.Request) (*http.Response, error)

func (f testRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Disposable schemas isolate this integration test from parallel package tests.
// All provider HTTP is intercepted; the callback target is intentionally
// loopback and must be rejected by the outbound notification sender.
func TestPaymentChainMySQL(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	root, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	clone := func(source string, tables []string) *sql.DB {
		t.Helper()
		name := "ci_chain_" + source + "_" + suffix
		if _, e := root.ExecContext(ctx, "CREATE DATABASE "+name+" CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			db, e := sql.Open("mysql", cfg.FormatDSN())
			if e == nil {
				defer db.Close()
				_, _ = db.Exec("DROP DATABASE " + name)
			}
		})
		for _, table := range tables {
			if _, e := root.ExecContext(ctx, "CREATE TABLE "+name+"."+table+" LIKE mpay_"+source+"."+table); e != nil {
				t.Fatal(e)
			}
		}
		c := cfg.Clone()
		c.DBName = name
		c.ParseTime = true
		c.Loc = time.UTC
		db, e := sql.Open("mysql", c.FormatDSN())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	md := clone("merchant", []string{"merchant", "merchant_api_credential", "merchant_api_nonce", "merchant_credential_policy", "merchant_credential_network"})
	cd := clone("channel", []string{"payment_method", "payment_channel", "channel_group", "channel_group_item", "merchant_payment_config", "merchant_payment_channel", "channel_daily_quota", "channel_pending_quota", "channel_quota_reservation", "channel_payment_execution", "channel_payment_trust_snapshot", "channel_provider_trust_key", "channel_route_cursor"})
	td := clone("trade", []string{"biz_order", "biz_order_request", "open_idempotency", "pay_order", "pay_attempt_runtime", "outbox_event", "outbox_retry", "trade_exception", "trade_exception_case", "trade_exception_case_event", "trade_work_schedule", "merchant_notify_delivery", "pay_state_event", "provider_callback_audit", "merchant_notify_attempt", "pay_query_audit", "refund_order", "refund_idempotency", "refund_idempotency_lock", "outbox_retry_detail", "outbox_dead_letter"})
	key := []byte("0123456789abcdef0123456789abcdef")
	start := func(h rpcwire.Handler) rpcwire.Client {
		t.Helper()
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		s := rpcwire.NewServer(key, h)
		go s.Serve(l)
		t.Cleanup(func() { s.Stop(); l.Close() })
		c, e := rpcwire.Dial(l.Addr().String(), key)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Conn.Close() })
		return c
	}
	sys := start(func(context.Context, rpcwire.Command) (any, error) {
		return []map[string]any{
			{"key": "business.timezone", "value": "UTC"},
			{"key": "payment.enabled", "value": false},
			{"key": "payment.expire_seconds", "value": 900},
			{"key": "payment.callback_base", "value": "https://example.invalid"},
			{"key": "notify.retry_seconds", "value": []int{10, 30}},
		}, nil
	})
	exec := func(db *sql.DB, q string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(md, "INSERT INTO merchant(id,merchant_code,name,status) VALUES(1,'CI_CHAIN','CI merchant',1)")
	ms := merchant.Service{DB: md, Key: key}
	mc := start(ms.Handle)
	var cred struct {
		APIKey string `json:"api_key"`
		Secret string `json:"api_secret"`
	}
	if e = mc.Call(ctx, "credential.create", map[string]uint64{"merchant_id": 1}, &cred); e != nil {
		t.Fatal(e)
	}
	merchantKey, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	upstreamKey, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	priv := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(merchantKey)}))
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&upstreamKey.PublicKey)}))
	raw, e := json.Marshal(map[string]string{"app_id": "ci_app", "seller_id": "ci_seller", "private_key": priv, "alipay_public_key": pub})
	if e != nil {
		t.Fatal(e)
	}
	cipher, e := secret.Seal(key, raw, []byte("CI_CH:alipay_api"))
	if e != nil {
		t.Fatal(e)
	}
	limit := `{"daily_limit":{"enabled":true,"max_amount":500}}`
	exec(cd, "INSERT INTO payment_method(id,code,name,status) VALUES(1,'alipay','Alipay',1)")
	exec(cd, "INSERT INTO payment_channel(id,channel_code,channel_name,payment_method_id,plugin_code,plugin_config,trade_limit,status) VALUES(1,'CI_CH','CI channel',1,'alipay_api',JSON_OBJECT('cipher',?),?,1)", cipher, limit)
	exec(cd, "INSERT INTO merchant_payment_channel(merchant_id,channel_id,trade_limit,status) VALUES(1,1,?,1)", `{"daily_limit":{"enabled":true,"max_amount":300}}`)
	exec(cd, "INSERT INTO channel_group(id,name,payment_method_id,strategy,fixed_channel_id,status) VALUES(1,'CI group',1,'FIXED',1,1)")
	exec(cd, "INSERT INTO channel_group_item(group_id,channel_id,weight,sort_order) VALUES(1,1,1,1)")
	exec(cd, "INSERT INTO merchant_payment_config(merchant_id,payment_method_id,channel_group_id,fee_bp,status) VALUES(1,1,1,60,1)")
	previous := plugins[0].Implemented
	plugins[0].Implemented = true
	t.Cleanup(func() { plugins[0].Implemented = previous })
	var sent atomic.Int32
	transport := testRT(func(req *http.Request) (*http.Response, error) {
		sent.Add(1)
		b, e := io.ReadAll(req.Body)
		if e != nil {
			return nil, e
		}
		values, e := url.ParseQuery(string(b))
		if e != nil {
			return nil, e
		}
		if req.URL.Host != "openapi.alipay.com" {
			return nil, fmt.Errorf("unexpected provider host")
		}
		params := map[string]string{}
		for k, v := range values {
			if len(v) != 1 {
				return nil, fmt.Errorf("duplicate request field")
			}
			params[k] = v[0]
		}
		if e = provider.VerifyRSA2(&merchantKey.PublicKey, []byte(alipay.Canonical(params, false)), params["sign"]); e != nil {
			return nil, e
		}
		var response []byte
		switch values.Get("method") {
		case "alipay.trade.precreate":
			var p struct {
				PayNo string `json:"out_trade_no"`
			}
			if e = json.Unmarshal([]byte(values.Get("biz_content")), &p); e != nil {
				return nil, e
			}
			response, e = json.Marshal(map[string]string{"code": "10000", "out_trade_no": p.PayNo, "qr_code": "https://example.invalid/non-payable"})
		case "alipay.trade.refund":
			var p struct {
				PayNo        string `json:"out_trade_no"`
				RefundAmount string `json:"refund_amount"`
			}
			if e = json.Unmarshal([]byte(values.Get("biz_content")), &p); e != nil {
				return nil, e
			}
			response, e = json.Marshal(map[string]string{"code": "10000", "out_trade_no": p.PayNo, "refund_fee": p.RefundAmount, "fund_change": "Y", "gmt_refund_pay": time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")})
		default:
			return nil, fmt.Errorf("unexpected provider method %s", values.Get("method"))
		}
		if e != nil {
			return nil, e
		}
		sig, e := provider.SignRSA2(upstreamKey, response)
		if e != nil {
			return nil, e
		}
		methodKey := strings.ReplaceAll(values.Get("method"), ".", "_") + "_response"
		envelope, e := json.Marshal(map[string]any{methodKey: json.RawMessage(response), "sign": sig})
		if e != nil {
			return nil, e
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(envelope))}, nil
	})
	cs := Service{DB: cd, Key: key, Merchant: mc, System: sys, testTransport: transport}
	preflight, preflightErr := cs.connectionPreflight(ctx, []byte(`{"channel_id":1}`))
	if preflightErr != nil {
		t.Fatal("local channel configuration preflight", preflightErr)
	}
	preflightResult := preflight.(map[string]any)
	if preflightResult["config_valid"] != true || preflightResult["can_execute"] != true || preflightResult["network_request_performed"] != false || preflightResult["payment_attempt_created"] != false {
		t.Fatalf("unexpected local preflight result: %#v", preflightResult)
	}
	cc, ec := start(cs.Handle), start(cs.Execute)
	lc := start(func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action == "ledger.post-payment" || c.Action == "ledger.post-refund" {
			return map[string]string{"status": "POSTED"}, nil
		}
		return nil, fmt.Errorf("unexpected ledger action %s", c.Action)
	})
	rt := trade.NewRuntime(td, cc, ec, sys, mc, lc)
	ts := trade.Service{DB: td, Runtime: rt}
	tc := start(ts.Handle)
	g := payment.Gateway{Merchant: mc, Trade: tc, System: sys, Channel: cc, CashierKey: key}
	server := httptest.NewServer(g)
	defer server.Close()
	client := server.Client()
	client.Timeout = 15 * time.Second
	body := []byte(`{"merchant_order_no":"CI_CHAIN_ORDER","subject":"Test","amount":200,"currency":"CNY","payment_method":"alipay","notify_url":"https://127.0.0.1/notify","expire_seconds":900}`)
	request := func(nonce string, b []byte, want int) map[string]any {
		t.Helper()
		path := "/open/v1/payments"
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		idem := "ci-chain-idempotency"
		req, e := http.NewRequest("POST", server.URL+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Api-Key", cred.APIKey)
		req.Header.Set("X-Timestamp", stamp)
		req.Header.Set("X-Nonce", nonce)
		req.Header.Set("Idempotency-Key", idem)
		req.Header.Set("X-Signature", signer.Sign([]byte(cred.Secret), signer.Canonical("POST", path, "", stamp, nonce, b, idem)))
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		var out struct {
			Data map[string]any `json:"data"`
		}
		if e = json.NewDecoder(resp.Body).Decode(&out); e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode != want {
			t.Fatalf("payment API: HTTP %d, want %d", resp.StatusCode, want)
		}
		return out.Data
	}
	v := request("ci-chain-nonce-001", body, 200)
	request("ci-chain-nonce-001", body, 409)
	v2 := request("ci-chain-nonce-002", body, 200)
	if v["order_no"] != v2["order_no"] {
		t.Fatal("idempotency mismatch")
	}
	request("ci-chain-nonce-003", bytes.Replace(body, []byte("200"), []byte("201"), 1), 409)
	biz, ok := v["order_no"].(string)
	if !ok || biz == "" {
		t.Fatal("missing order")
	}
	a, e := rt.Executor.Prepare(ctx, 1, biz)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := rt.Executor.Dispatch(ctx, biz); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if sent.Load() != 1 {
		t.Fatalf("provider calls=%d", sent.Load())
	}
	var pending int64
	if e = cd.QueryRowContext(ctx, "SELECT pending_amount FROM channel_pending_quota WHERE channel_id=1 AND merchant_id=0").Scan(&pending); e != nil || pending != 200 {
		t.Fatal(pending, e)
	}
	token := strings.TrimPrefix(v["cashier_url"].(string), "/#/cashier/")
	req, e := http.NewRequest("GET", server.URL+"/cashier/v1/payment", nil)
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "Cashier "+token)
	resp, e := client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var cash struct {
		Data trade.PaymentView `json:"data"`
	}
	e = json.NewDecoder(resp.Body).Decode(&cash)
	resp.Body.Close()
	if e != nil || resp.StatusCode != 200 || cash.Data.PresentationType != "qr" {
		t.Fatal("cashier result", e, resp.StatusCode)
	}
	params := map[string]string{"app_id": "ci_app", "seller_id": "ci_seller", "out_trade_no": a.PayNo, "trade_no": "ci_upstream", "trade_status": "TRADE_SUCCESS", "total_amount": "2.00", "gmt_payment": time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05"), "sign_type": "RSA2"}
	sig, e := provider.SignRSA2(upstreamKey, []byte(alipay.Canonical(params, true)))
	if e != nil {
		t.Fatal(e)
	}
	params["sign"] = sig
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	for range 2 {
		resp, e = client.Post(server.URL+"/callback/v1/"+a.PayNo, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		if e != nil || resp.StatusCode != 200 || string(b) != "success" {
			t.Fatal("callback not accepted", resp.StatusCode, e)
		}
	}
	var callbacks int
	if e = td.QueryRowContext(ctx, "SELECT COUNT(*) FROM provider_callback_audit WHERE pay_no=? AND outcome='ACCEPTED'", a.PayNo).Scan(&callbacks); e != nil || callbacks != 2 {
		t.Fatal("callback audit missing", callbacks, e)
	}
	var successes int
	if e = td.QueryRowContext(ctx, "SELECT COUNT(*) FROM pay_state_event WHERE pay_no=? AND to_state='SUCCESS'", a.PayNo).Scan(&successes); e != nil || successes != 1 {
		t.Fatal("payment state audit", successes, e)
	}
	workerResult, e := rt.WorkerHandle(ctx, rpcwire.Command{Action: "worker.tick"})
	if e != nil {
		t.Fatal(e)
	}
	if detail, ok := workerResult.(map[string]any); ok {
		if categories, ok := detail["retry_categories"].([]string); ok {
			for _, category := range categories {
				if category == "outbox" {
					t.Fatalf("outbox worker failed during payment confirmation: %v", detail)
				}
			}
		}
	}
	var state string
	var attempts int
	if e = td.QueryRowContext(ctx, "SELECT state,attempts FROM merchant_notify_delivery WHERE biz_no=?", biz).Scan(&state, &attempts); e != nil || state != "PENDING" || attempts != 1 {
		t.Fatal("notification retry", state, attempts, e)
	}
	var attemptAudit int
	if e = td.QueryRowContext(ctx, "SELECT COUNT(*) FROM merchant_notify_attempt a JOIN merchant_notify_delivery d ON d.event_id=a.event_id WHERE d.biz_no=?", biz).Scan(&attemptAudit); e != nil || attemptAudit != 1 {
		t.Fatal("notification attempt audit", attemptAudit, e)
	}
	refund, e := ts.CreateRefund(ctx, trade.CreateRefundRequest{MerchantID: 1, IdempotencyKey: "ci-refund-idempotency-001", MerchantOrderNo: "CI_CHAIN_ORDER", MerchantRefundNo: "CI_REFUND_001", Amount: 200, Reason: "integration test"})
	if e != nil {
		t.Fatal(e)
	}
	refundAgain, e := ts.CreateRefund(ctx, trade.CreateRefundRequest{MerchantID: 1, IdempotencyKey: "ci-refund-idempotency-001", MerchantOrderNo: "CI_CHAIN_ORDER", MerchantRefundNo: "CI_REFUND_001", Amount: 200, Reason: "integration test"})
	if e != nil || refund.RefundNo != refundAgain.RefundNo {
		t.Fatal("refund idempotency", e)
	}
	if _, e = rt.WorkerHandle(ctx, rpcwire.Command{Action: "worker.tick"}); e != nil {
		t.Fatal(e)
	}
	var refundState string
	if e = td.QueryRowContext(ctx, "SELECT status FROM refund_order WHERE refund_no=?", refund.RefundNo).Scan(&refundState); e != nil || refundState != "SUCCESS" {
		t.Fatal("refund not finalized", refundState, e)
	}
	var refundEvent int
	if e = td.QueryRowContext(ctx, "SELECT COUNT(*) FROM merchant_notify_delivery WHERE event_id=?", refund.RefundNo+":refunded").Scan(&refundEvent); e != nil || refundEvent != 1 {
		t.Fatal("refund notification missing", refundEvent, e)
	}
	for _, mid := range []int{0, 1} {
		var success, pending int64
		if e = cd.QueryRowContext(ctx, "SELECT SUM(success_amount) FROM channel_daily_quota WHERE channel_id=1 AND merchant_id=?", mid).Scan(&success); e != nil || success != 200 {
			t.Fatal("quota success", mid, success, e)
		}
		if e = cd.QueryRowContext(ctx, "SELECT pending_amount FROM channel_pending_quota WHERE channel_id=1 AND merchant_id=?", mid).Scan(&pending); e != nil || pending != 0 {
			t.Fatal("quota pending", mid, pending, e)
		}
	}
}
