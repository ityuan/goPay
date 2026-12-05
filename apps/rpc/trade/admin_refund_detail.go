package trade

import (
	"context"
	"database/sql"
	"time"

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
	var v RefundView
	var mid, cid uint64
	var reason string
	var created, updated time.Time
	e := s.DB.QueryRowContext(ctx, `SELECT refund_no,merchant_refund_no,biz_no,pay_no,amount,currency,status,COALESCE(provider_refund_no,''),created_at,updated_at,merchant_id,channel_id,reason FROM refund_order WHERE refund_no=?`, q.RefundNo).Scan(&v.RefundNo, &v.MerchantRefundNo, &v.OrderNo, &v.PaymentNo, &v.Amount, &v.Currency, &v.Status, &v.ProviderRefundNo, &created, &updated, &mid, &cid, &reason)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "refund not found")
	}
	if e != nil {
		return nil, e
	}
	return map[string]any{"refund_no": v.RefundNo, "merchant_refund_no": v.MerchantRefundNo, "biz_no": v.OrderNo, "pay_no": v.PaymentNo, "amount": v.Amount, "currency": v.Currency, "status": v.Status, "provider_refund_no": v.ProviderRefundNo, "created_at": created, "updated_at": updated, "merchant_id": mid, "channel_id": cid, "reason": reason}, nil
}
