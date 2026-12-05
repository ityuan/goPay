package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"os"
	"testing"
	"time"
)

func TestPaymentWorkspaceAggregationAndIsolation(t *testing.T) {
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
	s := Service{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("WS_%d", time.Now().UnixNano())
	mid := uint64(991877)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	for i := 0; i < 2; i++ {
		biz := fmt.Sprintf("%s_%d", prefix, i)
		exec("INSERT INTO biz_order(biz_no,merchant_id,merchant_order_no,amount,currency,status,created_at) VALUES(?,?,?,9900,'CNY',?,?)", biz, mid, biz, []string{"CREATED", "SUCCESS"}[i], time.Date(2026, 12, 5, 8, i, 0, 0, time.UTC))
		exec("INSERT INTO biz_order_request(biz_no,merchant_id,merchant_order_no,request_hash,payment_method,subject,notify_url,return_url,expires_at) VALUES(?,?,?,?,'alipay','test','https://example.invalid/notify','',UTC_TIMESTAMP()+INTERVAL 1 HOUR)", biz, mid, biz, make([]byte, 32))
	}
	paid := prefix + "_1"
	for i, state := range []string{"SUCCESS", "FAILED"} {
		pay := fmt.Sprintf("%s_P%d", prefix, i)
		exec("INSERT INTO pay_order(pay_no,biz_no,attempt_no,merchant_id,channel_id,amount,currency,fee_bp,config_version,status,channel_trade_no) VALUES(?,?,?,?,1,9900,'CNY',60,1,?,?)", pay, paid, i+1, mid, state, pay)
		exec("INSERT INTO pay_attempt_runtime(pay_no,plugin_code) VALUES(?,'alipay_api')", pay)
	}
	raw, _ := json.Marshal(map[string]any{"merchant_id": mid, "limit": 1})
	result, e := s.paymentWorkspaceList(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	page := result.(OrderListPage)
	items := page.Items.([]PaymentWorkspaceItem)
	if len(items) != 1 || !page.HasMore || items[0].PayNo != prefix+"_P0" || items[0].FeeAmount == nil || *items[0].FeeAmount != 59 {
		t.Fatalf("bad aggregation: %+v", items)
	}
	raw, _ = json.Marshal(map[string]any{"merchant_id": mid, "limit": 1, "before_created_at": page.NextCreatedAt, "before_no": page.NextNo})
	result, e = s.paymentWorkspaceList(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	items = result.(OrderListPage).Items.([]PaymentWorkspaceItem)
	if len(items) != 1 || items[0].PayNo != "" || items[0].FeeAmount != nil {
		t.Fatalf("unattempted order lost: %+v", items)
	}
	raw, _ = json.Marshal(map[string]any{"merchant_id": mid, "biz_no": paid})
	detail, e := s.paymentWorkspaceDetail(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(detail.(map[string]any)["attempts"].([]map[string]any)) != 2 {
		t.Fatal("attempt history lost")
	}
	if detail.(map[string]any)["refundable_amount"].(int64) != 0 {
		t.Fatal("failed latest attempt cannot be refunded")
	}
	exec("UPDATE pay_order SET status='SUCCESS' WHERE pay_no=?", prefix+"_P1")
	request := CreateRefundRequest{MerchantID: mid, IdempotencyKey: prefix + "_refund_idem", MerchantOrderNo: paid, MerchantRefundNo: prefix + "_refund", Amount: 1000, Reason: "test refund"}
	first, err := s.CreateRefund(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateRefund(ctx, request)
	if err != nil || first.RefundNo != second.RefundNo {
		t.Fatalf("refund replay not idempotent: %v", err)
	}
	detail, e = s.paymentWorkspaceDetail(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	if detail.(map[string]any)["refundable_amount"].(int64) != 8900 {
		t.Fatal("pending refund must reduce refundable amount")
	}
	// Rich refund details are available to both gateways without exposing credentials.
	rich, err := refundView(ctx, db, mid, first.RefundNo)
	if err != nil {
		t.Fatal(err)
	}
	if rich.Reason != "test refund" || rich.BizNo != paid || rich.MerchantOrderNo != paid || rich.OriginalAmount != 9900 || rich.PaymentMethod != "alipay" {
		t.Fatalf("missing refund detail fields: %+v", rich)
	}
	adminRaw, _ := json.Marshal(map[string]string{"refund_no": first.RefundNo})
	if _, err = s.adminRefundDetail(ctx, adminRaw); err != nil {
		t.Fatal(err)
	}
	wrongMerchant, _ := json.Marshal(map[string]any{"merchant_id": mid + 1, "merchant_refund_no": request.MerchantRefundNo})
	if _, err = s.queryRefund(ctx, wrongMerchant); status.Code(err) != codes.NotFound {
		t.Fatalf("cross-merchant refund exposed: %v", err)
	}
	request.IdempotencyKey = prefix + "_refund_second_idem"
	request.MerchantRefundNo = prefix + "_refund_second"
	request.Amount = 8901
	if _, err = s.CreateRefund(ctx, request); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("excess refund accepted: %v", err)
	}
	raw, _ = json.Marshal(map[string]any{"merchant_id": mid + 1, "biz_no": paid})
	if _, e = s.paymentWorkspaceDetail(ctx, raw); status.Code(e) != codes.NotFound {
		t.Fatalf("cross-merchant access: %v", e)
	}
}
