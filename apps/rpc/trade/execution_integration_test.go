package trade

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"github.com/ityuan/goPay/apps/rpc/trade/domain"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestPersistBeforeDispatchAndOutbox(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, e := (Service{DB: db}).Create(ctx, CreateRequest{MerchantID: 99902, IdempotencyKey: "ci_execution_1234", Payment: CreatePayment{MerchantOrderNo: "CI_EXECUTION", Subject: "Test", Amount: 100, Currency: "CNY", PaymentMethod: "alipay", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}})
	if e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	x := Executor{
		DB: db, Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
			return routing.Candidate{ChannelID: 999, ConfigVersion: 1, PluginCode: "test", FeeBP: 60}, nil
		},
		Reserve: func(context.Context, Attempt) error { return nil },
		Pay: func(ctx context.Context, a Attempt) (contract.Result, error) {
			calls.Add(1)
			var state string
			if e := db.QueryRowContext(ctx, "SELECT status FROM pay_order WHERE pay_no=?", a.PayNo).Scan(&state); e != nil || state != "DISPATCHING" {
				t.Errorf("dispatch not persisted: %s %v", state, e)
			}
			return contract.Result{Status: contract.Paying, PresentationType: "qr", Presentation: "test:nonpayable"}, nil
		},
	}
	a, e := x.Prepare(ctx, 99902, v.OrderNo)
	if e != nil {
		t.Fatal(e)
	}
	b, e := x.Prepare(ctx, 99902, v.OrderNo)
	if e != nil || b.PayNo != a.PayNo {
		t.Fatal(b, e)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := x.Dispatch(ctx, v.OrderNo); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("upstream calls: %d", calls.Load())
	}
	fact := VerifiedFact{PayNo: a.PayNo, ChannelID: a.ChannelID, Amount: 100, Currency: "CNY", TradeNo: "ci_trade_999", PaidAt: time.Now().UTC().Truncate(time.Microsecond), Event: domain.VerifiedSuccess}
	if e = x.RecordFact(ctx, fact); e != nil {
		t.Fatal(e)
	}
	if e = x.RecordFact(ctx, fact); e != nil {
		t.Fatal(e)
	}
	var count int
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM outbox_event WHERE event_id=? AND event_type='quota.confirm'", a.PayNo+":SUCCESS").Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
	var stateEvents int
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pay_state_event WHERE pay_no=? AND to_state='SUCCESS'", a.PayNo).Scan(&stateEvents); e != nil || stateEvents != 1 {
		t.Fatal("duplicate success audit event", stateEvents, e)
	}
	fact.Amount = 101
	if e = x.RecordFact(ctx, fact); e == nil {
		t.Fatal("mismatched amount accepted")
	}
}

func TestSafeReservationRerouteOnlyOnDefinitiveRejection(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := Service{DB: db}
	v, e := svc.Create(ctx, CreateRequest{MerchantID: 99903, IdempotencyKey: "ci_reroute_123456", Payment: CreatePayment{MerchantOrderNo: "CI_REROUTE", Subject: "Reroute", Amount: 100, Currency: "CNY", PaymentMethod: "alipay", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}})
	if e != nil {
		t.Fatal(e)
	}
	var selected atomic.Int32
	var paid atomic.Int32
	var reserved atomic.Int32
	x := Executor{
		DB: db,
		Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
			return routing.Candidate{ChannelID: 1001, ConfigVersion: 1, PluginCode: "test", FeeBP: 0}, nil
		},
		SelectExcluding: func(_ context.Context, _ uint64, _ string, _ int64, excluded []uint64) (routing.Candidate, error) {
			selected.Add(1)
			if len(excluded) != 1 || excluded[0] != 1001 {
				t.Fatalf("unsafe exclusion set: %v", excluded)
			}
			return routing.Candidate{ChannelID: 1002, ConfigVersion: 1, PluginCode: "test", FeeBP: 0}, nil
		},
		Reserve: func(_ context.Context, a Attempt) error {
			if a.ChannelID == 1001 {
				return status.Error(codes.Aborted, "reservation rejected before hold")
			}
			reserved.Add(1)
			return nil
		},
		Pay: func(context.Context, Attempt) (contract.Result, error) {
			paid.Add(1)
			return contract.Result{Status: contract.Paying, PresentationType: "qr", Presentation: "test:nonpayable"}, nil
		},
	}
	a, e := x.Prepare(ctx, 99903, v.OrderNo)
	if e != nil {
		t.Fatal(e)
	}
	if e = x.Dispatch(ctx, v.OrderNo); e != nil {
		t.Fatal(e)
	}
	if selected.Load() != 1 || reserved.Load() != 1 || paid.Load() != 1 {
		t.Fatalf("select=%d reserve=%d pay=%d", selected.Load(), reserved.Load(), paid.Load())
	}
	var count int
	var first, last string
	var rejected bool
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*),MIN(status),MAX(status) FROM pay_order WHERE biz_no=?", v.OrderNo).Scan(&count, &first, &last); e != nil {
		t.Fatal(e)
	}
	if count != 2 {
		t.Fatalf("attempt count %d", count)
	}
	if e = db.QueryRowContext(ctx, "SELECT reservation_rejected FROM pay_attempt_runtime WHERE pay_no=?", a.PayNo).Scan(&rejected); e != nil || !rejected {
		t.Fatalf("first attempt not fenced: %v %v", rejected, e)
	}
	var secondChannel uint64
	var secondStatus string
	if e = db.QueryRowContext(ctx, "SELECT channel_id,status FROM pay_order WHERE biz_no=? AND attempt_no=2", v.OrderNo).Scan(&secondChannel, &secondStatus); e != nil {
		t.Fatal(e)
	}
	if secondChannel != 1002 || secondStatus != "PAYING" {
		t.Fatalf("second attempt channel=%d status=%s", secondChannel, secondStatus)
	}
	if safeReservationReject(status.Error(codes.Unavailable, "timeout")) || safeReservationReject(status.Error(codes.Aborted, "other abort")) {
		t.Fatal("ambiguous errors must not reroute")
	}
}

