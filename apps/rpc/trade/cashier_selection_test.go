package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCashierSelectionLockedBeforeAttempt(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.DBName = "mpay_trade"
	cfg.ParseTime = true
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := Service{DB: db}
	req := CreateRequest{MerchantID: 99880, IdempotencyKey: "ci_cashier_choice_123", Payment: CreatePayment{MerchantOrderNo: "CI_CASHIER_CHOICE", Subject: "Test", Amount: 100, Currency: "CNY", PaymentMethod: "cashier", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}}
	v, e := s.Create(ctx, req)
	if e != nil {
		t.Fatal(e)
	}
	x := Executor{DB: db, Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
		t.Error("unselected order routed")
		return routing.Candidate{}, nil
	}}
	if _, e = x.Prepare(ctx, req.MerchantID, v.OrderNo); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("unselected order prepared", e)
	}
	choose := func(mid uint64, method string) error {
		raw, _ := json.Marshal(map[string]any{"merchant_id": mid, "order_no": v.OrderNo, "payment_method": method, "payment_scene": "NATIVE"})
		_, e := s.cashierSelect(ctx, raw)
		return e
	}
	if e = choose(req.MerchantID+1, "alipay"); status.Code(e) != codes.NotFound {
		t.Fatal("cross merchant choice", e)
	}
	var errs [2]error
	var wg sync.WaitGroup
	for i, m := range []string{"alipay", "wechat"} {
		wg.Add(1)
		go func(i int, m string) { defer wg.Done(); errs[i] = choose(req.MerchantID, m) }(i, m)
	}
	wg.Wait()
	count := 0
	for _, e := range errs {
		if e == nil {
			count++
		} else if status.Code(e) != codes.FailedPrecondition {
			t.Fatal(e)
		}
	}
	if count != 1 {
		t.Fatal("concurrent choice must have one winner", errs)
	}
	replay, e := s.Create(ctx, req)
	if e != nil || replay.OrderNo != v.OrderNo || replay.Method == "cashier" {
		t.Fatal("original idempotency no longer works", replay, e)
	}
	if e = choose(req.MerchantID, replay.Method); e != nil {
		t.Fatal("same selection not idempotent", e)
	}
}
