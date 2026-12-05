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
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestLedgerDoubleEntryRefundSettlementAndReconciliation(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := Service{DB: db}
	suffix := fmt.Sprint(time.Now().UnixNano())
	mid := uint64(time.Now().UnixNano()%1000000000 + 1000000000)
	cid := mid + 1
	now := time.Now().UTC()
	p := PaymentPost{PayNo: "P" + suffix, BizNo: "B" + suffix, MerchantID: mid, ChannelID: cid, Amount: 10000, Currency: "CNY", FeeBP: 100, ProviderTradeNo: "WX" + suffix, PaidAt: now}
	if _, e = s.postPayment(ctx, p); e != nil {
		t.Fatal(e)
	}
	if _, e = s.postPayment(ctx, p); e != nil {
		t.Fatal("idempotent post", e)
	}
	var debits, credits int64
	if e = db.QueryRow("SELECT SUM(e.amount*(e.direction='DEBIT')),SUM(e.amount*(e.direction='CREDIT')) FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id WHERE j.pay_no=?", p.PayNo).Scan(&debits, &credits); e != nil || debits != credits || debits != p.Amount {
		t.Fatal(debits, credits, e)
	}
	r1 := RefundPost{RefundNo: "R1" + suffix, IdempotencyKey: "refund-idem-1" + suffix, PayNo: p.PayNo, BizNo: p.BizNo, MerchantID: mid, ChannelID: cid, Amount: 3000, Currency: "CNY", ProviderRefundNo: "PR1" + suffix, OccurredAt: now.Add(time.Minute)}
	r2 := RefundPost{RefundNo: "R2" + suffix, IdempotencyKey: "refund-idem-2" + suffix, PayNo: p.PayNo, BizNo: p.BizNo, MerchantID: mid, ChannelID: cid, Amount: 7000, Currency: "CNY", ProviderRefundNo: "PR2" + suffix, OccurredAt: now.Add(2 * time.Minute)}
	if _, e = s.postRefund(ctx, r1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.postRefund(ctx, r2); e != nil {
		t.Fatal(e)
	}
	if _, e = s.postRefund(ctx, r2); e != nil {
		t.Fatal("refund idempotency", e)
	}
	var refunded, feeReversed int64
	if e = db.QueryRow("SELECT SUM(amount),SUM(fee_reversed) FROM ledger_refund WHERE pay_no=?", p.PayNo).Scan(&refunded, &feeReversed); e != nil || refunded != 10000 || feeReversed != 100 {
		t.Fatal(refunded, feeReversed, e)
	}
	// A 100% fee produces no merchant payable entry. Refund lookup must use
	// merchant_id persisted on the journal header, not infer it from an entry.
	pZero := PaymentPost{PayNo: "PZ" + suffix, BizNo: "BZ" + suffix, MerchantID: mid, ChannelID: cid, Amount: 1000, Currency: "CNY", FeeBP: 10000, ProviderTradeNo: "WXZ" + suffix, PaidAt: now}
	if _, e = s.postPayment(ctx, pZero); e != nil {
		t.Fatal("post fully-fee payment", e)
	}
	var storedMerchant uint64
	if e = db.QueryRow("SELECT merchant_id FROM ledger_journal WHERE pay_no=? AND event_type='payment.success'", pZero.PayNo).Scan(&storedMerchant); e != nil || storedMerchant != mid {
		t.Fatal("journal merchant identity", storedMerchant, e)
	}
	var liabilityEntries int
	if e = db.QueryRow("SELECT COUNT(*) FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id JOIN ledger_account a ON a.id=e.account_id WHERE j.pay_no=? AND j.event_type='payment.success' AND a.account_type='LIABILITY'", pZero.PayNo).Scan(&liabilityEntries); e != nil || liabilityEntries != 0 {
		t.Fatal("expected no merchant payable entry", liabilityEntries, e)
	}
	rz := RefundPost{RefundNo: "RZ" + suffix, IdempotencyKey: "refund-idem-zero-" + suffix, PayNo: pZero.PayNo, BizNo: pZero.BizNo, MerchantID: mid, ChannelID: cid, Amount: pZero.Amount, Currency: "CNY", ProviderRefundNo: "PRZ" + suffix, OccurredAt: now.Add(time.Minute)}
	if _, e = s.postRefund(ctx, rz); e != nil {
		t.Fatal("refund fully-fee payment", e)
	}
	p2 := PaymentPost{PayNo: "P2" + suffix, BizNo: "B2" + suffix, MerchantID: mid, ChannelID: cid, Amount: 2000, Currency: "CNY", FeeBP: 100, ProviderTradeNo: "WX2" + suffix, PaidAt: now}
	if _, e = s.postPayment(ctx, p2); e != nil {
		t.Fatal(e)
	}
	imp := SettlementImport{BatchNo: "S" + suffix, ChannelID: cid, Currency: "CNY", StatementDate: now, Lines: []SettlementLine{{ProviderTradeNo: p2.ProviderTradeNo, PayNo: p2.PayNo, Amount: p2.Amount, Currency: p2.Currency}}}
	out, e := s.importSettlement(ctx, imp)
	if e != nil {
		t.Fatal(e)
	}
	if out.(map[string]any)["status"] != "MATCHED" {
		t.Fatal(out)
	}
	replay, e := s.importSettlement(ctx, imp)
	if e != nil || replay.(map[string]any)["idempotent"] != true {
		t.Fatal("same settlement batch must be idempotent", replay, e)
	}
	conflictImport := imp
	conflictImport.Lines = append([]SettlementLine(nil), imp.Lines...)
	conflictImport.Lines[0].Amount++
	if _, e = s.importSettlement(ctx, conflictImport); status.Code(e) != codes.AlreadyExists {
		t.Fatal("settlement content conflict accepted", e)
	}
	taskRaw, e := json.Marshal(map[string]any{"batch_no": imp.BatchNo, "actor_id": "admin_ci", "reason": "CI matched statement", "due_at": time.Now().UTC().Add(-time.Second)})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.settlementTask(ctx, "ledger.settlement-task.create", taskRaw); e != nil {
		t.Fatal("schedule", e)
	}
	if _, e = s.settlementTask(ctx, "ledger.settlement-task.create", taskRaw); e != nil {
		t.Fatal("schedule replay", e)
	}
	if e = s.RunSettlementTask(ctx); e != nil {
		t.Fatal("run scheduled settlement", e)
	}
	var taskState string
	if e = db.QueryRow("SELECT state FROM ledger_settlement_task WHERE batch_no=?", imp.BatchNo).Scan(&taskState); e != nil || taskState != "SETTLED" {
		t.Fatal("task state", taskState, e)
	}
	if _, e = s.postSettlement(ctx, []byte(`{"batch_no":"S`+suffix+`"}`)); e != nil {
		t.Fatal(e)
	}
	rec := ReconciliationRun{RunNo: "C" + suffix, Source: "provider", ChannelID: cid, StatementDate: now, Lines: []ReconciliationLine{{EventType: "PAYMENT", ExternalRef: p2.ProviderTradeNo, PayNo: p2.PayNo, Amount: p2.Amount, Currency: p2.Currency}, {EventType: "PAYMENT", ExternalRef: "missing" + suffix, PayNo: "missing" + suffix, Amount: 100, Currency: "CNY"}}}
	payout := PayoutPrepare{BatchNo: "MP" + suffix, IdempotencyKey: "payout-idem-" + suffix, MerchantID: mid, Amount: 500, Currency: "CNY"}
	payoutRaw, e := json.Marshal(payout)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.preparePayout(ctx, payoutRaw); e != nil {
		t.Fatal("prepare payout", e)
	}
	if _, e = s.preparePayout(ctx, payoutRaw); e != nil {
		t.Fatal("payout idempotency", e)
	}
	// Multiple outstanding payouts must coexist before either receives a bank reference.
	payout2 := PayoutPrepare{BatchNo: "MP2" + suffix, IdempotencyKey: "payout-idem-2-" + suffix, MerchantID: mid, Amount: 100, Currency: "CNY"}
	payout2Raw, e := json.Marshal(payout2)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.preparePayout(ctx, payout2Raw); e != nil {
		t.Fatal("prepare concurrent payout", e)
	}
	payoutListRaw, e := json.Marshal(map[string]uint64{"merchant_id": mid})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.listPayouts(ctx, payoutListRaw); e != nil {
		t.Fatal("list pending payouts with null bank reference", e)
	}
	conf := PayoutConfirm{BatchNo: payout.BatchNo, BankReference: "BANK" + suffix, PaidAt: now.Add(3 * time.Minute)}
	confRaw, e := json.Marshal(conf)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.confirmPayout(ctx, confRaw); e != nil {
		t.Fatal("confirm payout", e)
	}
	if _, e = s.confirmPayout(ctx, confRaw); e != nil {
		t.Fatal("idempotent payout confirmation", e)
	}
	conflicting := conf
	conflicting.BankReference = "OTHER" + suffix
	conflictingRaw, e := json.Marshal(conflicting)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.confirmPayout(ctx, conflictingRaw); status.Code(e) != codes.AlreadyExists {
		t.Fatal("conflicting bank reference accepted", e)
	}
	paidFail, _ := json.Marshal(map[string]string{"batch_no": payout.BatchNo, "reason": "late failure after payout"})
	if _, e = s.failPayout(ctx, paidFail); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("PAID payout must not transition to FAILED", e)
	}
	var holdEvents int
	if e = db.QueryRow("SELECT COUNT(*) FROM ledger_payout_hold_event WHERE batch_no=?", payout.BatchNo).Scan(&holdEvents); e != nil || holdEvents != 2 {
		t.Fatal("hold event count", holdEvents, e)
	}
	holdRaw, _ := json.Marshal(map[string]string{"batch_no": payout.BatchNo})
	hold, e := s.holdQuery(ctx, "ledger.hold.get", holdRaw)
	if e != nil || hold.(map[string]any)["hold"].(holdRow).FrozenMinor != 0 {
		t.Fatal("consumed hold", e)
	}

	// A provider-confirmed failure releases the second prepared payout exactly once.
	failRaw, e := json.Marshal(map[string]string{"batch_no": payout2.BatchNo, "reason": "provider rejected recipient"})
	if e != nil {
		t.Fatal(e)
	}
	if out, e := s.failPayout(ctx, failRaw); e != nil || out.(map[string]string)["status"] != "FAILED" {
		t.Fatal("release payout hold", out, e)
	}
	if out, e := s.failPayout(ctx, failRaw); e != nil || out.(map[string]string)["status"] != "FAILED" {
		t.Fatal("idempotent payout release", out, e)
	}
	conflictingFail, _ := json.Marshal(map[string]string{"batch_no": payout2.BatchNo, "reason": "different failure reason"})
	if _, e = s.failPayout(ctx, conflictingFail); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("released payout accepted conflicting failure", e)
	}
	var releasedEvents int
	if e = db.QueryRow("SELECT COUNT(*) FROM ledger_payout_hold_event WHERE batch_no=? AND event_type IN ('RESERVED','RELEASED')", payout2.BatchNo).Scan(&releasedEvents); e != nil || releasedEvents != 2 {
		t.Fatal("released hold event count", releasedEvents, e)
	}
	releaseRaw, _ := json.Marshal(map[string]string{"batch_no": payout2.BatchNo})
	released, e := s.holdQuery(ctx, "ledger.hold.get", releaseRaw)
	if e != nil || released.(map[string]any)["hold"].(holdRow).FrozenMinor != 0 {
		t.Fatal("released hold still frozen", released, e)
	}
	failedConfirm := PayoutConfirm{BatchNo: payout2.BatchNo, BankReference: "LATEBANK" + suffix, PaidAt: now.Add(4 * time.Minute)}
	failedConfirmRaw, _ := json.Marshal(failedConfirm)
	if _, e = s.confirmPayout(ctx, failedConfirmRaw); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("FAILED payout must not transition to PAID", e)
	}
	rec.Lines = append(rec.Lines, ReconciliationLine{EventType: "PAYOUT", ExternalRef: conf.BankReference, Amount: 500, Currency: "CNY"})
	rec.Lines = append(rec.Lines, ReconciliationLine{EventType: "PAYMENT", ExternalRef: p2.ProviderTradeNo, PayNo: p2.PayNo, Amount: p2.Amount, Currency: p2.Currency})
	rv, e := s.reconcile(ctx, rec)
	if e != nil {
		t.Fatal(e)
	}
	if rv.(map[string]any)["status"] != "MISMATCH" || rv.(map[string]any)["matched_lines"] != uint32(2) {
		t.Fatal(rv)
	}
	replayRun, e := s.reconcile(ctx, rec)
	if e != nil || replayRun.(map[string]any)["idempotent"] != true {
		t.Fatal("same reconciliation run must be idempotent", replayRun, e)
	}
	conflictingRun := rec
	conflictingRun.Lines = append([]ReconciliationLine(nil), rec.Lines...)
	conflictingRun.Lines[0].Amount++
	if _, e = s.reconcile(ctx, conflictingRun); status.Code(e) != codes.AlreadyExists {
		t.Fatal("reconciliation content conflict accepted", e)
	}
	itemRaw, _ := json.Marshal(map[string]string{"run_no": rec.RunNo})
	detail, detailErr := s.reconciliationItems(ctx, itemRaw)
	if detailErr != nil {
		t.Fatal("list reconciliation items", detailErr)
	}
	items := detail.([]ReconciliationItem)
	if len(items) < 9 {
		t.Fatalf("expected statement rows, duplicate and omitted internal ledger rows, got %d", len(items))
	}
	hasDuplicate := false
	for _, item := range items {
		if item.State == "DUPLICATE" {
			hasDuplicate = true
		}
	}
	if !hasDuplicate {
		t.Fatal("duplicate provider transaction was not marked DUPLICATE")
	}

	// A fully refunded statement nets to zero and can be closed without a cash journal.
	zeroBatch := SettlementImport{BatchNo: "SZ" + suffix, ChannelID: cid, Currency: "CNY", StatementDate: now.AddDate(0, 0, 1), Lines: []SettlementLine{
		{TransactionType: "PAYMENT", ProviderTradeNo: p.ProviderTradeNo, PayNo: p.PayNo, Amount: p.Amount, Currency: "CNY"},
		{TransactionType: "REFUND", ProviderRefundNo: r1.ProviderRefundNo, PayNo: p.PayNo, Amount: r1.Amount, Currency: "CNY"},
		{TransactionType: "REFUND", ProviderRefundNo: r2.ProviderRefundNo, PayNo: p.PayNo, Amount: r2.Amount, Currency: "CNY"},
	}}
	zeroResult, err := s.importSettlement(ctx, zeroBatch)
	if err != nil || zeroResult.(map[string]any)["total_amount"] != int64(0) {
		t.Fatal("zero-net settlement import", zeroResult, err)
	}
	reorderedZero := zeroBatch
	reorderedZero.Lines = append([]SettlementLine(nil), zeroBatch.Lines...)
	reorderedZero.Lines[0], reorderedZero.Lines[2] = reorderedZero.Lines[2], reorderedZero.Lines[0]
	zeroReplay, err := s.importSettlement(ctx, reorderedZero)
	if err != nil || zeroReplay.(map[string]any)["idempotent"] != true {
		t.Fatal("reordered identical statement must be idempotent", zeroReplay, err)
	}
	if _, err = s.postSettlement(ctx, []byte(`{"batch_no":"SZ`+suffix+`"}`)); err != nil {
		t.Fatal("post zero-net settlement", err)
	}

	// Canonical CSV import accepts payment rows; provider-specific source files
	// are mapped into this stable schema by a separate adapter.
	p3 := PaymentPost{PayNo: "P3" + suffix, BizNo: "B3" + suffix, MerchantID: mid, ChannelID: cid, Amount: 1000, Currency: "CNY", FeeBP: 100, ProviderTradeNo: "WX3" + suffix, PaidAt: now.Add(24 * time.Hour)}
	if _, err = s.postPayment(ctx, p3); err != nil {
		t.Fatal("post payment for CSV import", err)
	}
	csvBody := SettlementCSVImport{BatchNo: "SC" + suffix, ChannelID: cid, Currency: "CNY", StatementDate: now.AddDate(0, 0, 2), CSVContent: "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency\nPAYMENT," + p3.ProviderTradeNo + ",," + p3.PayNo + ",1000,CNY\n"}
	csvRaw, err := json.Marshal(csvBody)
	if err != nil {
		t.Fatal(err)
	}
	csvResult, err := s.Handle(ctx, rpcwire.Command{Action: "ledger.settlement.import-csv", Body: csvRaw})
	if err != nil || csvResult.(map[string]any)["status"] != "MATCHED" {
		t.Fatal("CSV settlement import", csvResult, err)
	}
	if _, err = s.postSettlement(ctx, []byte(`{"batch_no":"SC`+suffix+`"}`)); err != nil {
		t.Fatal("post CSV payment settlement", err)
	}
	duplicateBatch := SettlementImport{BatchNo: "SD" + suffix, ChannelID: cid, Currency: "CNY", StatementDate: now.AddDate(0, 0, 4), Lines: []SettlementLine{
		{TransactionType: "PAYMENT", ProviderTradeNo: p3.ProviderTradeNo, PayNo: p3.PayNo, Amount: p3.Amount, Currency: "CNY"},
		{TransactionType: "PAYMENT", ProviderTradeNo: p3.ProviderTradeNo, PayNo: p3.PayNo, Amount: p3.Amount, Currency: "CNY"},
	}}
	duplicateResult, err := s.importSettlement(ctx, duplicateBatch)
	if err != nil || duplicateResult.(map[string]any)["status"] != "MISMATCH" {
		t.Fatal("duplicate statement row must remain unmatched", duplicateResult, err)
	}
	if _, err = s.postSettlement(ctx, []byte(`{"batch_no":"SD`+suffix+`"}`)); status.Code(err) != codes.FailedPrecondition {
		t.Fatal("duplicate statement batch was allowed to settle", err)
	}
	r3 := RefundPost{RefundNo: "R3" + suffix, IdempotencyKey: "refund-idem-3" + suffix, PayNo: p3.PayNo, BizNo: p3.BizNo, MerchantID: mid, ChannelID: cid, Amount: 400, Currency: "CNY", ProviderRefundNo: "PR3" + suffix, OccurredAt: now.Add(25 * time.Hour)}
	if _, err = s.postRefund(ctx, r3); err != nil {
		t.Fatal("post partial refund", err)
	}
	refundBatch := SettlementImport{BatchNo: "SR" + suffix, ChannelID: cid, Currency: "CNY", StatementDate: now.AddDate(0, 0, 3), Lines: []SettlementLine{{TransactionType: "REFUND", ProviderRefundNo: r3.ProviderRefundNo, PayNo: p3.PayNo, Amount: r3.Amount, Currency: "CNY"}}}
	refundResult, err := s.importSettlement(ctx, refundBatch)
	if err != nil || refundResult.(map[string]any)["total_amount"] != int64(-400) {
		t.Fatal("refund-only negative settlement", refundResult, err)
	}
	if _, err = s.postSettlement(ctx, []byte(`{"batch_no":"SR`+suffix+`"}`)); err != nil {
		t.Fatal("post negative settlement", err)
	}
	var bankCredit, clearingDebit int64
	if err = db.QueryRow(`SELECT
  COALESCE(SUM(CASE WHEN a.account_key='platform:bank-cash:CNY' AND e.direction='CREDIT' THEN e.amount ELSE 0 END),0),
  COALESCE(SUM(CASE WHEN a.account_key=? AND e.direction='DEBIT' THEN e.amount ELSE 0 END),0)
  FROM ledger_journal j JOIN ledger_entry e ON e.journal_id=j.id JOIN ledger_account a ON a.id=e.account_id
  WHERE j.idempotency_key=?`, fmt.Sprintf("channel:receivable:%d:CNY", cid), "settlement:SR"+suffix,
	).Scan(&bankCredit, &clearingDebit); err != nil || bankCredit != 400 || clearingDebit != 400 {
		t.Fatal("negative settlement journal directions", bankCredit, clearingDebit, err)
	}
}
