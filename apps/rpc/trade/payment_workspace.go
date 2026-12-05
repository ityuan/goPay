package trade

import (
	"context"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
	"time"
)

type PaymentWorkspaceItem struct {
	BizOrderListItem
	PayNo          string `json:"pay_no"`
	ChannelID      uint64 `json:"channel_id"`
	ChannelTradeNo string `json:"channel_trade_no"`
	PaymentMethod  string `json:"payment_method"`
	PaymentScene   string `json:"payment_scene"`
	MerchantName   string `json:"merchant_name"`
	ChannelName    string `json:"channel_name"`
	FeeAmount      *int64 `json:"fee_amount"`
	FeeBP          *int   `json:"fee_bp"`
	AttemptNo      uint32 `json:"attempt_no"`
}

func (s Service) workspaceRows(ctx context.Context, q OrderListQuery, from, to time.Time, biz string) ([]PaymentWorkspaceItem, error) {
	where := []string{"(?=0 OR b.merchant_id=?)", "(?='' OR b.status=?)", "(?=0 OR p.channel_id=?)", "(?='' OR b.biz_no=?)"}
	args := []any{q.MerchantID, q.MerchantID, q.Status, q.Status, q.ChannelID, q.ChannelID, biz, biz}
	column := "b.created_at"
	if q.TimeBasis == "success" {
		column = "runtime.paid_at"
	}
	if !from.IsZero() {
		where = append(where, column+">=?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, column+"<?")
		args = append(args, to)
	}
	if !q.BeforeCreatedAt.IsZero() {
		where = append(where, "(b.created_at<? OR (b.created_at=? AND b.biz_no<?))")
		args = append(args, q.BeforeCreatedAt, q.BeforeCreatedAt, q.BeforeNo)
	}
	args = append(args, q.Limit+1)
	rows, e := s.DB.QueryContext(ctx, `SELECT b.biz_no,b.merchant_id,b.merchant_order_no,b.amount,b.currency,b.status,b.created_at,
 COALESCE(p.pay_no,''),COALESCE(p.channel_id,0),COALESCE(p.channel_trade_no,''),r.payment_method,r.payment_scene,p.fee_bp,COALESCE(p.attempt_no,0)
 FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no
 LEFT JOIN pay_order p ON p.biz_no=b.biz_no AND p.pay_no=(SELECT px.pay_no FROM pay_order px WHERE px.biz_no=b.biz_no ORDER BY (px.status='SUCCESS') DESC,px.attempt_no DESC LIMIT 1)
 LEFT JOIN pay_attempt_runtime runtime ON runtime.pay_no=p.pay_no
 WHERE `+strings.Join(where, " AND ")+` ORDER BY b.created_at DESC,b.biz_no DESC LIMIT ?`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PaymentWorkspaceItem{}
	for rows.Next() {
		var v PaymentWorkspaceItem
		if e = rows.Scan(&v.BizNo, &v.MerchantID, &v.MerchantOrderNo, &v.Amount, &v.Currency, &v.Status, &v.CreatedAt, &v.PayNo, &v.ChannelID, &v.ChannelTradeNo, &v.PaymentMethod, &v.PaymentScene, &v.FeeBP, &v.AttemptNo); e != nil {
			return nil, e
		}
		if v.FeeBP != nil {
			fee := v.Amount/10000*int64(*v.FeeBP) + (v.Amount%10000)*int64(*v.FeeBP)/10000
			v.FeeAmount = &fee
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	// Resolve display names through domain RPCs, never cross-schema SQL or browser lookups.
	if s.Runtime != nil {
		names := map[uint64]string{}
		var channels []struct {
			ID   uint64 `json:"id"`
			Name string `json:"name"`
		}
		if s.Runtime.Channel.Conn != nil {
			_ = s.Runtime.Channel.Call(ctx, "channel.list", struct{}{}, &channels)
		}
		for i := range out {
			v := &out[i]
			if _, ok := names[v.MerchantID]; !ok {
				var m struct {
					Name string `json:"name"`
				}
				if s.Runtime.Merchant.Conn != nil {
					_ = s.Runtime.Merchant.Call(ctx, "merchant.get", map[string]uint64{"id": v.MerchantID}, &m)
				}
				names[v.MerchantID] = m.Name
			}
			v.MerchantName = names[v.MerchantID]
			for _, c := range channels {
				if c.ID == v.ChannelID {
					v.ChannelName = c.Name
					break
				}
			}
		}
	}
	return out, nil
}
func (s Service) paymentWorkspaceList(ctx context.Context, raw []byte) (any, error) {
	allowed := map[string]bool{"CREATED": true, "RESERVED": true, "DISPATCHING": true, "PAYING": true, "UNKNOWN": true, "SUCCESS": true, "FAILED": true, "CLOSED": true}
	q, from, to, e := normalizeOrderListQuery(raw, allowed)
	if e != nil {
		return nil, e
	}
	items, e := s.workspaceRows(ctx, q, from, to, "")
	if e != nil {
		return nil, e
	}
	page := OrderListPage{Items: items}
	if len(items) > q.Limit {
		page.HasMore = true
		items = items[:q.Limit]
		page.Items = items
		last := items[len(items)-1]
		page.NextCreatedAt = &last.CreatedAt
		page.NextNo = last.BizNo
	}
	return page, nil
}

// First verify ownership; every subsequent lookup is constrained by the verified business order.
func (s Service) paymentWorkspaceDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		BizNo      string `json:"biz_no"`
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(q.BizNo) {
		return nil, rpcwire.Bad("invalid order number")
	}
	items, e := s.workspaceRows(ctx, OrderListQuery{MerchantID: q.MerchantID, Limit: 1}, time.Time{}, time.Time{}, q.BizNo)
	if e != nil {
		return nil, e
	}
	if len(items) == 0 {
		return nil, status.Error(codes.NotFound, "payment order not found")
	}
	business, e := s.businessOrderDetail(ctx, raw)
	if e != nil {
		return nil, e
	}
	// Maps deliberately contain only presentation fields, not raw provider bodies or secrets.
	read := func(query string, args ...any) ([]map[string]any, error) {
		rows, e := s.DB.QueryContext(ctx, query, args...)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		cols, e := rows.Columns()
		if e != nil {
			return nil, e
		}
		result := []map[string]any{}
		for rows.Next() {
			values := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for i := range values {
				ptr[i] = &values[i]
			}
			if e = rows.Scan(ptr...); e != nil {
				return nil, e
			}
			m := map[string]any{}
			for i, k := range cols {
				v := values[i]
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				m[k] = v
			}
			result = append(result, m)
		}
		return result, rows.Err()
	}
	attempts, e := read(`SELECT p.pay_no,p.channel_id,p.attempt_no,p.amount,p.fee_bp,p.status,COALESCE(p.channel_trade_no,'') AS channel_trade_no,p.created_at,t.updated_at,t.paid_at FROM pay_order p LEFT JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.biz_no=? ORDER BY p.attempt_no`, q.BizNo)
	if e != nil {
		return nil, e
	}
	events, e := read(`SELECT e.pay_no,e.from_state,e.to_state,e.event_type,e.created_at FROM pay_state_event e JOIN pay_order p ON p.pay_no=e.pay_no WHERE p.biz_no=? ORDER BY e.id LIMIT 500`, q.BizNo)
	if e != nil {
		return nil, e
	}
	callbacks, e := read(`SELECT a.pay_no,a.outcome,a.result_code,a.received_at,a.completed_at FROM provider_callback_audit a JOIN pay_order p ON p.pay_no=a.pay_no WHERE p.biz_no=? ORDER BY a.id DESC LIMIT 200`, q.BizNo)
	if e != nil {
		return nil, e
	}
	notifications, e := read(`SELECT event_id,state,attempts,last_http_status,next_at FROM merchant_notify_delivery WHERE biz_no=? ORDER BY event_id DESC LIMIT 200`, q.BizNo)
	if e != nil {
		return nil, e
	}
	notificationAttempts, e := read(`SELECT a.attempt_no,a.http_status,a.result_code,a.resulting_state,a.duration_ms,a.created_at FROM merchant_notify_attempt a JOIN merchant_notify_delivery d ON d.event_id=a.event_id WHERE d.biz_no=? ORDER BY a.id DESC LIMIT 200`, q.BizNo)
	if e != nil {
		return nil, e
	}
	var refundable int64
	if items[0].Status == "SUCCESS" && len(attempts) > 0 {
		latest := attempts[len(attempts)-1]
		if latest["status"] == "SUCCESS" {
			var reserved int64
			if e = s.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(amount),0) FROM refund_order WHERE pay_no=? AND status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS','SUCCESS')", latest["pay_no"]).Scan(&reserved); e != nil {
				return nil, e
			}
			refundable = items[0].Amount - reserved
			if refundable < 0 {
				refundable = 0
			}
		}
	}
	return map[string]any{"refundable_amount": refundable, "notification_attempts": notificationAttempts, "order": items[0], "business": business, "attempts": attempts, "events": events, "callbacks": callbacks, "notifications": notifications}, nil
}
