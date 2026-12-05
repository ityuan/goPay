package trade

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"github.com/ityuan/goPay/apps/rpc/trade/domain"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func seedSucceededPaymentForRefund(t *testing.T, db *sql.DB, merchantID uint64, merchantOrderNo string, amount int64) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	created, err := (Service{DB: db}).Create(ctx, CreateRequest{
		MerchantID:     merchantID,
		IdempotencyKey: "ci_seed_" + merchantOrderNo,
		Payment: CreatePayment{
			MerchantOrderNo: merchantOrderNo,
			Subject:         "Refund concurrency test",
			Amount:          amount,
			Currency:        "CNY",
			PaymentMethod:   "alipay",
			NotifyURL:       "https://example.com/notify",
			ExpireSeconds:   900,
		},
	})
	if err != nil {
		t.Fatal("create payment", err)
	}

	executor := Executor{
		DB: db,
		Select: func(context.Context, uint64, string, int64) (routing.Candidate, error) {
			return routing.Candidate{ChannelID: merchantID + 10000, ConfigVersion: 1, PluginCode: "test", FeeBP: 0}, nil
		},
		Reserve: func(context.Context, Attempt) error { return nil },
		Pay: func(context.Context, Attempt) (contract.Result, error) {
			return contract.Result{Status: contract.Paying, PresentationType: "qr", Presentation: "test:refund"}, nil
		},
	}
	attempt, err := executor.Prepare(ctx, merchantID, created.OrderNo)
	if err != nil {
		t.Fatal("prepare payment", err)
	}
	if err = executor.Dispatch(ctx, created.OrderNo); err != nil {
		t.Fatal("dispatch payment", err)
	}
	if err = executor.RecordFact(ctx, VerifiedFact{
		PayNo:     attempt.PayNo,
		ChannelID: attempt.ChannelID,
		Amount:    amount,
		Currency:  "CNY",
		TradeNo:   "TRADE_" + merchantOrderNo,
		PaidAt:    time.Now().UTC().Truncate(time.Microsecond),
		Event:     domain.VerifiedSuccess,
	}); err != nil {
		t.Fatal("record payment success", err)
	}
	return created.OrderNo
}

func TestConcurrentRefundIdempotencyAndAmountReservation(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = "mpay_trade"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const merchantID = uint64(99961)
	const merchantOrderNo = "CI_REFUND_CONCURRENCY"
	orderNo := seedSucceededPaymentForRefund(t, db, merchantID, merchantOrderNo, 1000)
	svc := Service{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Concurrent retries with the same idempotency key must all return the
	// exact same refund rather than leaking duplicate-key errors.
	same := CreateRefundRequest{
		MerchantID:       merchantID,
		IdempotencyKey:   "ci_refund_same_key_123",
		MerchantOrderNo:  merchantOrderNo,
		MerchantRefundNo: "CI_REFUND_SAME",
		Amount:           100,
		Reason:           "concurrent idempotency",
	}
	const retryCount = 8
	var views [retryCount]RefundView
	var errs [retryCount]error
	var wg sync.WaitGroup
	for i := range views {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			views[i], errs[i] = svc.CreateRefund(ctx, same)
		}(i)
	}
	wg.Wait()
	for i, callErr := range errs {
		if callErr != nil {
			t.Fatalf("idempotent retry %d: %v", i, callErr)
		}
		if views[i].RefundNo == "" || views[i].RefundNo != views[0].RefundNo {
			t.Fatalf("idempotent retry %d returned different refund: %+v vs %+v", i, views[i], views[0])
		}
	}

	conflictingRetry := same
	conflictingRetry.Amount = 101
	if _, err = svc.CreateRefund(ctx, conflictingRetry); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("changed refund payload reused idempotency key: %v", err)
	}
	conflictingNumber := same
	conflictingNumber.IdempotencyKey = "ci_refund_other_key_123"
	if _, err = svc.CreateRefund(ctx, conflictingNumber); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("merchant refund number reused with another idempotency key: %v", err)
	}

	// Two concurrent 600-cent refunds cannot both reserve against the 900
	// cents remaining after the first 100-cent refund.
	requests := []CreateRefundRequest{
		{MerchantID: merchantID, IdempotencyKey: "ci_refund_cap_a_123", MerchantOrderNo: merchantOrderNo, MerchantRefundNo: "CI_REFUND_CAP_A", Amount: 600, Reason: "concurrent cap A"},
		{MerchantID: merchantID, IdempotencyKey: "ci_refund_cap_b_123", MerchantOrderNo: merchantOrderNo, MerchantRefundNo: "CI_REFUND_CAP_B", Amount: 600, Reason: "concurrent cap B"},
	}
	results := make([]RefundView, len(requests))
	callErrs := make([]error, len(requests))
	for i := range requests {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], callErrs[i] = svc.CreateRefund(ctx, requests[i])
		}(i)
	}
	wg.Wait()
	successes, rejected := 0, 0
	for i, callErr := range callErrs {
		if callErr == nil {
			successes++
			continue
		}
		if status.Code(callErr) == codes.FailedPrecondition {
			rejected++
			continue
		}
		t.Fatalf("unexpected refund result %d: %v", i, callErr)
	}
	if successes != 1 || rejected != 1 {
		t.Fatalf("concurrent amount reservation: successes=%d rejected=%d errors=%v", successes, rejected, callErrs)
	}

	// Exactly the remaining 300 cents may still be refunded; one more cent
	// must be rejected.
	remaining := CreateRefundRequest{
		MerchantID:       merchantID,
		IdempotencyKey:   "ci_refund_remaining_123",
		MerchantOrderNo:  merchantOrderNo,
		MerchantRefundNo: "CI_REFUND_REMAINING",
		Amount:           300,
		Reason:           "remaining balance",
	}
	if _, err = svc.CreateRefund(ctx, remaining); err != nil {
		t.Fatal("refund remaining amount", err)
	}
	over := remaining
	over.IdempotencyKey = "ci_refund_over_123"
	over.MerchantRefundNo = "CI_REFUND_OVER"
	over.Amount = 1
	if _, err = svc.CreateRefund(ctx, over); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("refund exceeding original amount accepted: %v", err)
	}

	var persisted int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM refund_order WHERE biz_no=? AND status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS','SUCCESS')", orderNo).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted != 3 {
		t.Fatalf("expected three reserved refunds (100 + 600 + 300), got %d", persisted)
	}
}
