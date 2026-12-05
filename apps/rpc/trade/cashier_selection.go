package trade

import (
	"context"
	"database/sql"
	"net/netip"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) cashierSelect(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		OrderNo    string `json:"order_no"`
		Method     string `json:"payment_method"`
		Scene      string `json:"payment_scene"`
		ClientIP   string `json:"client_ip"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 || !orderCode.MatchString(q.OrderNo) || len(q.OrderNo) > 64 || (q.Method != "alipay" && q.Method != "wechat") || (q.Scene != "NATIVE" && q.Scene != "APP" && q.Scene != "H5" && q.Scene != "JSAPI") || (q.Method == "alipay" && q.Scene == "JSAPI") {
		return nil, rpcwire.Bad("invalid cashier selection")
	}
	if q.Scene == "H5" {
		ip, err := netip.ParseAddr(q.ClientIP)
		if err != nil || ip.Zone() != "" {
			return nil, rpcwire.Bad("trusted H5 client IP required")
		}
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var state, method, scene string
	var expiry time.Time
	e = tx.QueryRowContext(ctx, "SELECT b.status,r.payment_method,r.payment_scene,r.expires_at FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no WHERE b.biz_no=? AND b.merchant_id=? FOR UPDATE", q.OrderNo, q.MerchantID).Scan(&state, &method, &scene, &expiry)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "payment not found")
	}
	if e != nil {
		return nil, e
	}
	// Same selection is safe to retry; a different selection is never accepted.
	if method == q.Method && scene == q.Scene {
		v, e := view(ctx, tx, q.MerchantID, q.OrderNo)
		if e != nil {
			return nil, e
		}
		return v, tx.Commit()
	}
	if method != "cashier" || state != "CREATED" || !expiry.After(time.Now().UTC()) {
		return nil, status.Error(codes.FailedPrecondition, "payment method already locked or expired")
	}
	var count int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM pay_order WHERE biz_no=?", q.OrderNo).Scan(&count); e != nil {
		return nil, e
	}
	if count != 0 {
		return nil, status.Error(codes.FailedPrecondition, "payment already attempted")
	}
	if q.Scene == "JSAPI" {
		var ready int
		if e = tx.QueryRowContext(ctx, "SELECT (payer_openid<>'') FROM biz_order_request WHERE biz_no=?", q.OrderNo).Scan(&ready); e != nil {
			return nil, e
		}
		if ready != 1 {
			return nil, status.Error(codes.FailedPrecondition, "JSAPI payer openid missing")
		}
	}
	if q.Scene == "H5" {
		var ready int
		if e = tx.QueryRowContext(ctx, "SELECT (return_url<>'') FROM biz_order_request WHERE biz_no=?", q.OrderNo).Scan(&ready); e != nil {
			return nil, e
		}
		if ready != 1 {
			return nil, status.Error(codes.FailedPrecondition, "H5 return URL missing")
		}
	}
	if _, e = tx.ExecContext(ctx, "UPDATE biz_order_request SET payment_method=?,payment_scene=?,client_ip=? WHERE biz_no=? AND payment_method='cashier'", q.Method, q.Scene, q.ClientIP, q.OrderNo); e != nil {
		return nil, e
	}
	v, e := view(ctx, tx, q.MerchantID, q.OrderNo)
	if e != nil {
		return nil, e
	}
	return v, tx.Commit()
}
