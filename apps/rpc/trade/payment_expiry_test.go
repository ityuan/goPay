package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func expiryConfigClient(t *testing.T) (rpcwire.Client, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	value, calls := new(atomic.Int64), new(atomic.Int64)
	value.Store(300)
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	key := make([]byte, 32)
	server := rpcwire.NewServer(key, func(_ context.Context, command rpcwire.Command) (any, error) {
		if command.Action != "config.list" {
			return nil, rpcwire.Bad("wrong action")
		}
		calls.Add(1)
		n := value.Load()
		if n < 0 {
			return nil, status.Error(codes.Unavailable, "offline")
		}
		if n == 0 {
			return []any{}, nil
		}
		return []map[string]any{{"key": "payment.expire_seconds", "value": n}}, nil
	})
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	client, e := rpcwire.Dial(listener.Addr().String(), key)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { client.Conn.Close() })
	return client, value, calls
}
func TestPaymentExpiryUsesLiveConfigDefaultAndCap(t *testing.T) {
	client, value, _ := expiryConfigClient(t)
	s := Service{Runtime: &Runtime{System: client}}
	for _, check := range []struct{ requested, want int }{{0, 300}, {900, 300}, {120, 120}, {300, 300}} {
		actual, e := s.paymentExpiry(context.Background(), check.requested)
		if e != nil || actual != check.want {
			t.Fatal(check, actual, e)
		}
	}
	value.Store(600)
	if actual, e := s.paymentExpiry(context.Background(), 900); e != nil || actual != 600 {
		t.Fatal("stale config", actual, e)
	}
	for _, n := range []int64{0, 59, 86401, -1} {
		value.Store(n)
		if _, e := s.paymentExpiry(context.Background(), 900); status.Code(e) != codes.Unavailable {
			t.Fatal("invalid/missing/unavailable config must not fall back to 900", n, e)
		}
	}
	if _, e := (Service{Runtime: &Runtime{}}).paymentExpiry(context.Background(), 900); status.Code(e) != codes.Unavailable {
		t.Fatal("runtime without config client", e)
	}
}
func TestPaymentExpirySnapshotAndIdempotency(t *testing.T) {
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
	client, limit, calls := expiryConfigClient(t)
	s := Service{DB: db, Runtime: &Runtime{System: client}}
	ctx := context.Background()
	prefix := fmt.Sprintf("EXP_%d", time.Now().UnixNano())
	request := CreateRequest{MerchantID: 99971, IdempotencyKey: prefix + "_idem", Payment: CreatePayment{MerchantOrderNo: prefix, Subject: "expiry regression", Amount: 1, Currency: "CNY", PaymentMethod: "cashier", NotifyURL: "https://example.invalid/notify", ExpireSeconds: 900}}
	first, e := s.Create(ctx, request)
	if e != nil {
		t.Fatal(e)
	}
	check := func(v PaymentView, seconds int) {
		t.Helper()
		var duration int
		if e := db.QueryRow("SELECT TIMESTAMPDIFF(SECOND,b.created_at,r.expires_at) FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no WHERE b.biz_no=?", v.OrderNo).Scan(&duration); e != nil || duration != seconds {
			t.Fatalf("stored expiry %d want %d err %v", duration, seconds, e)
		}
	}
	check(first, 300)
	limit.Store(600)
	before := calls.Load()
	replay, e := s.Create(ctx, request)
	if e != nil || !replay.ExpiresAt.Equal(first.ExpiresAt) || calls.Load() != before {
		t.Fatal("config change altered replay", replay, e)
	}
	request.IdempotencyKey = prefix + "_new_idem"
	limit.Store(-1)
	before = calls.Load()
	replay, e = s.Create(ctx, request)
	if e != nil || !replay.ExpiresAt.Equal(first.ExpiresAt) || calls.Load() != before {
		t.Fatal("business replay must work while config offline", e)
	}
	request.Payment.ExpireSeconds = 120
	if _, e = s.Create(ctx, request); status.Code(e) != codes.AlreadyExists {
		t.Fatal("different original payload accepted", e)
	}
	limit.Store(300)
	for i, expiry := range []int{0, 120, 900} {
		request.Payment.ExpireSeconds = expiry
		request.Payment.MerchantOrderNo = fmt.Sprintf("%s_%d", prefix, i)
		request.IdempotencyKey = fmt.Sprintf("%s_idem_%d", prefix, i)
		created, e := s.Create(ctx, request)
		if e != nil {
			t.Fatal(e)
		}
		want := expiry
		if want == 0 || want > 300 {
			want = 300
		}
		check(created, want)
	}
	limit.Store(-1)
	request.Payment.MerchantOrderNo = prefix + "_offline"
	request.IdempotencyKey = prefix + "_offline_idem"
	if _, e = s.Create(ctx, request); status.Code(e) != codes.Unavailable {
		t.Fatal("new order accepted without config", e)
	}
	var count int
	if e = db.QueryRow("SELECT COUNT(*) FROM biz_order WHERE merchant_id=? AND merchant_order_no=?", request.MerchantID, request.Payment.MerchantOrderNo).Scan(&count); e != nil || count != 0 {
		t.Fatal("configuration failure persisted order", count, e)
	}
	// Invalid explicit values retain the API's validation boundary.
	for _, expiry := range []int{-1, 59, 86401} {
		request.Payment.ExpireSeconds = expiry
		raw, _ := json.Marshal(request)
		if _, e = s.create(ctx, raw); status.Code(e) != codes.InvalidArgument {
			t.Fatal("invalid expiry accepted", expiry, e)
		}
	}
}
