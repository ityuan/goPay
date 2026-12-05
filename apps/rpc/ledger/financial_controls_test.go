package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFinancialControlsAndPostingFaultInjectionMySQL(t *testing.T) {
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
	var oldThreshold uint64
	if err = db.QueryRowContext(ctx, "SELECT high_value_threshold FROM ledger_adjustment_control_policy WHERE id=1").Scan(&oldThreshold); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), "UPDATE ledger_adjustment_control_policy SET high_value_threshold=? WHERE id=1", oldThreshold)
	if _, err = db.ExecContext(ctx, "UPDATE ledger_adjustment_control_policy SET high_value_threshold=1 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	addAccount := func(label, kind, currency string) uint64 {
		t.Helper()
		res, e := db.ExecContext(ctx, "INSERT INTO ledger_account(account_key,account_type,currency,status) VALUES(?,?,?,1)", "financial-control:"+label+":"+suffix, kind, currency)
		if e != nil {
			t.Fatal(e)
		}
		id, e := res.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
		return uint64(id)
	}
	debitAccount := addAccount("asset", "ASSET", "CNY")
	creditAccount := addAccount("revenue", "REVENUE", "CNY")
	_ = addAccount("snapshot-usd", "ASSET", "USD")
	call := func(action, actor string, permissions []string, body map[string]any) (any, error) {
		body["actor_id"] = actor
		body["permissions"] = permissions
		raw, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		return s.Handle(ctx, rpcwire.Command{Action: action, Body: raw})
	}
	makerPerms := []string{"ledger.adjustment.admin", "ledger.adjustment.account.revenue"}
	lines := []map[string]any{
		{"account_id": debitAccount, "direction": "DEBIT", "amount": 100, "currency": "CNY", "memo": "fault injection debit"},
		{"account_id": creditAccount, "direction": "CREDIT", "amount": 100, "currency": "CNY", "memo": "fault injection credit"},
	}
	base := map[string]any{"request_key": "create_" + suffix, "adjustment_type": "MANUAL_ADJUSTMENT", "currency": "CNY", "total_amount": 100, "reason": "financial controls fault injection", "lines": lines}
	if _, err = call("ledger.adjustment.create", "maker_"+suffix, []string{"ledger.adjustment.admin"}, cloneMap(base)); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("revenue account policy must deny unauthorized maker: %v", err)
	}
	created, err := call("ledger.adjustment.create", "maker_"+suffix, makerPerms, cloneMap(base))
	if err != nil {
		t.Fatal("create", err)
	}
	no := created.(adjustmentView).AdjustmentNo
	if _, err = call("ledger.adjustment.submit", "maker_"+suffix, makerPerms, map[string]any{"adjustment_no": no, "request_key": "submit_" + suffix, "expected_version": uint64(1), "reason": "submit for elevated review"}); err != nil {
		t.Fatal("submit", err)
	}
	if _, err = call("ledger.adjustment.approve", "checker_"+suffix, []string{"ledger.adjustment.admin"}, map[string]any{"adjustment_no": no, "request_key": "low_approve_" + suffix, "expected_version": uint64(2), "decision_note": "not elevated"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("high-value approval must require elevated permission: %v", err)
	}
	approvePerms := []string{"ledger.adjustment.admin", "ledger.adjustment.approve.high_value"}
	approved, err := call("ledger.adjustment.approve", "checker_"+suffix, approvePerms, map[string]any{"adjustment_no": no, "request_key": "approve_" + suffix, "expected_version": uint64(2), "decision_note": "high value review complete"})
	if err != nil {
		t.Fatal("elevated approval", err)
	}
	if approved.(adjustmentView).Status != "APPROVED" {
		t.Fatalf("unexpected approval state: %#v", approved)
	}
	trigger := "gopay_fail_entry_" + suffix
	if _, err = db.ExecContext(ctx, "CREATE TRIGGER "+trigger+" BEFORE INSERT ON ledger_entry FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='injected ledger entry failure'"); err != nil {
		t.Fatal("create fault trigger", err)
	}
	_, postErr := call("ledger.adjustment.post", "poster_"+suffix, makerPerms, map[string]any{"adjustment_no": no, "request_key": "post_fault_" + suffix, "expected_version": uint64(3)})
	if postErr == nil {
		t.Fatal("injected entry failure should abort posting")
	}
	if _, err = db.ExecContext(ctx, "DROP TRIGGER "+trigger); err != nil {
		t.Fatal("drop fault trigger", err)
	}
	var state, journal string
	if err = db.QueryRowContext(ctx, "SELECT status,journal_no FROM ledger_adjustment_request WHERE adjustment_no=?", no).Scan(&state, &journal); err != nil {
		t.Fatal(err)
	}
	if state != "APPROVED" || journal != "" {
		t.Fatalf("partial posting escaped rollback: status=%s journal=%s", state, journal)
	}
	posted, err := call("ledger.adjustment.post", "poster_"+suffix, makerPerms, map[string]any{"adjustment_no": no, "request_key": "post_ok_" + suffix, "expected_version": uint64(3)})
	if err != nil {
		t.Fatal("retry posting after injected rollback", err)
	}
	journal = posted.(map[string]any)["journal_no"].(string)
	retry, err := call("ledger.adjustment.post", "poster_"+suffix, makerPerms, map[string]any{"adjustment_no": no, "request_key": "post_ok_" + suffix, "expected_version": uint64(3)})
	if err != nil {
		t.Fatal("retry after simulated lost response", err)
	}
	if retry.(map[string]any)["journal_no"] != journal {
		t.Fatal("lost-response retry returned a different journal")
	}
	overflowDebit := addAccount("overflow-debit", "ASSET", "CNY")
	overflowCredit := addAccount("overflow-credit", "LIABILITY", "CNY")
	if _, err = db.ExecContext(ctx, "UPDATE ledger_account SET debit_total=? WHERE id=?", int64(math.MaxInt64-5), overflowDebit); err != nil {
		t.Fatal(err)
	}
	overflowLines := []map[string]any{
		{"account_id": overflowDebit, "direction": "DEBIT", "amount": 10, "currency": "CNY", "memo": "overflow test"},
		{"account_id": overflowCredit, "direction": "CREDIT", "amount": 10, "currency": "CNY", "memo": "overflow test"},
	}
	overflowDraft, err := call("ledger.adjustment.create", "overflow_maker_"+suffix, makerPerms, map[string]any{"request_key": "overflow_create_" + suffix, "adjustment_type": "MANUAL_ADJUSTMENT", "currency": "CNY", "total_amount": 10, "reason": "account total overflow injection", "lines": overflowLines})
	if err != nil {
		t.Fatal("create overflow adjustment", err)
	}
	overflowNo := overflowDraft.(adjustmentView).AdjustmentNo
	if _, err = call("ledger.adjustment.submit", "overflow_maker_"+suffix, makerPerms, map[string]any{"adjustment_no": overflowNo, "request_key": "overflow_submit_" + suffix, "expected_version": uint64(1), "reason": "submit overflow test"}); err != nil {
		t.Fatal(err)
	}
	if _, err = call("ledger.adjustment.approve", "overflow_checker_"+suffix, approvePerms, map[string]any{"adjustment_no": overflowNo, "request_key": "overflow_approve_" + suffix, "expected_version": uint64(2), "decision_note": "approve overflow test"}); err != nil {
		t.Fatal(err)
	}
	if _, err = call("ledger.adjustment.post", "overflow_poster_"+suffix, makerPerms, map[string]any{"adjustment_no": overflowNo, "request_key": "overflow_post_" + suffix, "expected_version": uint64(3)}); err == nil {
		t.Fatal("account running total overflow should abort posting")
	}
	var overflowState, overflowJournal string
	var overflowBalance int64
	if err = db.QueryRowContext(ctx, "SELECT status,journal_no FROM ledger_adjustment_request WHERE adjustment_no=?", overflowNo).Scan(&overflowState, &overflowJournal); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "SELECT debit_total FROM ledger_account WHERE id=?", overflowDebit).Scan(&overflowBalance); err != nil {
		t.Fatal(err)
	}
	if overflowState != "APPROVED" || overflowJournal != "" || overflowBalance != math.MaxInt64-5 {
		t.Fatalf("overflow posting was not rolled back: %s %s %d", overflowState, overflowJournal, overflowBalance)
	}
	if _, err = db.ExecContext(ctx, "UPDATE ledger_account SET debit_total=0 WHERE id=?", overflowDebit); err != nil {
		t.Fatal(err)
	}
	if _, err = call("ledger.adjustment.post", "overflow_poster_"+suffix, makerPerms, map[string]any{"adjustment_no": overflowNo, "request_key": "overflow_post_retry_" + suffix, "expected_version": uint64(3)}); err != nil {
		t.Fatal("retry after clearing overflow condition", err)
	}
	snapshot, err := call("ledger.trial-balance.snapshot", "eod_"+suffix, []string{"ledger.trial_balance.snapshot"}, map[string]any{"request_key": "snapshot_" + suffix, "currency": "USD"})
	if err != nil {
		t.Fatal("trial balance snapshot", err)
	}
	if snapshot.(map[string]any)["status"] != "COMPLETED" {
		t.Fatalf("trial balance failed: %#v", snapshot)
	}
	report, err := call("ledger.trial-balance.report", "auditor_"+suffix, []string{"ledger.trial_balance.read"}, map[string]any{"snapshot_date": todayFromDB(t, db, ctx), "currency": "USD"})
	if err != nil {
		t.Fatal("trial balance report", err)
	}
	if report.(map[string]any)["status"] != "COMPLETED" {
		t.Fatalf("trial balance report state: %#v", report)
	}
	var nextMonth string
	if err = db.QueryRowContext(ctx, "SELECT DATE_FORMAT(DATE_ADD(CURDATE(),INTERVAL 1 MONTH),'%Y-%m')").Scan(&nextMonth); err != nil {
		t.Fatal(err)
	}
	periodBody := map[string]any{"request_key": "period_create_" + suffix, "period_key": nextMonth}
	if _, err = call("ledger.accounting-period.create", "finance_"+suffix, []string{"ledger.accounting.period.create"}, cloneMap(periodBody)); err != nil {
		t.Fatal("create future accounting period", err)
	}
	replay, err := call("ledger.accounting-period.create", "finance_"+suffix, []string{"ledger.accounting.period.create"}, cloneMap(periodBody))
	if err != nil {
		t.Fatal("idempotent period create", err)
	}
	if replay.(map[string]any)["idempotent"] != true {
		t.Fatal("period create retry was not idempotent")
	}
	var period string
	if err = db.QueryRowContext(ctx, "SELECT DATE_FORMAT(CURDATE(),'%Y-%m')").Scan(&period); err != nil {
		t.Fatal(err)
	}
	closeBody := map[string]any{"request_key": "close_" + suffix, "period_key": period, "reason": "close/reopen integration test"}
	if _, err = call("ledger.accounting-period.close", "finance_"+suffix, []string{"ledger.accounting.period.close"}, cloneMap(closeBody)); err != nil {
		t.Fatal("close period", err)
	}
	if _, err = call("ledger.accounting-period.reopen", "finance_"+suffix, []string{"ledger.accounting.period.reopen"}, map[string]any{"request_key": "reopen_" + suffix, "period_key": period, "reason": "restore open period after test"}); err != nil {
		t.Fatal("reopen period", err)
	}
	var today string
	if err = db.QueryRowContext(ctx, "SELECT CAST(CURDATE() AS CHAR)").Scan(&today); err != nil {
		t.Fatal(err)
	}
	exported, err := call("ledger.adjustment.audit-export", "auditor_"+suffix, []string{"ledger.adjustment.audit_export"}, map[string]any{"from_date": today, "to_date": today})
	if err != nil {
		t.Fatal("audit export", err)
	}
	if exported.(map[string]any)["rows"].(int) < 1 {
		t.Fatal("audit export omitted adjustment events")
	}
}

func cloneMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func TestAdjustmentArithmeticOverflowRejected(t *testing.T) {
	err := validAdjustmentLines([]adjustmentLineInput{
		{AccountID: 1, Direction: "DEBIT", Amount: math.MaxInt64, Currency: "CNY"},
		{AccountID: 2, Direction: "DEBIT", Amount: 1, Currency: "CNY"},
		{AccountID: 3, Direction: "CREDIT", Amount: math.MaxInt64, Currency: "CNY"},
	}, "CNY", math.MaxInt64)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected overflow rejection, got %v", err)
	}
}

func todayFromDB(t *testing.T, db *sql.DB, ctx context.Context) string {
	t.Helper()
	var day string
	if err := db.QueryRowContext(ctx, "SELECT CAST(CURDATE() AS CHAR)").Scan(&day); err != nil {
		t.Fatal(err)
	}
	return day
}
