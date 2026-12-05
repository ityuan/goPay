package ledger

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

func TestDashboardBookFeesAndMerchantIsolation(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.DBName = "mpay_ledger"
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx := context.Background()
	s := Service{DB: db}
	prefix := fmt.Sprintf("DASH%d", time.Now().UnixNano())
	mid := uint64(982343)
	paid := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	p := PaymentPost{PayNo: prefix, BizNo: prefix, MerchantID: mid, ChannelID: mid, Amount: 10000, Currency: "CNY", FeeBP: 100, ProviderTradeNo: prefix, PaidAt: paid}
	if _, e = s.postPayment(ctx, p); e != nil {
		t.Fatal(e)
	}
	if _, e = s.postRefund(ctx, RefundPost{RefundNo: prefix + "R", IdempotencyKey: prefix + "R", PayNo: p.PayNo, BizNo: p.BizNo, MerchantID: mid, ChannelID: mid, Amount: 2000, Currency: "CNY", ProviderRefundNo: prefix + "R", OccurredAt: paid.Add(time.Minute)}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.preparePayout(ctx, mustDashboardJSON(PayoutPrepare{BatchNo: prefix + "B", IdempotencyKey: prefix + "B", MerchantID: mid, Amount: 1000, Currency: "CNY"})); e != nil {
		t.Fatal(e)
	}
	q := dashboard.Query{MerchantID: mid, AsOf: paid.Add(time.Hour), Funds: true}
	out, e := s.dashboard(ctx, mustDashboardJSON(q))
	if e != nil {
		t.Fatal(e)
	}
	value := out.(map[string]any)
	if value["current"].(map[string]string)["charged"] != "100" || value["current"].(map[string]string)["refunded"] != "20" {
		t.Fatalf("fee facts incorrect %+v", value)
	}
	funds := value["funds"].(map[string]string)
	if funds["book_balance"] != "7920" || funds["reserved"] != "1000" {
		t.Fatalf("wrong balance/reserve %+v", funds)
	}
	rows, e := s.journals(ctx, mustDashboardJSON(map[string]any{"merchant_id": mid, "channel_id": mid, "from_date": "2026-12-05", "to_date": "2026-12-05", "timezone": "Asia/Shanghai", "event_type": "payment.success"}))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(rows)
	var list []any
	json.Unmarshal(b, &list)
	if len(list) != 1 {
		t.Fatal("journal drilldown differs")
	}
	q.Funds = false
	out, e = s.dashboard(ctx, mustDashboardJSON(q))
	if e != nil || out.(map[string]any)["funds"] != nil {
		t.Fatal("unauthorized funds", e)
	}
	q.Funds = true
	q.MerchantID++
	out, e = s.dashboard(ctx, mustDashboardJSON(q))
	if e != nil || out.(map[string]any)["funds"].(map[string]string)["book_balance"] != "0" {
		t.Fatal("merchant isolation", e)
	}
}
func mustDashboardJSON(v any) []byte { b, _ := json.Marshal(v); return b }
