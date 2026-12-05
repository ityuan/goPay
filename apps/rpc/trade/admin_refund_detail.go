package trade

import (
	"context"
	"database/sql"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) adminRefundDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		RefundNo string `json:"refund_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(q.RefundNo) {
		return nil, rpcwire.Bad("invalid refund number")
	}
	var mid uint64
	e := s.DB.QueryRowContext(ctx, "SELECT merchant_id FROM refund_order WHERE refund_no=?", q.RefundNo).Scan(&mid)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "refund not found")
	}
	if e != nil {
		return nil, e
	}
	detail, e := refundView(ctx, s.DB, mid, q.RefundNo)
	if e != nil {
		return nil, e
	}
	return struct {
		RefundView
		MerchantID uint64 `json:"merchant_id"`
		PayNo      string `json:"pay_no"`
	}{detail, mid, detail.PaymentNo}, nil
}
