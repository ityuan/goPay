package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type CreateRefundRequest struct {
	MerchantID       uint64 `json:"merchant_id"`
	IdempotencyKey   string `json:"idempotency_key"`
	MerchantOrderNo  string `json:"merchant_order_no"`
	MerchantRefundNo string `json:"merchant_refund_no"`
	Amount           int64  `json:"amount"`
	Reason           string `json:"reason"`
}
type RefundView struct {
	BizNo            string     `json:"biz_no"`
	Reason           string     `json:"reason"`
	SuccessAt        *time.Time `json:"success_at,omitempty"`
	Attempts         uint32     `json:"attempts"`
	ChannelID        uint64     `json:"channel_id"`
	MerchantOrderNo  string     `json:"merchant_order_no"`
	PaymentMethod    string     `json:"payment_method"`
	PaymentScene     string     `json:"payment_scene"`
	ChannelTradeNo   string     `json:"channel_trade_no"`
	OriginalAmount   int64      `json:"original_amount"`
	RefundNo         string     `json:"refund_no"`
	MerchantRefundNo string     `json:"merchant_refund_no"`
	OrderNo          string     `json:"order_no"`
	PaymentNo        string     `json:"payment_no"`
	Amount           int64      `json:"amount"`
	Currency         string     `json:"currency"`
	Status           string     `json:"status"`
	ProviderRefundNo string     `json:"provider_refund_no,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (s Service) createRefund(ctx context.Context, raw []byte) (any, error) {
	var r CreateRefundRequest
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	return s.CreateRefund(ctx, r)
}

func (s Service) CreateRefund(ctx context.Context, r CreateRefundRequest) (RefundView, error) {
	var empty RefundView
	if r.MerchantID == 0 || !idemCode.MatchString(r.IdempotencyKey) || !orderCode.MatchString(r.MerchantOrderNo) || !orderCode.MatchString(r.MerchantRefundNo) || r.Amount <= 0 || r.Amount > 9007199254740991 || len(r.Reason) == 0 || len(r.Reason) > 256 {
		return empty, rpcwire.Bad("invalid refund request")
	}
	raw, e := json.Marshal(struct {
		MerchantOrderNo, MerchantRefundNo string
		Amount                            int64
		Reason                            string
	}{r.MerchantOrderNo, r.MerchantRefundNo, r.Amount, r.Reason})
	if e != nil {
		return empty, e
	}
	hash := sha256.Sum256(raw)
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return empty, e
	}
	defer tx.Rollback()

	// Lock only the three business identities that can conflict: the
	// idempotency key, merchant refund number, and original merchant order.
	// Normalize ASCII identifiers and acquire locks in one deterministic order
	// to avoid deadlocks while allowing unrelated refunds to proceed in parallel.
	lockKeys := []string{"I:" + strings.ToLower(r.IdempotencyKey), "N:" + strings.ToLower(r.MerchantRefundNo), "O:" + strings.ToLower(r.MerchantOrderNo)}
	sort.Strings(lockKeys)
	for _, lockKey := range lockKeys {
		// ON DUPLICATE KEY UPDATE acquires the exclusive row lock directly. An
		// INSERT IGNORE followed by SELECT FOR UPDATE can deadlock when concurrent
		// duplicate inserts first acquire shared duplicate-check locks and then
		// attempt to upgrade them to exclusive locks.
		if _, e = tx.ExecContext(ctx, `INSERT INTO refund_idempotency_lock(merchant_id,lock_key) VALUES(?,?)
   ON DUPLICATE KEY UPDATE lock_key=lock_key`, r.MerchantID, lockKey); e != nil {
			return empty, e
		}
	}

	var oldNo string
	var oldHash []byte
	e = tx.QueryRowContext(ctx, "SELECT refund_no,request_hash FROM refund_idempotency WHERE merchant_id=? AND idempotency_key=?", r.MerchantID, r.IdempotencyKey).Scan(&oldNo, &oldHash)
	if e == nil {
		if len(oldHash) != 32 || string(oldHash) != string(hash[:]) {
			return empty, status.Error(codes.AlreadyExists, "refund idempotency conflict")
		}
		v, e := refundView(ctx, tx, r.MerchantID, oldNo)
		if e != nil {
			return empty, e
		}
		if e = tx.Commit(); e != nil {
			return empty, e
		}
		return v, nil
	}
	if e != sql.ErrNoRows {
		return empty, e
	}
	e = tx.QueryRowContext(ctx, "SELECT refund_no FROM refund_idempotency WHERE merchant_id=? AND merchant_refund_no=?", r.MerchantID, r.MerchantRefundNo).Scan(&oldNo)
	if e == nil {
		return empty, status.Error(codes.AlreadyExists, "merchant refund number already used")
	}
	if e != sql.ErrNoRows {
		return empty, e
	}

	var biz, state string
	e = tx.QueryRowContext(ctx, `SELECT b.biz_no,b.status FROM biz_order b JOIN biz_order_request req ON req.biz_no=b.biz_no WHERE b.merchant_id=? AND req.merchant_order_no=? FOR UPDATE`, r.MerchantID, r.MerchantOrderNo).Scan(&biz, &state)
	if e == sql.ErrNoRows {
		return empty, status.Error(codes.NotFound, "original payment not found")
	}
	if e != nil {
		return empty, e
	}
	if state != "SUCCESS" {
		return empty, status.Error(codes.FailedPrecondition, "original payment is not successful")
	}
	var payNo, currency, payState string
	var channel uint64
	var original int64
	if e = tx.QueryRowContext(ctx, "SELECT pay_no,channel_id,amount,currency,status FROM pay_order WHERE biz_no=? ORDER BY attempt_no DESC LIMIT 1 FOR UPDATE", biz).Scan(&payNo, &channel, &original, &currency, &payState); e != nil {
		return empty, e
	}
	if payState != "SUCCESS" || channel == 0 || original <= 0 {
		return empty, status.Error(codes.FailedPrecondition, "successful payment attempt not found")
	}
	var reserved int64
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(amount),0) FROM refund_order WHERE pay_no=? AND status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS','SUCCESS')", payNo).Scan(&reserved); e != nil {
		return empty, e
	}
	if reserved > original-r.Amount {
		return empty, status.Error(codes.FailedPrecondition, "refund amount exceeds remaining payment")
	}

	id, e := auth.Random(18)
	if e != nil {
		return empty, e
	}
	no := "R" + id
	// The ordered identity locks guarantee these identifiers were checked
	// without a competing writer. Keep both records in one transaction.
	if _, e = tx.ExecContext(ctx, `INSERT INTO refund_idempotency(merchant_id,idempotency_key,merchant_refund_no,request_hash,refund_no) VALUES(?,?,?,?,?)`, r.MerchantID, r.IdempotencyKey, r.MerchantRefundNo, hash[:], no); e != nil {
		return empty, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO refund_order(refund_no,biz_no,pay_no,merchant_id,merchant_refund_no,idempotency_key,request_hash,channel_id,amount,currency,reason,status,next_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,'CREATED',UTC_TIMESTAMP(6))", no, biz, payNo, r.MerchantID, r.MerchantRefundNo, r.IdempotencyKey, hash[:], channel, r.Amount, currency, r.Reason); e != nil {
		return empty, e
	}
	v, e := refundView(ctx, tx, r.MerchantID, no)
	if e != nil {
		return empty, e
	}
	if e = tx.Commit(); e != nil {
		return empty, e
	}
	return v, nil
}

type refundQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func refundView(ctx context.Context, q refundQueryer, mid uint64, no string) (RefundView, error) {
	var v RefundView
	e := q.QueryRowContext(ctx, `SELECT r.refund_no,r.merchant_refund_no,r.biz_no,r.pay_no,r.amount,r.currency,r.status,r.provider_refund_no,r.created_at,r.updated_at,
 r.reason,r.success_at,r.attempts,r.channel_id,COALESCE(p.merchant_order_no,''),COALESCE(p.payment_method,''),COALESCE(p.payment_scene,''),COALESCE(o.channel_trade_no,''),COALESCE(o.amount,0)
 FROM refund_order r LEFT JOIN biz_order_request p ON p.biz_no=r.biz_no LEFT JOIN pay_order o ON o.pay_no=r.pay_no
 WHERE r.merchant_id=? AND r.refund_no=?`, mid, no).Scan(&v.RefundNo, &v.MerchantRefundNo, &v.OrderNo, &v.PaymentNo, &v.Amount, &v.Currency, &v.Status, &v.ProviderRefundNo, &v.CreatedAt, &v.UpdatedAt, &v.Reason, &v.SuccessAt, &v.Attempts, &v.ChannelID, &v.MerchantOrderNo, &v.PaymentMethod, &v.PaymentScene, &v.ChannelTradeNo, &v.OriginalAmount)
	v.BizNo = v.OrderNo
	if errors.Is(e, sql.ErrNoRows) {
		return v, status.Error(codes.NotFound, "refund not found")
	}
	return v, e
}

func (s Service) queryRefund(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID       uint64 `json:"merchant_id"`
		MerchantRefundNo string `json:"merchant_refund_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 || !orderCode.MatchString(q.MerchantRefundNo) {
		return nil, rpcwire.Bad("invalid refund query")
	}
	var no string
	if e := s.DB.QueryRowContext(ctx, "SELECT refund_no FROM refund_order WHERE merchant_id=? AND merchant_refund_no=?", q.MerchantID, q.MerchantRefundNo).Scan(&no); e != nil {
		return nil, status.Error(codes.NotFound, "refund not found")
	}
	return refundView(ctx, s.DB, q.MerchantID, no)
}
