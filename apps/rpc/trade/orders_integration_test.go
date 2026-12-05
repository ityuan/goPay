package trade

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestConcurrentCreatePayment(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := CreateRequest{MerchantID: 99901, IdempotencyKey: "ci_idempotency_123", Payment: CreatePayment{MerchantOrderNo: "CI_ORDER_01", Subject: "Test", Amount: 9900, Currency: "CNY", PaymentMethod: "alipay", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}}
	var values [6]PaymentView
	var errs [6]error
	var wg sync.WaitGroup
	for i := range values {
		wg.Add(1)
		go func(i int) { defer wg.Done(); values[i], errs[i] = s.Create(ctx, r) }(i)
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil || values[i].OrderNo != values[0].OrderNo || values[i].OrderNo == "" {
			t.Fatalf("concurrent idempotency: %d %v", i, e)
		}
	}
	r.IdempotencyKey = "ci_idempotency_456"
	v, e := s.Create(ctx, r)
	if e != nil || v.OrderNo != values[0].OrderNo {
		t.Fatal(v, e)
	}
	r.Payment.Amount = 100
	if _, e = s.Create(ctx, r); status.Code(e) != codes.AlreadyExists {
		t.Fatal("changed payload accepted", e)
	}
	if _, e = view(ctx, db, 99902, v.OrderNo); status.Code(e) != codes.NotFound {
		t.Fatal("cross merchant read", e)
	}
}
