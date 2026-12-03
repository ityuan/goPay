package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func openOutboxTestDB(t *testing.T) *sql.DB {
	t.Helper()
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
	if err = db.Ping(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func outboxTestRPCClient(t *testing.T, handler rpcwire.Handler) rpcwire.Client {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0x5a
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := rpcwire.NewServer(key, handler)
	go func() { _ = server.Serve(listener) }()
	client, err := rpcwire.Dial(listener.Addr().String(), key)
	if err != nil {
		server.Stop()
		_ = listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		_ = client.Conn.Close()
	})
	return client
}

func seedOutboxEvent(t *testing.T, db *sql.DB, eventType string, event QuotaEvent, withOrder bool) string {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	event.PayNo = "P" + suffix
	event.OrderNo = "B" + suffix
	event.MerchantID = uint64(time.Now().UnixNano())
	event.ChannelID = event.MerchantID + 1
	event.Amount = 1200
	event.Currency = "CNY"
	event.PaidAt = time.Now().UTC().Truncate(time.Microsecond)
	if event.State == "" {
		event.State = "SUCCESS"
	}
	eventID := event.PayNo + ":" + event.State
	if withOrder {
		orderNo := "MERCHANT_" + suffix
		hash := sha256.Sum256([]byte(event.OrderNo))
		if _, err := db.Exec(`INSERT INTO biz_order
			(biz_no,merchant_id,merchant_order_no,amount,currency,status)
			VALUES(?,?,?,?,'CNY','SUCCESS')`,
			event.OrderNo, event.MerchantID, orderNo, event.Amount,
		); err != nil {
			t.Fatal("insert business order:", err)
		}
		if _, err := db.Exec(`INSERT INTO biz_order_request
			(biz_no,merchant_id,merchant_order_no,request_hash,payment_method,subject,notify_url,return_url,expires_at)
			VALUES(?,?,?,?, 'alipay','outbox integration','https://merchant.example/notify','',?)`,
			event.OrderNo, event.MerchantID, orderNo, hash[:], time.Now().Add(time.Hour),
		); err != nil {
			t.Fatal("insert business order request:", err)
		}
	}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO outbox_event(event_id,event_type,payload) VALUES(?,?,?)", eventID, eventType, string(raw)); err != nil {
		t.Fatal("insert outbox event:", err)
	}
	return eventID
}

func TestOutboxRetryDelay(t *testing.T) {
	cases := []struct {
		attempts int
		want     int
	}{{0, 30}, {1, 30}, {2, 60}, {3, 120}, {7, 1920}, {8, 3600}, {20, 3600}}
	for _, tc := range cases {
		if got := outboxRetryDelay(tc.attempts); got != tc.want {
			t.Fatalf("attempts %d: got %d seconds, want %d", tc.attempts, got, tc.want)
		}
	}
}