func TestAmbiguousDispatchNeverReroutes(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, e := (Service{DB: db}).Create(ctx, CreateRequest{MerchantID: 99904, IdempotencyKey: "ci_unknown_123456", Payment: CreatePayment{MerchantOrderNo: "CI_UNKNOWN", Subject: "Unknown", Amount: 100, Currency: "CNY", PaymentMethod: "alipay", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}})
	if e != nil {
		t.Fatal(e)
	}
	var reroutes atomic.Int32
	x := Executor{
		DB: db, Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
			return routing.Candidate{ChannelID: 1101, ConfigVersion: 1, PluginCode: "test"}, nil
		},
		SelectExcluding: func(context.Context, uint64, string, int64, []uint64) (routing.Candidate, error) {
			reroutes.Add(1)
			return routing.Candidate{ChannelID: 1102, ConfigVersion: 1, PluginCode: "test"}, nil
		},
		Reserve: func(context.Context, Attempt) error { return nil },
		Pay: func(context.Context, Attempt) (contract.Result, error) {
			return contract.Result{}, errors.New("simulated provider timeout")
		},
	}
	if _, e = x.Prepare(ctx, 99904, v.OrderNo); e != nil {
		t.Fatal(e)
	}
	if e = x.Dispatch(ctx, v.OrderNo); status.Code(e) != codes.Unavailable {
		t.Fatalf("expected unknown dispatch, got %v", e)
	}
	if reroutes.Load() != 0 {
		t.Fatal("ambiguous dispatch triggered failover")
	}
	var count int
	var state string
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*),MAX(status) FROM pay_order WHERE biz_no=?", v.OrderNo).Scan(&count, &state); e != nil || count != 1 || state != "UNKNOWN" {
		t.Fatal(count, state, e)
	}
}

func TestNoReservationRecoveryClosesWithoutQuotaOutbox(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, e := (Service{DB: db}).Create(ctx, CreateRequest{MerchantID: 99905, IdempotencyKey: "ci_nores_1234567", Payment: CreatePayment{MerchantOrderNo: "CI_NORES", Subject: "No reserve", Amount: 100, Currency: "CNY", PaymentMethod: "alipay", NotifyURL: "https://example.com/notify", ExpireSeconds: 900}})
	if e != nil {
		t.Fatal(e)
	}
	x := Executor{DB: db, Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
		return routing.Candidate{ChannelID: 1201, ConfigVersion: 1, PluginCode: "test"}, nil
	}}
	a, e := x.Prepare(ctx, 99905, v.OrderNo)
	if e != nil {
		t.Fatal(e)
	}
	if e = x.RecordNoReservation(ctx, a); e != nil {
		t.Fatal(e)
	}
	var bizState, payState string
	var events int
	if e = db.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=?", v.OrderNo).Scan(&bizState); e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRowContext(ctx, "SELECT status FROM pay_order WHERE pay_no=?", a.PayNo).Scan(&payState); e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM outbox_event WHERE event_id LIKE ?", a.PayNo+":%").Scan(&events); e != nil {
		t.Fatal(e)
	}
	if bizState != "CLOSED" || payState != "CLOSED" || events != 0 {
		t.Fatal(bizState, payState, events)
	}
}
