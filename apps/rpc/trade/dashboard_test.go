package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/dashboard"
	"os"
	"testing"
	"time"
)

func TestDashboardEventTimeScopeRetriesAndDrilldown(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.DBName = "mpay_trade"
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := Service{DB: db}
	ctx := context.Background()
	prefix := fmt.Sprintf("DASH_%d", time.Now().UnixNano())
	mid := uint64(982341)
	cid := mid + 1
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	created := time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC)
	paid := created.Add(time.Hour)
	old := created.Add(-24 * time.Hour)
	asof := created.Add(3 * time.Hour)
	// An old-created order paid today must count today; a retry must not increase business completion denominator.
	add := func(i int, merchant, channel uint64, amount int64, state string, c time.Time, p *time.Time) {
		biz := fmt.Sprintf("%s_B%d", prefix, i)
		pay := fmt.Sprintf("%s_P%d", prefix, i)
		exec("INSERT INTO biz_order(biz_no,merchant_id,merchant_order_no,amount,currency,status,created_at) VALUES(?,?,?,?,'CNY',?,?)", biz, merchant, biz, amount, state, c)
		exec("INSERT INTO biz_order_request(biz_no,merchant_id,merchant_order_no,request_hash,payment_method,subject,notify_url,return_url,expires_at) VALUES(?,?,?,?,'alipay','test','https://example.invalid/notify','',?)", biz, merchant, biz, make([]byte, 32), asof)
		exec("INSERT INTO pay_order(pay_no,biz_no,attempt_no,merchant_id,channel_id,amount,currency,fee_bp,config_version,status,created_at) VALUES(?,?,1,?,?,?,'CNY',60,1,?,?)", pay, biz, merchant, channel, amount, state, c)
		exec("INSERT INTO pay_attempt_runtime(pay_no,plugin_code,paid_at) VALUES(?,'alipay_api',?)", pay, p)
	}
	add(0, mid, cid, 100, "SUCCESS", old, &paid)
	add(1, mid, cid, 200, "SUCCESS", created, &paid)
	add(2, mid, cid, 300, "FAILED", created, nil)
	add(3, mid+1, cid, 900, "SUCCESS", created, &paid)
	add(4, mid, cid+1, 800, "SUCCESS", created, &paid)
	add(5, mid, cid, 400, "SUCCESS", old, nil)
	before := old.Add(time.Hour)
	add(6, mid, cid, 50, "SUCCESS", old, &before)
	afterCutoff := old.Add(5 * time.Hour)
	add(7, mid, cid, 60, "SUCCESS", old, &afterCutoff)
	exec("INSERT INTO pay_order(pay_no,biz_no,attempt_no,merchant_id,channel_id,amount,currency,fee_bp,config_version,status,created_at) VALUES(?,?,2,?,?,300,'CNY',60,1,'FAILED',?)", prefix+"_retry", prefix+"_B2", mid, cid, created)
	exec("INSERT INTO refund_order(refund_no,biz_no,pay_no,merchant_id,merchant_refund_no,idempotency_key,request_hash,channel_id,amount,currency,reason,status,success_at,next_at,created_at) VALUES(?,?,?,?,?,?,?, ?,30,'CNY','test','SUCCESS',?,?,?)", prefix+"_R", prefix+"_B0", prefix+"_P0", mid, prefix+"_R", prefix+"_R", make([]byte, 32), cid, paid, paid, old)
	q := dashboard.Query{MerchantID: mid, ChannelID: cid, AsOf: asof, Orders: true, Refunds: true, Channels: true, Ranking: true}
	raw, _ := json.Marshal(q)
	value, e := s.dashboard(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	out := value.(map[string]any)
	current := out["current"].(map[string]any)
	if current["amount"] != "300" || current["count"] != int64(2) {
		t.Fatalf("wrong event/scope metrics: %+v", current)
	}
	if out["previous"].(map[string]any)["amount"] != "50" {
		t.Fatal("previous period cutoff lost")
	}
	completion := out["completion"].(map[string]any)
	if fmt.Sprint(completion["total"]) != "2" || fmt.Sprint(completion["succeeded"]) != "1" {
		t.Fatalf("retry inflated business cohort: %+v", completion)
	}
	if out["unrecorded_success_times"] != int64(1) || out["refunds"].(map[string]any)["amount"] != "30" {
		t.Fatal("missing event time/refund metrics")
	}
	channels := out["channels"].([]map[string]any)
	if len(channels) != 1 || channels[0]["amount"] != "300" || fmt.Sprint(channels[0]["attempts"]) != "3" {
		t.Fatalf("channel grouping: %+v", channels)
	}
	filters := map[string]any{"merchant_id": mid, "channel_id": cid, "status": "SUCCESS", "timezone": "Asia/Shanghai", "time_basis": "success", "from_date": "2026-12-05", "to_date": "2026-12-05"}
	raw, _ = json.Marshal(filters)
	page, e := s.paymentWorkspaceList(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(page.(OrderListPage).Items.([]PaymentWorkspaceItem)) != 2 {
		t.Fatal("success-time drilldown differs")
	}
	refunds, e := s.refundList(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(refunds)
	var rows []map[string]any
	json.Unmarshal(b, &rows)
	if len(rows) != 1 {
		t.Fatal("refund drilldown lost old-created refund")
	}
	// Aggregates larger than JS's exact range are serialized as integer strings.
	exec("UPDATE pay_order SET amount=9007199254740993 WHERE pay_no=?", prefix+"_P0")
	raw, _ = json.Marshal(q)
	value, e = s.dashboard(ctx, raw)
	if e != nil || value.(map[string]any)["current"].(map[string]any)["amount"] != "9007199254741193" {
		t.Fatal("large aggregate precision lost", e)
	}
	q.MerchantID = mid + 2
	raw, _ = json.Marshal(q)
	value, e = s.dashboard(ctx, raw)
	if e != nil || value.(map[string]any)["current"].(map[string]any)["amount"] != "0" {
		t.Fatal("empty merchant must stay isolated", e)
	}
}
