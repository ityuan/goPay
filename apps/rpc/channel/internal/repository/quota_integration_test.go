package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// Run exclusively against a disposable database initialized with
// migrations/init.sql. No production DSNs or credentials are accepted by CI.
func TestConcurrentQuotaLifecycle(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL test database not configured")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("test_%d", time.Now().UnixNano())
	pLimit := `{"daily_limit":{"enabled":true,"max_amount":100}}`
	mLimit := `{"daily_limit":{"enabled":true,"max_amount":90}}`
	res, err := db.ExecContext(ctx, "INSERT INTO payment_channel(channel_code,channel_name,payment_method_id,plugin_code,plugin_config,trade_limit,status) VALUES(?,?,1,'test',JSON_OBJECT(),?,1)", key, key, pLimit)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	// Dedicated merchant IDs avoid colliding with concurrently running admin fixtures.
	const merchantA, merchantB uint64 = 999810001, 999810002
	for _, m := range []uint64{merchantA, merchantB} {
		if _, err = db.ExecContext(ctx, "INSERT INTO merchant_payment_channel(merchant_id,channel_id,trade_limit,status) VALUES(?,?,?,1)", m, id, mLimit); err != nil {
			t.Fatal(err)
		}
	}
	// All inserted rows are test fixtures in a disposable CI schema.
	s := QuotaStore{DB: db, Zone: time.UTC}
	requests := []Request{{PayNo: key + "_a", MerchantID: merchantA, ChannelID: uint64(id), Amount: 70}, {PayNo: key + "_b", MerchantID: merchantB, ChannelID: uint64(id), Amount: 70}}
	var errs [2]error
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range requests {
		wg.Add(1)
		go func(i int) { defer wg.Done(); <-start; _, errs[i] = s.Reserve(ctx, requests[i]) }(i)
	}
	close(start)
	wg.Wait()
	winner, loser := 0, 1
	if errs[0] != nil {
		winner, loser = 1, 0
	}
	if errs[winner] != nil || !errors.Is(errs[loser], ErrLimit) || !strings.HasPrefix(errs[loser].Error(), "platform:") || !strings.Contains(errs[loser].Error(), "daily_limit") {
		t.Fatalf("expected one platform-limit rejection: %v", errs)
	}
	w, l := requests[winner], requests[loser]
	if _, err = s.Reserve(ctx, w); err != nil {
		t.Fatal(err)
	}
	var pending, orders int64
	if err = db.QueryRowContext(ctx, "SELECT pending_amount FROM channel_pending_quota WHERE channel_id=? AND merchant_id=0", id).Scan(&pending); err != nil || pending != 70 {
		t.Fatalf("pending=%d err=%v", pending, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT SUM(order_count) FROM channel_daily_quota WHERE channel_id=? AND merchant_id=0", id).Scan(&orders); err != nil || orders != 1 {
		t.Fatalf("orders=%d err=%v", orders, err)
	}
	if _, err = s.Release(ctx, w.PayNo, "verified test close"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Reserve(ctx, l); err != nil {
		t.Fatal(err)
	}
	paidAt := time.Now().UTC().Truncate(time.Microsecond)
	for i := 0; i < 2; i++ {
		result, e := s.Confirm(ctx, w.PayNo, paidAt)
		if e != nil || !result.Late {
			t.Fatalf("late success: %+v %v", result, e)
		}
	}
	if _, err = s.Confirm(ctx, l.PayNo, paidAt); err != nil {
		t.Fatal(err)
	}
	var success int64
	if err = db.QueryRowContext(ctx, "SELECT SUM(success_amount) FROM channel_daily_quota WHERE channel_id=? AND merchant_id=0", id).Scan(&success); err != nil || success != 140 {
		t.Fatalf("actual success=%d err=%v", success, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT pending_amount FROM channel_pending_quota WHERE channel_id=? AND merchant_id=0", id).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("pending=%d err=%v", pending, err)
	}
	if _, err = s.Reserve(ctx, Request{PayNo: key + "_c", MerchantID: merchantA, ChannelID: uint64(id), Amount: 1}); err == nil {
		t.Fatal("over-limit late success must stop new admission")
	}
}
