package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"

	"github.com/go-sql-driver/mysql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestReconciliationCaseWorkflowMySQL(t *testing.T) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := Service{DB: db}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	runNo, externalRef := "RCW"+suffix, "MISSING"+suffix
	if _, err = db.ExecContext(ctx, `INSERT INTO ledger_reconciliation_run
		(run_no,source,channel_id,statement_date,total_lines,matched_lines,mismatch_lines,state)
		VALUES(?,?,?,UTC_DATE(),1,0,1,'MISMATCH')`, runNo, "test", uint64(987654321)); err != nil {
		t.Fatal(err)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO ledger_reconciliation_item
		(run_no,external_ref,event_type,pay_no,expected_amount,actual_amount,currency,state)
		VALUES(?,?, 'PAYMENT', ?, 1000, 900, 'CNY','AMOUNT_MISMATCH')`, runNo, externalRef, "PAY"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	itemID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	call := func(action string, body any) (any, error) {
		raw, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			return nil, marshalErr
		}
		return s.Handle(ctx, structCommand(action, raw))
	}
	admin := []string{"ledger.reconcile.case.admin"}
	maker := map[string]any{"actor_id": "maker_" + suffix, "permissions": admin}
	reviewer := map[string]any{"actor_id": "reviewer_" + suffix, "permissions": admin}
	create := map[string]any{"actor_id": "maker_" + suffix, "permissions": admin, "run_no": runNo, "reconciliation_item_id": itemID}
	created, err := call("ledger.reconcile.case.create-from-item", create)
	if err != nil {
		t.Fatal("create case", err)
	}
	caseNo := created.(map[string]any)["case_no"].(string)
	again, err := call("ledger.reconcile.case.create-from-item", create)
	if err != nil || again.(map[string]any)["case_no"] != caseNo || again.(map[string]any)["idempotent"] != true {
		t.Fatal("duplicate create must return existing case", again, err)
	}

	denied := map[string]any{"actor_id": "unauthorized_" + suffix, "permissions": []string{}, "case_no": caseNo}
	if _, err = call("ledger.reconcile.case.get", denied); status.Code(err) != codes.PermissionDenied {
		t.Fatal("read permission was not enforced", err)
	}

	assign := map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "assign_" + suffix, "expected_version": 1}
	assigned, err := call("ledger.reconcile.case.assign", assign)
	if err != nil || assigned.(map[string]any)["status"] != "INVESTIGATING" {
		t.Fatal("assign", assigned, err)
	}
	assignReplay, err := call("ledger.reconcile.case.assign", assign)
	if err != nil || assignReplay.(map[string]any)["idempotent"] != true {
		t.Fatal("assignment retry must be idempotent", assignReplay, err)
	}
	if _, err = call("ledger.reconcile.case.assign", map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "stale_" + suffix, "expected_version": 1}); status.Code(err) != codes.Aborted {
		t.Fatal("stale case version was accepted", err)
	}

	note := map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "note_" + suffix, "expected_version": 2, "reason": "Provider statement requires manual review"}
	if _, err = call("ledger.reconcile.case.add-note", note); err != nil {
		t.Fatal("add note", err)
	}

	digest := sha256.Sum256([]byte("test-evidence"))
	evidence := map[string]any{
		"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo,
		"request_key": "evidence_" + suffix, "expected_version": 2, "object_key": "reconciliation/" + caseNo + "/proof.pdf",
		"filename": "proof.pdf", "mime_type": "application/pdf", "byte_size": int64(128), "sha256": hex.EncodeToString(digest[:]),
	}
	if _, err = call("ledger.reconcile.case.add-evidence", evidence); err != nil {
		t.Fatal("add evidence metadata", err)
	}
	evidenceReplay, err := call("ledger.reconcile.case.add-evidence", evidence)
	if err != nil || evidenceReplay.(map[string]any)["idempotent"] != true {
		t.Fatal("evidence retry must be idempotent", evidenceReplay, err)
	}
	evidenceList, err := call("ledger.reconcile.case.evidence", map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo})
	if err != nil || resultArrayLength(evidenceList) != 1 {
		t.Fatal("list evidence", evidenceList, err)
	}

	submit := map[string]any{
		"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo,
		"request_key": "submit_" + suffix, "expected_version": 2, "reason": "Evidence attached; request independent review",
	}
	submitted, err := call("ledger.reconcile.case.submit-approval", submit)
	if err != nil || submitted.(map[string]any)["status"] != "PENDING_APPROVAL" {
		t.Fatal("submit approval", submitted, err)
	}

	selfApprove := map[string]any{
		"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo,
		"request_key": "self_" + suffix, "expected_version": 3, "decision_note": "self approval",
	}
	if _, err = call("ledger.reconcile.case.approve", selfApprove); status.Code(err) != codes.PermissionDenied {
		t.Fatal("maker approved own case", err)
	}

	approve := map[string]any{
		"actor_id": reviewer["actor_id"], "permissions": admin, "case_no": caseNo,
		"request_key": "approve_" + suffix, "expected_version": 3, "decision_note": "Verified against provider evidence",
	}
	var success atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		request := map[string]any{}
		for key, value := range approve {
			request[key] = value
		}
		request["request_key"] = fmt.Sprintf("approve_%s_%d", suffix, i)
		go func(body map[string]any) {
			defer wg.Done()
			_, e := call("ledger.reconcile.case.approve", body)
			if e == nil {
				success.Add(1)
			}
			errs <- e
		}(request)
	}
	wg.Wait()
	close(errs)
	if success.Load() != 1 {
		t.Fatalf("exactly one concurrent approval must win, winners=%d", success.Load())
	}

	resolved, err := call("ledger.reconcile.case.resolve", map[string]any{
		"actor_id": reviewer["actor_id"], "permissions": admin,
		"case_no": caseNo, "request_key": "resolve_" + suffix, "expected_version": 4,
		"resolution_type": "PROVIDER_CONFIRMED", "reason": "Provider confirmed the discrepancy and issued a corrected statement",
	})
	if err != nil || resolved.(map[string]any)["status"] != "RESOLVED" {
		t.Fatal("resolve", resolved, err)
	}

	if _, err = call("ledger.reconcile.case.add-note", map[string]any{
		"actor_id": maker["actor_id"], "permissions": admin,
		"case_no": caseNo, "request_key": "late_note_" + suffix, "expected_version": 5, "reason": "should be rejected",
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatal("resolved case accepted note without reopening", err)
	}
	reopened, err := call("ledger.reconcile.case.reopen", map[string]any{
		"actor_id": reviewer["actor_id"], "permissions": admin,
		"case_no": caseNo, "request_key": "reopen_" + suffix, "expected_version": 5, "reason": "New provider evidence received",
	})
	if err != nil || reopened.(map[string]any)["status"] != "REOPENED" {
		t.Fatal("reopen", reopened, err)
	}
	reassign, err := call("ledger.reconcile.case.assign", map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "reassign_" + suffix, "expected_version": 6})
	if err != nil || reassign.(map[string]any)["status"] != "INVESTIGATING" {
		t.Fatal("reassign reopened case", reassign, err)
	}
	resubmit, err := call("ledger.reconcile.case.submit-approval", map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "resubmit_" + suffix, "expected_version": 7, "reason": "Reopened case requires a second review"})
	if err != nil || resubmit.(map[string]any)["status"] != "PENDING_APPROVAL" {
		t.Fatal("resubmit", resubmit, err)
	}
	rejected, err := call("ledger.reconcile.case.reject", map[string]any{"actor_id": reviewer["actor_id"], "permissions": admin, "case_no": caseNo, "request_key": "reject_" + suffix, "expected_version": 8, "decision_note": "Additional supporting document required"})
	if err != nil || rejected.(map[string]any)["status"] != "INVESTIGATING" {
		t.Fatal("reject", rejected, err)
	}

	events, err := call("ledger.reconcile.case.events", map[string]any{"actor_id": maker["actor_id"], "permissions": admin, "case_no": caseNo})
	if err != nil || resultArrayLength(events) < 7 {
		t.Fatal("audit event history", events, err)
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_reconciliation_case_event WHERE case_no=?", caseNo).Scan(&count); err != nil || count < 7 {
		t.Fatal("audit rows", count, err)
	}
	var sourceState string
	if err = db.QueryRowContext(ctx, "SELECT state FROM ledger_reconciliation_item WHERE id=? AND run_no=?", itemID, runNo).Scan(&sourceState); err != nil || sourceState != "AMOUNT_MISMATCH" {
		t.Fatal("case processing mutated immutable reconciliation source", sourceState, err)
	}
}

type testCommand struct {
	Action string
	Body   []byte
}

func structCommand(action string, body []byte) rpcwire.Command {
	return rpcwire.Command{Action: action, Body: body}
}

func resultArrayLength(v any) int {
	raw, err := json.Marshal(v)
	if err != nil {
		return -1
	}
	var items []json.RawMessage
	if err = json.Unmarshal(raw, &items); err != nil {
		return -1
	}
	return len(items)
}
