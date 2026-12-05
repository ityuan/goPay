package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSettlementPlanReviewPreparesOnlyIdempotentPayoutHold(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.DBName = "mpay_ledger"
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	suffix := fmt.Sprint(time.Now().UnixNano())
	mid := uint64(time.Now().UnixNano()%1000000000 + 2000000000)
	now := time.Now().UTC()
	s := Service{DB: db}
	payment := PaymentPost{PayNo: "SPPAY" + suffix, BizNo: "SPBIZ" + suffix, MerchantID: mid, ChannelID: mid + 1, Amount: 1000, Currency: "CNY", FeeBP: 0, ProviderTradeNo: "SPTRADE" + suffix, PaidAt: now}
	if _, e = s.postPayment(ctx, payment); e != nil {
		t.Fatal("seed payable balance", e)
	}
	due := now.Add(-time.Hour).Truncate(time.Microsecond)
	if _, e = db.ExecContext(ctx, `INSERT INTO ledger_merchant_settlement_plan(merchant_id,policy_version,due_at,cycle_days,minimum_minor,payable_minor,reserved_minor,suggested_minor,state)
 VALUES(?,?,?,7,100,1000,0,600,'REVIEW_REQUIRED')`, mid, 1, due); e != nil {
		t.Fatal("insert plan snapshot", e)
	}
	request := map[string]any{"merchant_id": mid, "policy_version": uint64(1), "due_at": due, "request_key": "plan-prepare-" + suffix, "decision": "PREPARE", "reason": "reviewed settlement snapshot", "actor_id": "admin_ci"}
	raw, e := json.Marshal(request)
	if e != nil {
		t.Fatal(e)
	}
	first, e := s.reviewSettlementPlan(ctx, raw)
	if e != nil {
		t.Fatal("prepare reviewed plan", e)
	}
	firstMap := first.(map[string]any)
	batch, ok := firstMap["payout_batch_no"].(string)
	if !ok || batch == "" || firstMap["state"] != "PREPARED" {
		t.Fatalf("unexpected first result: %#v", first)
	}
	replay, e := s.reviewSettlementPlan(ctx, raw)
	if e != nil {
		t.Fatal("idempotent review replay", e)
	}
	if replay.(map[string]any)["payout_batch_no"] != batch {
		t.Fatal("review replay created a different payout batch", replay)
	}
	conflict := map[string]any{"merchant_id": mid, "policy_version": uint64(1), "due_at": due, "request_key": "plan-prepare-conflict-" + suffix, "decision": "PREPARE", "reason": "different review request", "actor_id": "admin_ci"}
	conflictRaw, _ := json.Marshal(conflict)
	if _, e = s.reviewSettlementPlan(ctx, conflictRaw); status.Code(e) != codes.AlreadyExists {
		t.Fatal("different request was accepted for an already reviewed plan", e)
	}
	var payoutState string
	var payoutAmount int64
	if e = db.QueryRowContext(ctx, "SELECT state,amount FROM ledger_merchant_payout_batch WHERE batch_no=?", batch).Scan(&payoutState, &payoutAmount); e != nil || payoutState != "PREPARED" || payoutAmount != 600 {
		t.Fatal("payout hold", payoutState, payoutAmount, e)
	}
	var holds int
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_payout_hold_event WHERE batch_no=? AND event_type='RESERVED'", batch).Scan(&holds); e != nil || holds != 1 {
		t.Fatal("expected exactly one reservation event", holds, e)
	}
	if e = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_journal WHERE idempotency_key=?", "merchant-payout:"+batch).Scan(&holds); e != nil || holds != 0 {
		t.Fatal("plan preparation must not post a bank payout journal", holds, e)
	}
	listRaw, _ := json.Marshal(map[string]uint64{"merchant_id": mid})
	listed, e := s.settlementPlanList(ctx, listRaw)
	if e != nil {
		t.Fatal(e)
	}
	items := listed.([]map[string]any)
	if len(items) == 0 || items[0]["action_state"] != "PREPARED" || items[0]["payout_batch_no"] != batch {
		t.Fatalf("plan review not visible in list: %#v", listed)
	}
	rejectDue := due.Add(time.Minute)
	if _, e = db.ExecContext(ctx, `INSERT INTO ledger_merchant_settlement_plan(merchant_id,policy_version,due_at,cycle_days,minimum_minor,payable_minor,reserved_minor,suggested_minor,state)
 VALUES(?,?,?,7,100,1000,0,200,'REVIEW_REQUIRED')`, mid, 2, rejectDue); e != nil {
		t.Fatal(e)
	}
	reject := map[string]any{"merchant_id": mid, "policy_version": uint64(2), "due_at": rejectDue, "request_key": "plan-reject-" + suffix, "decision": "REJECT", "reason": "supporting evidence insufficient", "actor_id": "admin_ci"}
	rejectRaw, _ := json.Marshal(reject)
	rejected, e := s.reviewSettlementPlan(ctx, rejectRaw)
	if e != nil || rejected.(map[string]any)["state"] != "REJECTED" {
		t.Fatal("reject plan", rejected, e)
	}
}
