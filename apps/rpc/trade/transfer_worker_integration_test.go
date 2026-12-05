package trade

import (
	"context"
	"database/sql"
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func transferWorkerTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	name := "ci_transfer_worker_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err = root.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Exec("DROP DATABASE " + name) })
	for _, table := range []string{"trade_transfer_request", "trade_transfer_event"} {
		if _, err = root.Exec("CREATE TABLE " + name + "." + table + " LIKE mpay_trade." + table); err != nil {
			t.Fatal(err)
		}
	}
	dbCfg := cfg.Clone()
	dbCfg.DBName = name
	dbCfg.ParseTime = true
	dbCfg.Loc = time.UTC
	db, err := sql.Open("mysql", dbCfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertTransferWorkerFixture(t *testing.T, db *sql.DB, transferNo, state string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO trade_transfer_request (
		transfer_no,merchant_id,merchant_transfer_no,request_hash,beneficiary_ref,
		beneficiary_id,beneficiary_version,channel_id,provider_code,account_type,
		account_mask,account_name_mask,amount,currency,reason,requester,state,version,
		payout_batch_no,provider_ref,provider_state,provider_package,verification_status,
		last_error,next_at,attempts,lease_token
	) VALUES (?,77,?,REPEAT(CHAR(1),32),'BENEFICIARY_1',88,1,99,'alipay',
		'ALIPAY_LOGONID','***1234','张*',1234,'CNY','integration test','merchant_77',
		?,3,NULL,'','',NULL,'UNVERIFIED','',UTC_TIMESTAMP(6)-INTERVAL 1 SECOND,0,'')`,
		transferNo, "MERCHANT_"+transferNo, state)
	if err != nil {
		t.Fatal(err)
	}
	var eligible int
	if err = db.QueryRow("SELECT COUNT(*) FROM trade_transfer_request WHERE transfer_no=? AND state IN ('REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN') AND beneficiary_id IS NOT NULL AND next_at<=UTC_TIMESTAMP(6)", transferNo).Scan(&eligible); err != nil {
		t.Fatal(err)
	}
	if eligible != 1 {
		t.Fatalf("worker fixture is not eligible: transfer=%s state=%s eligible=%d", transferNo, state, eligible)
	}
}

func startTransferWorkerRPC(t *testing.T, handler rpcwire.Handler) rpcwire.Client {
	t.Helper()
	key := []byte("0123456789abcdef0123456789abcdef")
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
	t.Cleanup(func() { server.Stop(); _ = client.Conn.Close(); _ = listener.Close() })
	return client
}

func TestTransferWorkerQueriesOriginalTransferAndConfirmsLedgerOnce(t *testing.T) {
	db := transferWorkerTestDB(t)
	transferNo := "T_WORKER_SUCCESS_001"
	insertTransferWorkerFixture(t, db, transferNo, "EXECUTING")
	if _, err := db.Exec("UPDATE trade_transfer_request SET lease_token='expired-worker-lease' WHERE transfer_no=?", transferNo); err != nil {
		t.Fatal(err)
	}
	var queryCalls, confirmCalls atomic.Int32
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "transfer.query" {
			t.Fatalf("unexpected execution action %q", c.Action)
		}
		queryCalls.Add(1)
		return contract.TransferResult{
			TransferNo: transferNo, ProviderTransferNo: "ALI_ORDER_001",
			Status: contract.TransferSuccess, ProviderState: "SUCCESS",
			SuccessAt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC),
		}, nil
	})
	ledger := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "ledger.merchant-payout.confirm" {
			t.Fatalf("unexpected ledger action %q", c.Action)
		}
		confirmCalls.Add(1)
		return map[string]string{"status": "PAID"}, nil
	})
	rt := &Runtime{DB: db, Execution: execution, Ledger: ledger}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatal(err)
	}
	// Terminal success is not eligible for another worker claim.
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatal(err)
	}
	var state, providerRef, lease string
	var attempts, events int
	if err := db.QueryRowContext(ctx, "SELECT state,provider_ref,lease_token,attempts FROM trade_transfer_request WHERE transfer_no=?", transferNo).Scan(&state, &providerRef, &lease, &attempts); err != nil {
		t.Fatal(err)
	}
	if state != "SUCCESS" || providerRef != "ALI_ORDER_001" || lease != "" || attempts != 1 {
		t.Fatalf("unexpected persisted transfer state: state=%s ref=%s lease=%q attempts=%d", state, providerRef, lease, attempts)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM trade_transfer_event WHERE transfer_no=?", transferNo).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if queryCalls.Load() != 1 || confirmCalls.Load() != 1 || events != 1 {
		t.Fatalf("query=%d ledger_confirm=%d events=%d", queryCalls.Load(), confirmCalls.Load(), events)
	}
}

func TestTransferWorkerTimeoutSchedulesQueryRetryWithoutNewDispatch(t *testing.T) {
	db := transferWorkerTestDB(t)
	transferNo := "T_WORKER_TIMEOUT_001"
	insertTransferWorkerFixture(t, db, transferNo, "UNKNOWN")
	var queryCalls atomic.Int32
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "transfer.query" {
			t.Fatalf("worker must query original transfer, got %q", c.Action)
		}
		queryCalls.Add(1)
		return nil, status.Error(codes.Unavailable, "simulated provider timeout")
	})
	rt := &Runtime{DB: db, Execution: execution}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatalf("durable retry scheduling should succeed: %v", err)
	}
	var state, lease string
	var attempts int
	var nextAt time.Time
	if err := db.QueryRowContext(ctx, "SELECT state,lease_token,attempts,next_at FROM trade_transfer_request WHERE transfer_no=?", transferNo).Scan(&state, &lease, &attempts, &nextAt); err != nil {
		t.Fatal(err)
	}
	if state != "UNKNOWN" || lease != "" || attempts != 1 || !nextAt.After(time.Now().UTC()) {
		t.Fatalf("retry not durably scheduled: state=%s lease=%q attempts=%d next_at=%s", state, lease, attempts, nextAt)
	}
	// Immediate re-entry cannot steal the future retry; when due, the same
	// transfer number is queried again (never a new transfer.create).
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatal(err)
	}
	if queryCalls.Load() != 1 {
		t.Fatalf("immediate re-entry must not query before next_at: %d", queryCalls.Load())
	}
	if _, err := db.ExecContext(ctx, "UPDATE trade_transfer_request SET next_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE transfer_no=?", transferNo); err != nil {
		t.Fatal(err)
	}
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatalf("second durable retry scheduling should succeed: %v", err)
	}
	if queryCalls.Load() != 2 {
		t.Fatalf("expected original transfer queried twice, got %d", queryCalls.Load())
	}
}

func TestTransferWorkerRejectsIncompleteProviderSuccessEvidence(t *testing.T) {
	db := transferWorkerTestDB(t)
	transferNo := "T_WORKER_EVIDENCE_001"
	insertTransferWorkerFixture(t, db, transferNo, "EXECUTING")
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		return contract.TransferResult{TransferNo: transferNo, Status: contract.TransferSuccess, ProviderState: "SUCCESS"}, nil
	})
	rt := &Runtime{DB: db, Execution: execution}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, transferNo); err != nil {
		t.Fatalf("incomplete provider success should be safely rescheduled: %v", err)
	}
	var attempts int
	if err := db.QueryRowContext(ctx, "SELECT attempts FROM trade_transfer_request WHERE transfer_no=?", transferNo).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatalf("incomplete success fixture was not claimed: attempts=%d", attempts)
	}
	var state, lease string
	if err := db.QueryRowContext(ctx, "SELECT state,lease_token FROM trade_transfer_request WHERE transfer_no=?", transferNo).Scan(&state, &lease); err != nil {
		t.Fatal(err)
	}
	if state != "UNKNOWN" || lease != "" {
		t.Fatalf("incomplete success evidence must remain queryable: state=%s lease=%q", state, lease)
	}
}

func TestTransferKillSwitchStopsNewDispatchButContinuesInFlightReconciliation(t *testing.T) {
	t.Run("reviewed transfer is not dispatched", func(t *testing.T) {
		db := transferWorkerTestDB(t)
		no := "T_WORKER_KILLSWITCH_NEW"
		insertTransferWorkerFixture(t, db, no, "REVIEWED_WAITING_EXECUTOR")
		system := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
			if c.Action != "config.list" {
				t.Fatalf("unexpected system action %q", c.Action)
			}
			return []map[string]any{{"key": "transfer.enabled", "value": false}}, nil
		})
		rt := &Runtime{DB: db, System: system}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := rt.workTransfer(ctx); err != nil {
			t.Fatal(err)
		}
		var state, lease string
		var attempts int
		if err := db.QueryRowContext(ctx, "SELECT state,lease_token,attempts FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state, &lease, &attempts); err != nil {
			t.Fatal(err)
		}
		if state != "REVIEWED_WAITING_EXECUTOR" || lease != "" || attempts != 0 {
			t.Fatalf("disabled dispatch claimed new transfer: state=%s lease=%q attempts=%d", state, lease, attempts)
		}
	})
	t.Run("in-flight transfer is queried and ledger-confirmed", func(t *testing.T) {
		db := transferWorkerTestDB(t)
		no := "T_WORKER_KILLSWITCH_INFLIGHT"
		insertTransferWorkerFixture(t, db, no, "EXECUTING")
		system := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
			if c.Action != "config.list" {
				t.Fatalf("unexpected system action %q", c.Action)
			}
			return []map[string]any{{"key": "transfer.enabled", "value": false}}, nil
		})
		var queries, confirms atomic.Int32
		execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
			if c.Action != "transfer.query" {
				t.Fatalf("expected query of original transfer, got %q", c.Action)
			}
			queries.Add(1)
			return contract.TransferResult{TransferNo: no, ProviderTransferNo: "WX_KILL_SWITCH_001", Status: contract.TransferSuccess, ProviderState: "SUCCESS", SuccessAt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}, nil
		})
		ledger := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
			if c.Action != "ledger.merchant-payout.confirm" {
				t.Fatalf("expected Ledger confirm, got %q", c.Action)
			}
			confirms.Add(1)
			return map[string]string{"status": "PAID"}, nil
		})
		rt := &Runtime{DB: db, System: system, Execution: execution, Ledger: ledger}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := rt.workTransfer(ctx); err != nil {
			t.Fatal(err)
		}
		var state string
		if err := db.QueryRowContext(ctx, "SELECT state FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state != "SUCCESS" || queries.Load() != 1 || confirms.Load() != 1 {
			t.Fatalf("in-flight reconciliation stalled: state=%s queries=%d confirms=%d", state, queries.Load(), confirms.Load())
		}
	})
}

func TestTransferWorkerFailureReleasesLedgerHoldExactlyOnce(t *testing.T) {
	db := transferWorkerTestDB(t)
	no := "T_WORKER_FAIL_001"
	insertTransferWorkerFixture(t, db, no, "EXECUTING")
	var failCalls atomic.Int32
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "transfer.query" {
			t.Fatalf("expected provider query, got %q", c.Action)
		}
		return contract.TransferResult{TransferNo: no, Status: contract.TransferFailed, ProviderState: "FAIL", FailureReason: "recipient rejected"}, nil
	})
	ledger := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "ledger.merchant-payout.fail" {
			t.Fatalf("expected payout release, got %q", c.Action)
		}
		failCalls.Add(1)
		return map[string]string{"status": "FAILED"}, nil
	})
	rt := &Runtime{DB: db, Execution: execution, Ledger: ledger}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, no); err != nil {
		t.Fatal(err)
	}
	var state, lease string
	if err := db.QueryRowContext(ctx, "SELECT state,lease_token FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state, &lease); err != nil {
		t.Fatal(err)
	}
	if state != "FAILED" || lease != "" || failCalls.Load() != 1 {
		t.Fatalf("provider failure did not release hold once: state=%s lease=%q releases=%d", state, lease, failCalls.Load())
	}
}

func TestTransferWorkerWaitUserConfirmThenSuccess(t *testing.T) {
	db := transferWorkerTestDB(t)
	no := "T_WORKER_CONFIRM_001"
	insertTransferWorkerFixture(t, db, no, "EXECUTING")
	var queryCalls, confirmCalls atomic.Int32
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "transfer.query" {
			t.Fatalf("expected provider query, got %q", c.Action)
		}
		if queryCalls.Add(1) == 1 {
			return contract.TransferResult{TransferNo: no, Status: contract.TransferWaitUserConfirm, ProviderState: "WAIT_USER_CONFIRM", PackageInfo: "confirm-package-token"}, nil
		}
		return contract.TransferResult{TransferNo: no, ProviderTransferNo: "WX_CONFIRM_001", Status: contract.TransferSuccess, ProviderState: "SUCCESS", SuccessAt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}, nil
	})
	ledger := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "ledger.merchant-payout.confirm" {
			t.Fatalf("expected Ledger confirm, got %q", c.Action)
		}
		confirmCalls.Add(1)
		return map[string]string{"status": "PAID"}, nil
	})
	rt := &Runtime{DB: db, Execution: execution, Ledger: ledger}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, no); err != nil {
		t.Fatal(err)
	}
	var state, pkg string
	if err := db.QueryRowContext(ctx, "SELECT state,provider_package FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state, &pkg); err != nil {
		t.Fatal(err)
	}
	if state != "WAIT_USER_CONFIRM" || pkg != "confirm-package-token" {
		t.Fatalf("user confirmation state not persisted: state=%s package=%q", state, pkg)
	}
	if _, err := db.ExecContext(ctx, "UPDATE trade_transfer_request SET next_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE transfer_no=?", no); err != nil {
		t.Fatal(err)
	}
	if err := rt.workTransferEvent(ctx, no); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT state FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "SUCCESS" || queryCalls.Load() != 2 || confirmCalls.Load() != 1 {
		t.Fatalf("confirmation did not settle exactly once: state=%s queries=%d confirms=%d", state, queryCalls.Load(), confirmCalls.Load())
	}
}

func TestTransferWorkerRecoversUnknownAfterProviderQueryBecomesAvailable(t *testing.T) {
	db := transferWorkerTestDB(t)
	no := "T_WORKER_UNKNOWN_RECOVER_001"
	insertTransferWorkerFixture(t, db, no, "UNKNOWN")
	var queryCalls, confirmCalls atomic.Int32
	execution := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "transfer.query" {
			t.Fatalf("UNKNOWN recovery must query original transfer, got %q", c.Action)
		}
		if queryCalls.Add(1) == 1 {
			return nil, status.Error(codes.Unavailable, "temporary provider query outage")
		}
		return contract.TransferResult{TransferNo: no, ProviderTransferNo: "ALI_RECOVER_001", Status: contract.TransferSuccess, ProviderState: "SUCCESS", SuccessAt: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}, nil
	})
	ledger := startTransferWorkerRPC(t, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "ledger.merchant-payout.confirm" {
			t.Fatalf("expected Ledger confirm after verified recovery, got %q", c.Action)
		}
		confirmCalls.Add(1)
		return map[string]string{"status": "PAID"}, nil
	})
	rt := &Runtime{DB: db, Execution: execution, Ledger: ledger}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.workTransferEvent(ctx, no); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := db.QueryRowContext(ctx, "SELECT state FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "UNKNOWN" || queryCalls.Load() != 1 || confirmCalls.Load() != 0 {
		t.Fatalf("temporary provider outage must remain UNKNOWN: state=%s queries=%d confirms=%d", state, queryCalls.Load(), confirmCalls.Load())
	}
	if _, err := db.ExecContext(ctx, "UPDATE trade_transfer_request SET next_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE transfer_no=?", no); err != nil {
		t.Fatal(err)
	}
	if err := rt.workTransferEvent(ctx, no); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT state FROM trade_transfer_request WHERE transfer_no=?", no).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "SUCCESS" || queryCalls.Load() != 2 || confirmCalls.Load() != 1 {
		t.Fatalf("UNKNOWN recovery failed: state=%s queries=%d confirms=%d", state, queryCalls.Load(), confirmCalls.Load())
	}
}
