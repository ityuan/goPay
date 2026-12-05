package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestLedgerAdjustmentPostingAndReversalMySQL(t *testing.T) {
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
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := Service{DB: db}
	suffix := fmt.Sprint(time.Now().UnixNano())
	addAccount := func(label string) uint64 {
		t.Helper()
		key := "test-adjustment:" + label + ":" + suffix
		res, e := db.ExecContext(ctx, "INSERT INTO ledger_account(account_key,account_type,currency,status) VALUES(?,'ASSET','CNY',1)", key)
		if e != nil {
			t.Fatal(e)
		}
		id, e := res.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
		return uint64(id)
	}
	a, b := addAccount("debit"), addAccount("credit")
	admin := []string{"ledger.adjustment.admin", "ledger.adjustment.account.equity", "ledger.adjustment.account.revenue", "ledger.adjustment.account.expense", "ledger.adjustment.approve.high_value"}
	call := func(action string, body map[string]any) (any, error) {
		body["actor_id"] = body["actor_id"]
		body["permissions"] = admin
		raw, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		return s.Handle(ctx, rpcwire.Command{Action: action, Body: raw})
	}
	lines := []map[string]any{
		{"account_id": a, "direction": "DEBIT", "amount": 1250, "currency": "CNY", "memo": "approved correction"},
		{"account_id": b, "direction": "CREDIT", "amount": 1250, "currency": "CNY", "memo": "approved correction"},
	}
	if _, err = call("ledger.adjustment.create", map[string]any{"actor_id": "maker_" + suffix, "request_key": "bad_" + suffix, "adjustment_type": "MANUAL_ADJUSTMENT", "currency": "CNY", "total_amount": 1250, "reason": "unbalanced test", "lines": []map[string]any{{"account_id": a, "direction": "DEBIT", "amount": 1250, "currency": "CNY"}, {"account_id": b, "direction": "CREDIT", "amount": 1249, "currency": "CNY"}}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("unbalanced request must be rejected: %v", err)
	}
	created, err := call("ledger.adjustment.create", map[string]any{"actor_id": "maker_" + suffix, "request_key": "manual_" + suffix, "adjustment_type": "MANUAL_ADJUSTMENT", "case_no": "CASE" + suffix, "currency": "CNY", "total_amount": 1250, "reason": "reconciliation correction", "lines": lines})
	if err != nil {
		t.Fatal("create", err)
	}
	no := created.(adjustmentView).AdjustmentNo
	submit, err := call("ledger.adjustment.submit", map[string]any{"actor_id": "maker_" + suffix, "adjustment_no": no, "request_key": "submit_" + suffix, "expected_version": uint64(1), "reason": "request independent review"})
	if err != nil {
		t.Fatal("submit", err)
	}
	if submit.(adjustmentView).Status != "PENDING_APPROVAL" {
		t.Fatal("unexpected submitted state", submit)
	}
	if _, err = call("ledger.adjustment.approve", map[string]any{"actor_id": "maker_" + suffix, "adjustment_no": no, "request_key": "self_" + suffix, "expected_version": uint64(2), "decision_note": "self approval"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("maker self approval must be denied: %v", err)
	}
	approved, err := call("ledger.adjustment.approve", map[string]any{"actor_id": "checker_" + suffix, "adjustment_no": no, "request_key": "approve_" + suffix, "expected_version": uint64(2), "decision_note": "reviewed and approved"})
	if err != nil {
		t.Fatal("approve", err)
	}
	if approved.(adjustmentView).Status != "APPROVED" {
		t.Fatal("unexpected approved state", approved)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := call("ledger.adjustment.post", map[string]any{"actor_id": "poster_" + suffix, "adjustment_no": no, "request_key": fmt.Sprintf("post_%s_%d", suffix, i), "expected_version": uint64(3)})
			results <- e
		}(i)
	}
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatalf("concurrent idempotent post: %v", e)
		}
	}
	var journalNo string
	if err = db.QueryRowContext(ctx, "SELECT journal_no FROM ledger_adjustment_request WHERE adjustment_no=?", no).Scan(&journalNo); err != nil || journalNo == "" {
		t.Fatal("posted journal missing", journalNo, err)
	}
	var journalCount int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_journal WHERE idempotency_key=?", "adjustment:"+no).Scan(&journalCount); err != nil || journalCount != 1 {
		t.Fatal("duplicate journal created", journalCount, err)
	}
	var debit, credit int64
	if err = db.QueryRowContext(ctx, "SELECT SUM(amount*(direction='DEBIT')),SUM(amount*(direction='CREDIT')) FROM ledger_entry WHERE journal_id=(SELECT id FROM ledger_journal WHERE journal_no=?)", journalNo).Scan(&debit, &credit); err != nil || debit != 1250 || credit != 1250 {
		t.Fatal("posted journal unbalanced", debit, credit, err)
	}
	var da, ca int64
	if err = db.QueryRowContext(ctx, "SELECT debit_total FROM ledger_account WHERE id=?", a).Scan(&da); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "SELECT credit_total FROM ledger_account WHERE id=?", b).Scan(&ca); err != nil {
		t.Fatal(err)
	}
	if da != 1250 || ca != 1250 {
		t.Fatal("account running totals inconsistent", da, ca)
	}

	// Create a real payment journal and verify a reversal is a complete line-by-line mirror.
	payment := PaymentPost{PayNo: "ADJP" + suffix, BizNo: "ADJB" + suffix, MerchantID: uint64(time.Now().UnixNano()%1000000000 + 1000000000), ChannelID: uint64(time.Now().UnixNano()%1000000000 + 2000000000), Amount: 9000, Currency: "CNY", FeeBP: 100, ProviderTradeNo: "ADJWX" + suffix, PaidAt: time.Now().UTC()}
	if _, err = s.postPayment(ctx, payment); err != nil {
		t.Fatal("seed payment journal", err)
	}
	var source string
	if err = db.QueryRowContext(ctx, "SELECT journal_no FROM ledger_journal WHERE pay_no=? AND event_type='payment.success'", payment.PayNo).Scan(&source); err != nil {
		t.Fatal(err)
	}
	reversal, err := call("ledger.adjustment.create", map[string]any{"actor_id": "reversal_maker_" + suffix, "request_key": "reverse_" + suffix, "adjustment_type": "JOURNAL_REVERSAL", "source_journal_no": source, "reason": "reverse provider duplicate"})
	if err != nil {
		t.Fatal("create reversal", err)
	}
	revNo := reversal.(adjustmentView).AdjustmentNo
	if _, err = call("ledger.adjustment.submit", map[string]any{"actor_id": "reversal_maker_" + suffix, "adjustment_no": revNo, "request_key": "rev_submit_" + suffix, "expected_version": uint64(1), "reason": "submit full reversal"}); err != nil {
		t.Fatal(err)
	}
	if _, err = call("ledger.adjustment.approve", map[string]any{"actor_id": "reversal_checker_" + suffix, "adjustment_no": revNo, "request_key": "rev_approve_" + suffix, "expected_version": uint64(2), "decision_note": "approve full reversal"}); err != nil {
		t.Fatal(err)
	}
	posted, err := call("ledger.adjustment.post", map[string]any{"actor_id": "reversal_poster_" + suffix, "adjustment_no": revNo, "request_key": "rev_post_" + suffix, "expected_version": uint64(3)})
	if err != nil {
		t.Fatal("post reversal", err)
	}
	reversalJournal := posted.(map[string]any)["journal_no"].(string)
	var sourceState string
	if err = db.QueryRowContext(ctx, "SELECT state FROM ledger_journal WHERE journal_no=?", source).Scan(&sourceState); err != nil || sourceState != "REVERSED" {
		t.Fatal("source journal not marked reversed", sourceState, err)
	}
	var mismatch int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
  SELECT se.account_id,se.direction,se.amount,se.currency
  FROM ledger_entry se JOIN ledger_journal sj ON sj.id=se.journal_id WHERE sj.journal_no=?
 ) src LEFT JOIN (
  SELECT re.account_id,IF(re.direction='DEBIT','CREDIT','DEBIT') AS direction,re.amount,re.currency
  FROM ledger_entry re JOIN ledger_journal rj ON rj.id=re.journal_id WHERE rj.journal_no=?
 ) rev ON rev.account_id=src.account_id AND rev.direction=src.direction AND rev.amount=src.amount AND rev.currency=src.currency
 WHERE rev.account_id IS NULL`, source, reversalJournal).Scan(&mismatch); err != nil || mismatch != 0 {
		t.Fatal("reversal is not a complete inverse", mismatch, err)
	}
	if _, err = call("ledger.adjustment.create", map[string]any{"actor_id": "second_maker_" + suffix, "request_key": "duplicate_reversal_" + suffix, "adjustment_type": "JOURNAL_REVERSAL", "source_journal_no": source, "reason": "duplicate attempt"}); err == nil {
		t.Fatal("duplicate source journal reversal accepted")
	}
}