func TestOutboxDeliveryRetryAndDeadLetterRecovery(t *testing.T) {
	db := openOutboxTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var ledgerCalls atomic.Int32
	ledger := outboxTestRPCClient(t, func(_ context.Context, command rpcwire.Command) (any, error) {
		if command.Action != "ledger.post-payment" {
			return nil, status.Error(codes.InvalidArgument, "unexpected ledger action")
		}
		ledgerCalls.Add(1)
		return map[string]string{"status": "POSTED"}, nil
	})

	var executionCalls atomic.Int32
	var failFirst atomic.Bool
	failFirst.Store(true)
	execution := outboxTestRPCClient(t, func(_ context.Context, command rpcwire.Command) (any, error) {
		executionCalls.Add(1)
		switch command.Action {
		case "exec.confirm":
			if failFirst.CompareAndSwap(true, false) {
				return nil, status.Error(codes.Unavailable, "temporary channel outage")
			}
			return map[string]string{"status": "CONFIRMED"}, nil
		case "exec.release":
			return map[string]string{"status": "RELEASED"}, nil
		default:
			return nil, status.Error(codes.InvalidArgument, "unexpected execution action")
		}
	})
	rt := &Runtime{DB: db, Execution: execution, Ledger: ledger}

	confirmEvent := seedOutboxEvent(t, db, "quota.confirm", QuotaEvent{
		FeeBP: 100, TradeNo: "TRADE_OUTBOX_CONFIRM", State: "SUCCESS",
	}, true)
	workerErr := rt.workOutboxEvent(ctx, confirmEvent)
	if workerErr == nil {
		t.Fatal("expected transient execution failure")
	}
	if !strings.Contains(workerErr.Error(), "temporary channel outage") {
		var deadCode, deadMessage string
		deadErr := db.QueryRowContext(ctx, "SELECT error_code,error_message FROM outbox_dead_letter WHERE event_id=?", confirmEvent).Scan(&deadCode, &deadMessage)
		t.Fatalf("expected transient channel outage, got worker error %q; dead letter code=%q message=%q lookup=%v", workerErr, deadCode, deadMessage, deadErr)
	}
	var attempts int
	var nextAt time.Time
	if err := db.QueryRowContext(ctx, "SELECT attempts,next_at FROM outbox_retry WHERE event_id=?", confirmEvent).Scan(&attempts, &nextAt); err != nil {
		t.Fatal("retry state not persisted:", err)
	}
	if attempts != 1 || !nextAt.After(time.Now()) {
		t.Fatalf("unexpected retry state: attempts=%d next_at=%s", attempts, nextAt)
	}
	var lastError string
	if err := db.QueryRowContext(ctx, "SELECT last_error FROM outbox_retry_detail WHERE event_id=?", confirmEvent).Scan(&lastError); err != nil {
		t.Fatal("last error not persisted:", err)
	}
	if lastError == "" {
		t.Fatal("expected last delivery error")
	}

	if _, err := db.ExecContext(ctx, "UPDATE outbox_retry SET next_at=TIMESTAMPADD(SECOND,-1,UTC_TIMESTAMP(6)) WHERE event_id=?", confirmEvent); err != nil {
		t.Fatal(err)
	}
	if err := rt.workOutboxEvent(ctx, confirmEvent); err != nil {
		t.Fatal("retry outbox event:", err)
	}
	var published sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT published_at FROM outbox_event WHERE event_id=?", confirmEvent).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if !published.Valid {
		t.Fatal("outbox event was not marked published")
	}
	if _, err := rt.requeueOutboxDeadLetter(ctx, confirmEvent); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("published event was allowed to requeue: %v", err)
	}
	for _, table := range []string{"outbox_retry", "outbox_retry_detail"} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE event_id=?", confirmEvent).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s row should be cleared after successful delivery", table)
		}
	}
	var notifications int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM merchant_notify_delivery WHERE event_id=?", "B"+strings.TrimPrefix(strings.TrimSuffix(confirmEvent, ":SUCCESS"), "P")+":paid").Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if notifications != 1 {
		t.Fatalf("expected one merchant notification, got %d", notifications)
	}
	if ledgerCalls.Load() != 2 || executionCalls.Load() != 2 {
		t.Fatalf("unexpected RPC calls: ledger=%d execution=%d", ledgerCalls.Load(), executionCalls.Load())
	}
	if err := rt.workOutboxEvent(ctx, confirmEvent); err != nil {
		t.Fatal(err)
	}
	if ledgerCalls.Load() != 2 || executionCalls.Load() != 2 {
		t.Fatal("published event was delivered more than once")
	}

	poisonEvent := seedOutboxEvent(t, db, "quota.unsupported", QuotaEvent{State: "FAILED"}, false)
	if err := rt.workOutboxEvent(ctx, poisonEvent); err == nil {
		t.Fatal("expected unsupported event to be quarantined")
	}
	var errorCode string
	var deadAttempts int
	if err := db.QueryRowContext(ctx, "SELECT error_code,attempts FROM outbox_dead_letter WHERE event_id=?", poisonEvent).Scan(&errorCode, &deadAttempts); err != nil {
		t.Fatal("dead letter not persisted:", err)
	}
	if errorCode != "INVALID_EVENT" || deadAttempts != 1 {
		t.Fatalf("unexpected dead letter: code=%s attempts=%d", errorCode, deadAttempts)
	}
	deadLetters, err := rt.listOutboxDeadLetters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(deadLetters.([]outboxDeadLetter)) == 0 {
		t.Fatal("dead letter list is empty")
	}

	release := QuotaEvent{
		PayNo: strings.TrimSuffix(poisonEvent, ":FAILED"), ChannelID: 90001,
		OrderNo: "B" + fmt.Sprintf("%d", time.Now().UnixNano()), MerchantID: 90000,
		Amount: 100, Currency: "CNY", State: "FAILED",
	}
	releaseRaw, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE outbox_event SET event_type='quota.release',payload=? WHERE event_id=?", string(releaseRaw), poisonEvent); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.requeueOutboxDeadLetter(ctx, poisonEvent); err != nil {
		t.Fatal("requeue dead letter:", err)
	}
	if err = rt.workOutboxEvent(ctx, poisonEvent); err != nil {
		t.Fatal("process requeued event:", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT published_at FROM outbox_event WHERE event_id=?", poisonEvent).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if !published.Valid {
		t.Fatal("requeued event was not published")
	}
}
