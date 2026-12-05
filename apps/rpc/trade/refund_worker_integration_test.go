package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/apps/rpc/ledger"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func openRefundWorkerLedgerDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = "mpay_ledger"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Ping(); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestRefundRetryDelay(t *testing.T) {
	cases := []struct {
		attempts int
		want     int
	}{
		{0, 30},
		{1, 30},
		{2, 60},
		{3, 120},
		{4, 240},
		{7, 1920},
		{8, 3600},
		{20, 3600},
	}
	for _, tc := range cases {
		if got := refundRetryDelaySeconds(tc.attempts); got != tc.want {
			t.Fatalf("attempts=%d: got %d seconds, want %d", tc.attempts, got, tc.want)
		}
	}
}

func TestRefundWorkerLedgerRetryIsIdempotent(t *testing.T) {
	tradeDB := openOutboxTestDB(t)
	ledgerDB := openRefundWorkerLedgerDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	merchantID := uint64(time.Now().UnixNano()%1_000_000_000 + 2_000_000_000)
	merchantOrderNo := "CI_REFUND_WORKER_" + suffix
	bizNo := seedSucceededPaymentForRefund(t, tradeDB, merchantID, merchantOrderNo, 1000)

	refund, err := (Service{DB: tradeDB}).CreateRefund(ctx, CreateRefundRequest{
		MerchantID:       merchantID,
		IdempotencyKey:   "ci_refund_worker_" + suffix,
		MerchantOrderNo:  merchantOrderNo,
		MerchantRefundNo: "CI_REFUND_WORKER_" + suffix,
		Amount:           400,
		Reason:           "refund worker recovery integration",
	})
	if err != nil {
		t.Fatal("create refund", err)
	}

	var payNo, currency, providerTradeNo string
	var channelID uint64
	var amount int64
	var feeBP int
	var paidAt time.Time
	if err = tradeDB.QueryRowContext(ctx, `SELECT p.pay_no,p.channel_id,p.amount,p.currency,
		p.channel_trade_no,p.fee_bp,t.paid_at
		FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no
		WHERE p.biz_no=?`, bizNo,
	).Scan(&payNo, &channelID, &amount, &currency, &providerTradeNo, &feeBP, &paidAt); err != nil {
		t.Fatal("load original payment", err)
	}

	ledgerService := ledger.Service{DB: ledgerDB}
	paymentRaw, err := json.Marshal(ledger.PaymentPost{
		PayNo: payNo, BizNo: bizNo, MerchantID: merchantID, ChannelID: channelID,
		Amount: amount, Currency: currency, FeeBP: feeBP,
		ProviderTradeNo: providerTradeNo, PaidAt: paidAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ledgerService.Handle(ctx, rpcwire.Command{Action: "ledger.post-payment", Body: paymentRaw}); err != nil {
		t.Fatal("post original payment to ledger", err)
	}

	providerRefundNo := "PR_" + suffix
	providerSuccessAt := time.Now().UTC().Truncate(time.Microsecond)
	var createCalls, queryCalls atomic.Int32
	execution := outboxTestRPCClient(t, func(_ context.Context, command rpcwire.Command) (any, error) {
		if command.Action != "exec.refund.create" && command.Action != "exec.refund.query" {
			return nil, status.Error(codes.InvalidArgument, "unexpected execution action")
		}
		var request struct {
			RefundNo string `json:"refund_no"`
			Amount   int64  `json:"amount"`
		}
		if err := json.Unmarshal(command.Body, &request); err != nil {
			return nil, err
		}
		if command.Action == "exec.refund.create" {
			createCalls.Add(1)
		} else {
			queryCalls.Add(1)
		}
		return contract.RefundResult{
			Status: contract.RefundSuccess, RefundNo: request.RefundNo,
			ProviderRefundNo: providerRefundNo, Amount: request.Amount,
			Currency: "CNY", SuccessAt: providerSuccessAt,
		}, nil
	})

	var ledgerCalls atomic.Int32
	ledgerClient := outboxTestRPCClient(t, func(callCtx context.Context, command rpcwire.Command) (any, error) {
		if command.Action != "ledger.post-refund" {
			return nil, status.Error(codes.InvalidArgument, "unexpected ledger action")
		}
		call := ledgerCalls.Add(1)
		if call == 1 {
			return nil, status.Error(codes.Unavailable, "ledger temporarily unavailable")
		}
		result, postErr := ledgerService.Handle(callCtx, command)
		if postErr != nil {
			return nil, postErr
		}
		if call == 2 {
			// Simulate the classic uncertain outcome: Ledger committed the
			// journal, but the RPC response was lost before Trade received it.
			return nil, status.Error(codes.Unavailable, "ledger response lost after commit")
		}
		return result, nil
	})

	rt := &Runtime{DB: tradeDB, Execution: execution, Ledger: ledgerClient}
	if err = rt.workRefundEvent(ctx, refund.RefundNo); err == nil ||
		!strings.Contains(err.Error(), "ledger temporarily unavailable") {
		t.Fatalf("expected first Ledger outage, got %v", err)
	}
	assertRefundWorkerState(t, ctx, tradeDB, refund.RefundNo, "PROVIDER_SUCCESS", 1, "")
	var firstError string
	if err = tradeDB.QueryRowContext(ctx, "SELECT last_error FROM refund_order WHERE refund_no=?", refund.RefundNo).Scan(&firstError); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(firstError, "ledger temporarily unavailable") {
		t.Fatalf("refund retry error was not persisted: %q", firstError)
	}
	makeRefundDue(t, ctx, tradeDB, refund.RefundNo)

	if err = rt.workRefundEvent(ctx, refund.RefundNo); err == nil ||
		!strings.Contains(err.Error(), "ledger response lost after commit") {
		t.Fatalf("expected lost Ledger response after commit, got %v", err)
	}
	assertRefundWorkerState(t, ctx, tradeDB, refund.RefundNo, "PROVIDER_SUCCESS", 2, "")
	var ledgerRefunds int
	if err = ledgerDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_refund WHERE refund_no=?", refund.RefundNo).Scan(&ledgerRefunds); err != nil {
		t.Fatal(err)
	}
	if ledgerRefunds != 1 {
		t.Fatalf("Ledger refund should be posted exactly once, got %d", ledgerRefunds)
	}
	makeRefundDue(t, ctx, tradeDB, refund.RefundNo)

	if err = rt.workRefundEvent(ctx, refund.RefundNo); err != nil {
		t.Fatal("recover refund after lost Ledger response", err)
	}
	assertRefundWorkerState(t, ctx, tradeDB, refund.RefundNo, "SUCCESS", 3, "")

	if createCalls.Load() != 1 || queryCalls.Load() != 0 || ledgerCalls.Load() != 3 {
		t.Fatalf("unexpected calls: provider create=%d query=%d ledger=%d",
			createCalls.Load(), queryCalls.Load(), ledgerCalls.Load())
	}

	var notificationCount int
	if err = tradeDB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM merchant_notify_delivery WHERE event_id=?",
		refund.RefundNo+":refunded",
	).Scan(&notificationCount); err != nil {
		t.Fatal(err)
	}
	if notificationCount != 1 {
		t.Fatalf("expected one merchant refund notification, got %d", notificationCount)
	}

	if err = ledgerDB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM ledger_refund WHERE refund_no=? AND status='SUCCESS'",
		refund.RefundNo,
	).Scan(&ledgerRefunds); err != nil {
		t.Fatal(err)
	}
	if ledgerRefunds != 1 {
		t.Fatalf("expected one successful ledger refund, got %d", ledgerRefunds)
	}
	var debits, credits int64
	if err = ledgerDB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(e.amount*(e.direction='DEBIT')),0),
		COALESCE(SUM(e.amount*(e.direction='CREDIT')),0)
		FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id
		WHERE j.idempotency_key=?`, "refund:"+refund.RefundNo,
	).Scan(&debits, &credits); err != nil {
		t.Fatal(err)
	}
	if debits != refund.Amount || credits != refund.Amount {
		t.Fatalf("refund journal is not balanced: debit=%d credit=%d expected=%d", debits, credits, refund.Amount)
	}
}

func TestRefundRetryPersistsAfterCancellationAndFencesStaleLease(t *testing.T) {
	db := openOutboxTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	merchantID := uint64(time.Now().UnixNano()%1_000_000_000 + 3_000_000_000)
	merchantOrderNo := "CI_REFUND_LEASE_" + suffix
	seedSucceededPaymentForRefund(t, db, merchantID, merchantOrderNo, 1000)
	refund, err := (Service{DB: db}).CreateRefund(ctx, CreateRefundRequest{
		MerchantID:       merchantID,
		IdempotencyKey:   "ci_refund_lease_" + suffix,
		MerchantOrderNo:  merchantOrderNo,
		MerchantRefundNo: "CI_REFUND_LEASE_" + suffix,
		Amount:           100,
		Reason:           "lease fencing integration",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = db.ExecContext(ctx, `UPDATE refund_order
		SET attempts=1,lease_token='current-worker',next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6))
		WHERE refund_no=?`, refund.RefundNo); err != nil {
		t.Fatal(err)
	}

	cancelled, cancelWorker := context.WithCancel(ctx)
	cancelWorker()
	cause := errors.New("worker context cancelled during provider request")
	rt := &Runtime{DB: db}
	if err = rt.retryRefund(cancelled, refund.RefundNo, "current-worker", "UNKNOWN", cause); !errors.Is(err, cause) {
		t.Fatalf("detached retry persistence returned %v, want original cause", err)
	}
	assertRefundWorkerState(t, ctx, db, refund.RefundNo, "UNKNOWN", 1, "")

	if _, err = db.ExecContext(ctx, `UPDATE refund_order
		SET lease_token='newer-worker',next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6))
		WHERE refund_no=?`, refund.RefundNo); err != nil {
		t.Fatal(err)
	}
	if err = rt.retryRefund(ctx, refund.RefundNo, "current-worker", "PROCESSING", errors.New("stale worker")); !errors.Is(err, errRefundLeaseLost) {
		t.Fatalf("stale worker was not fenced: %v", err)
	}
	var state, leaseToken string
	if err = db.QueryRowContext(ctx, "SELECT status,lease_token FROM refund_order WHERE refund_no=?", refund.RefundNo).Scan(&state, &leaseToken); err != nil {
		t.Fatal(err)
	}
	if state != "UNKNOWN" || leaseToken != "newer-worker" {
		t.Fatalf("stale worker changed newer lease: state=%s token=%s", state, leaseToken)
	}
}

func makeRefundDue(t *testing.T, ctx context.Context, db *sql.DB, refundNo string) {
	t.Helper()
	if _, err := db.ExecContext(ctx,
		"UPDATE refund_order SET next_at=TIMESTAMPADD(SECOND,-1,UTC_TIMESTAMP(6)) WHERE refund_no=?",
		refundNo,
	); err != nil {
		t.Fatal(err)
	}
}

func assertRefundWorkerState(t *testing.T, ctx context.Context, db *sql.DB, refundNo, wantState string, wantAttempts int, wantLease string) {
	t.Helper()
	var state, leaseToken string
	var attempts int
	var lastError string
	if err := db.QueryRowContext(ctx,
		"SELECT status,attempts,lease_token,last_error FROM refund_order WHERE refund_no=?",
		refundNo,
	).Scan(&state, &attempts, &leaseToken, &lastError); err != nil {
		t.Fatal(err)
	}
	if state != wantState || attempts != wantAttempts || leaseToken != wantLease {
		t.Fatalf("refund state mismatch: state=%s attempts=%d lease=%q; want state=%s attempts=%d lease=%q",
			state, attempts, leaseToken, wantState, wantAttempts, wantLease)
	}
}
