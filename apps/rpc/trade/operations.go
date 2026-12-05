package trade

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type OperationsRange struct {
	FromDate   string `json:"from_date"`
	ToDate     string `json:"to_date"`
	MerchantID uint64 `json:"merchant_id"`
}
type amountCount struct {
	Count  int64 `json:"count"`
	Amount int64 `json:"amount"`
}
type OperationsOverview struct {
	FromDate           string                 `json:"from_date"`
	ToDate             string                 `json:"to_date"`
	Orders             amountCount            `json:"orders"`
	Payments           amountCount            `json:"payments"`
	SuccessfulPayments amountCount            `json:"successful_payments"`
	Refunds            amountCount            `json:"refunds"`
	SuccessfulRefunds  amountCount            `json:"successful_refunds"`
	OrderStatuses      map[string]amountCount `json:"order_statuses"`
	PaymentStatuses    map[string]amountCount `json:"payment_statuses"`
	RefundStatuses     map[string]amountCount `json:"refund_statuses"`
}

func parseOperationsRange(q OperationsRange, now time.Time) (time.Time, time.Time, error) {
	from := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -29)
	to := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	var err error
	if q.FromDate != "" {
		from, err = time.ParseInLocation("2006-01-02", q.FromDate, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, rpcwire.Bad("invalid from_date")
		}
	}
	if q.ToDate != "" {
		d, e := time.ParseInLocation("2006-01-02", q.ToDate, time.UTC)
		if e != nil {
			return time.Time{}, time.Time{}, rpcwire.Bad("invalid to_date")
		}
		to = d.AddDate(0, 0, 1)
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return time.Time{}, time.Time{}, rpcwire.Bad("date range must be 1 to 366 days")
	}
	return from, to, nil
}

func (s Service) operationsOverview(ctx context.Context, raw []byte) (any, error) {
	var q OperationsRange
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	from, to, err := parseOperationsRange(q, time.Now())
	if err != nil {
		return nil, err
	}
	out := OperationsOverview{FromDate: from.Format("2006-01-02"), ToDate: to.AddDate(0, 0, -1).Format("2006-01-02"), OrderStatuses: map[string]amountCount{}, PaymentStatuses: map[string]amountCount{}, RefundStatuses: map[string]amountCount{}}
	load := func(query string, args ...any) (map[string]amountCount, error) {
		rows, e := s.DB.QueryContext(ctx, query, args...)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		values := map[string]amountCount{}
		for rows.Next() {
			var state string
			var v amountCount
			if e = rows.Scan(&state, &v.Count, &v.Amount); e != nil {
				return nil, e
			}
			values[state] = v
		}
		return values, rows.Err()
	}
	merchantFilter := ""
	args := []any{from, to}
	if q.MerchantID > 0 {
		merchantFilter = " AND merchant_id=?"
		args = append(args, q.MerchantID)
	}
	out.OrderStatuses, err = load("SELECT status,COUNT(*),COALESCE(SUM(amount),0) FROM biz_order WHERE created_at>=? AND created_at<?"+merchantFilter+" GROUP BY status", args...)
	if err != nil {
		return nil, err
	}
	out.PaymentStatuses, err = load("SELECT status,COUNT(*),COALESCE(SUM(amount),0) FROM pay_order WHERE created_at>=? AND created_at<?"+merchantFilter+" GROUP BY status", args...)
	if err != nil {
		return nil, err
	}
	out.RefundStatuses, err = load("SELECT status,COUNT(*),COALESCE(SUM(amount),0) FROM refund_order WHERE created_at>=? AND created_at<?"+merchantFilter+" GROUP BY status", args...)
	if err != nil {
		return nil, err
	}
	for _, v := range out.OrderStatuses {
		out.Orders.Count += v.Count
		out.Orders.Amount += v.Amount
	}
	for state, v := range out.PaymentStatuses {
		out.Payments.Count += v.Count
		out.Payments.Amount += v.Amount
		if state == "SUCCESS" {
			out.SuccessfulPayments = v
		}
	}
	for state, v := range out.RefundStatuses {
		out.Refunds.Count += v.Count
		out.Refunds.Amount += v.Amount
		if state == "SUCCESS" {
			out.SuccessfulRefunds = v
		}
	}
	return out, nil
}

type OrderListQuery struct {
	Timezone        string    `json:"timezone"`
	TimeBasis       string    `json:"time_basis"`
	MerchantID      uint64    `json:"merchant_id"`
	ChannelID       uint64    `json:"channel_id"`
	Status          string    `json:"status"`
	FromDate        string    `json:"from_date"`
	ToDate          string    `json:"to_date"`
	BeforeCreatedAt time.Time `json:"before_created_at"`
	BeforeNo        string    `json:"before_no"`
	Limit           int       `json:"limit"`
}
type BizOrderListItem struct {
	BizNo           string    `json:"biz_no"`
	MerchantID      uint64    `json:"merchant_id"`
	MerchantOrderNo string    `json:"merchant_order_no"`
	Amount          int64     `json:"amount"`
	Currency        string    `json:"currency"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
}
type PayOrderListItem struct {
	PayNo          string    `json:"pay_no"`
	BizNo          string    `json:"biz_no"`
	MerchantID     uint64    `json:"merchant_id"`
	ChannelID      uint64    `json:"channel_id"`
	AttemptNo      uint32    `json:"attempt_no"`
	Amount         int64     `json:"amount"`
	Currency       string    `json:"currency"`
	Status         string    `json:"status"`
	ChannelTradeNo string    `json:"channel_trade_no"`
	CreatedAt      time.Time `json:"created_at"`
}
type OrderListPage struct {
	Items         any        `json:"items"`
	HasMore       bool       `json:"has_more"`
	NextCreatedAt *time.Time `json:"next_created_at,omitempty"`
	NextNo        string     `json:"next_no,omitempty"`
}

func normalizeOrderListQuery(raw []byte, allowed map[string]bool) (OrderListQuery, time.Time, time.Time, error) {
	var q OrderListQuery
	if err := rpcwire.Decode(raw, &q); err != nil {
		return q, time.Time{}, time.Time{}, err
	}
	if q.Status != "" && !allowed[q.Status] {
		return q, time.Time{}, time.Time{}, rpcwire.Bad("invalid order status")
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	if q.Limit < 1 || q.Limit > 500 {
		return q, time.Time{}, time.Time{}, rpcwire.Bad("limit must be between 1 and 500")
	}
	if q.BeforeNo != "" && !orderCode.MatchString(q.BeforeNo) {
		return q, time.Time{}, time.Time{}, rpcwire.Bad("invalid cursor")
	}
	if q.TimeBasis != "" && q.TimeBasis != "created" && q.TimeBasis != "success" {
		return q, time.Time{}, time.Time{}, rpcwire.Bad("invalid time_basis")
	}
	from, to, err := dashboard.DateBounds(q.FromDate, q.ToDate, q.Timezone)
	if err != nil {
		return q, from, to, err
	}
	if q.BeforeCreatedAt.IsZero() != (q.BeforeNo == "") {
		return q, from, to, rpcwire.Bad("both cursor fields are required")
	}
	return q, from, to, nil
}

func (s Service) businessOrderList(ctx context.Context, raw []byte) (any, error) {
	allowed := map[string]bool{"CREATED": true, "RESERVED": true, "DISPATCHING": true, "PAYING": true, "UNKNOWN": true, "SUCCESS": true, "FAILED": true, "CLOSED": true}
	q, from, to, err := normalizeOrderListQuery(raw, allowed)
	if err != nil {
		return nil, err
	}
	where := []string{"(?=0 OR merchant_id=?)", "(?='' OR status=?)"}
	args := []any{q.MerchantID, q.MerchantID, q.Status, q.Status}
	if !from.IsZero() {
		where = append(where, "created_at>=?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, "created_at<?")
		args = append(args, to)
	}
	if !q.BeforeCreatedAt.IsZero() {
		where = append(where, "(created_at<? OR (created_at=? AND biz_no<?))")
		args = append(args, q.BeforeCreatedAt, q.BeforeCreatedAt, q.BeforeNo)
	}
	query := "SELECT biz_no,merchant_id,merchant_order_no,amount,currency,status,created_at FROM biz_order WHERE " + strings.Join(where, " AND ") + " ORDER BY created_at DESC,biz_no DESC LIMIT ?"
	args = append(args, q.Limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []BizOrderListItem{}
	for rows.Next() {
		var v BizOrderListItem
		if err = rows.Scan(&v.BizNo, &v.MerchantID, &v.MerchantOrderNo, &v.Amount, &v.Currency, &v.Status, &v.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	page := OrderListPage{Items: items}
	if len(items) > q.Limit {
		page.HasMore = true
		items = items[:q.Limit]
		page.Items = items
	}
	if page.HasMore && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCreatedAt = &last.CreatedAt
		page.NextNo = last.BizNo
	}
	return page, nil
}

func (s Service) paymentOrderList(ctx context.Context, raw []byte) (any, error) {
	allowed := map[string]bool{"CREATED": true, "RESERVED": true, "DISPATCHING": true, "PAYING": true, "UNKNOWN": true, "SUCCESS": true, "FAILED": true, "CLOSED": true}
	q, from, to, err := normalizeOrderListQuery(raw, allowed)
	if err != nil {
		return nil, err
	}
	where := []string{"(?=0 OR merchant_id=?)", "(?=0 OR channel_id=?)", "(?='' OR status=?)"}
	args := []any{q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID, q.Status, q.Status}
	if !from.IsZero() {
		where = append(where, "created_at>=?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, "created_at<?")
		args = append(args, to)
	}
	if !q.BeforeCreatedAt.IsZero() {
		where = append(where, "(created_at<? OR (created_at=? AND pay_no<?))")
		args = append(args, q.BeforeCreatedAt, q.BeforeCreatedAt, q.BeforeNo)
	}
	query := "SELECT pay_no,biz_no,merchant_id,channel_id,attempt_no,amount,currency,status,COALESCE(channel_trade_no,''),created_at FROM pay_order WHERE " + strings.Join(where, " AND ") + " ORDER BY created_at DESC,pay_no DESC LIMIT ?"
	args = append(args, q.Limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PayOrderListItem{}
	for rows.Next() {
		var v PayOrderListItem
		if err = rows.Scan(&v.PayNo, &v.BizNo, &v.MerchantID, &v.ChannelID, &v.AttemptNo, &v.Amount, &v.Currency, &v.Status, &v.ChannelTradeNo, &v.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	page := OrderListPage{Items: items}
	if len(items) > q.Limit {
		page.HasMore = true
		items = items[:q.Limit]
		page.Items = items
	}
	if page.HasMore && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCreatedAt = &last.CreatedAt
		page.NextNo = last.PayNo
	}
	return page, nil
}

type BizOrderDetail struct {
	BizNo           string    `json:"biz_no"`
	MerchantID      uint64    `json:"merchant_id"`
	MerchantOrderNo string    `json:"merchant_order_no"`
	Subject         string    `json:"subject"`
	Amount          int64     `json:"amount"`
	Currency        string    `json:"currency"`
	Status          string    `json:"status"`
	PaymentMethod   string    `json:"payment_method"`
	NotifyURL       string    `json:"notify_url"`
	ReturnURL       string    `json:"return_url"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
}

func (s Service) businessOrderDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		BizNo      string `json:"biz_no"`
		MerchantID uint64 `json:"merchant_id"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !orderCode.MatchString(q.BizNo) {
		return nil, rpcwire.Bad("invalid business order number")
	}
	var v BizOrderDetail
	err := s.DB.QueryRowContext(ctx, `SELECT b.biz_no,b.merchant_id,b.merchant_order_no,r.subject,b.amount,b.currency,b.status,r.payment_method,r.notify_url,r.return_url,r.expires_at,b.created_at
 FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no WHERE b.biz_no=? AND (?=0 OR b.merchant_id=?)`, q.BizNo, q.MerchantID, q.MerchantID).Scan(&v.BizNo, &v.MerchantID, &v.MerchantOrderNo, &v.Subject, &v.Amount, &v.Currency, &v.Status, &v.PaymentMethod, &v.NotifyURL, &v.ReturnURL, &v.ExpiresAt, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "business order not found")
	}
	return v, err
}

type PayOrderDetail struct {
	PayNo            string     `json:"pay_no"`
	BizNo            string     `json:"biz_no"`
	MerchantID       uint64     `json:"merchant_id"`
	ChannelID        uint64     `json:"channel_id"`
	AttemptNo        uint32     `json:"attempt_no"`
	Amount           int64      `json:"amount"`
	Currency         string     `json:"currency"`
	FeeBP            int        `json:"fee_bp"`
	ConfigVersion    uint64     `json:"config_version"`
	PluginCode       string     `json:"plugin_code"`
	Status           string     `json:"status"`
	ChannelTradeNo   string     `json:"channel_trade_no"`
	PresentationType string     `json:"presentation_type"`
	Presentation     string     `json:"presentation"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	PaidAt           *time.Time `json:"paid_at,omitempty"`
}

func (s Service) paymentOrderDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo      string `json:"pay_no"`
		MerchantID uint64 `json:"merchant_id"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !orderCode.MatchString(q.PayNo) {
		return nil, rpcwire.Bad("invalid payment number")
	}
	var v PayOrderDetail
	err := s.DB.QueryRowContext(ctx, `SELECT p.pay_no,p.biz_no,p.merchant_id,p.channel_id,p.attempt_no,p.amount,p.currency,p.fee_bp,p.config_version,t.plugin_code,p.status,COALESCE(p.channel_trade_no,''),COALESCE(t.presentation_type,''),COALESCE(t.presentation,''),p.created_at,t.updated_at,t.paid_at
 FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.pay_no=? AND (?=0 OR p.merchant_id=?)`, q.PayNo, q.MerchantID, q.MerchantID).Scan(&v.PayNo, &v.BizNo, &v.MerchantID, &v.ChannelID, &v.AttemptNo, &v.Amount, &v.Currency, &v.FeeBP, &v.ConfigVersion, &v.PluginCode, &v.Status, &v.ChannelTradeNo, &v.PresentationType, &v.Presentation, &v.CreatedAt, &v.UpdatedAt, &v.PaidAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "payment order not found")
	}
	return v, err
}

func (s Service) refundList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		ChannelID   uint64 `json:"channel_id"`
		FromDate    string `json:"from_date"`
		ToDate      string `json:"to_date"`
		Timezone    string `json:"timezone"`
		TimeBasis   string `json:"time_basis"`
		StatusGroup string `json:"status_group"`
		MerchantID  uint64 `json:"merchant_id"`
		BizNo       string `json:"biz_no"`
		Status      string `json:"status"`
		Limit       int    `json:"limit"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if q.BizNo != "" && !orderCode.MatchString(q.BizNo) {
		return nil, rpcwire.Bad("invalid business order number")
	}
	if q.Status != "" {
		switch q.Status {
		case "CREATED", "PROCESSING", "UNKNOWN", "PROVIDER_SUCCESS", "SUCCESS", "FAILED":
		default:
			return nil, rpcwire.Bad("invalid refund status")
		}
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	if q.Limit < 1 || q.Limit > 500 {
		return nil, rpcwire.Bad("limit must be between 1 and 500")
	}
	if q.TimeBasis != "" && q.TimeBasis != "created" && q.TimeBasis != "success" {
		return nil, rpcwire.Bad("invalid time_basis")
	}
	if q.StatusGroup != "" && q.StatusGroup != "processing" {
		return nil, rpcwire.Bad("invalid status_group")
	}
	from, to, err := dashboard.DateBounds(q.FromDate, q.ToDate, q.Timezone)
	if err != nil {
		return nil, err
	}
	column := "created_at"
	if q.TimeBasis == "success" {
		column = "success_at"
	}
	where := []string{"(?=0 OR merchant_id=?)", "(?=0 OR channel_id=?)", "(?='' OR biz_no=?)", "(?='' OR status=?)"}
	args := []any{q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID, q.BizNo, q.BizNo, q.Status, q.Status}
	if q.StatusGroup == "processing" {
		where = append(where, "status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS')")
	}
	if !from.IsZero() {
		where = append(where, column+">=?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, column+"<?")
		args = append(args, to)
	}
	args = append(args, q.Limit)
	rows, err := s.DB.QueryContext(ctx, `SELECT refund_no,merchant_refund_no,biz_no,pay_no,merchant_id,channel_id,amount,currency,status,COALESCE(provider_refund_no,''),created_at,updated_at FROM refund_order WHERE `+strings.Join(where, " AND ")+` ORDER BY created_at DESC,refund_no DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		MerchantName     string    `json:"merchant_name"`
		RefundNo         string    `json:"refund_no"`
		MerchantRefundNo string    `json:"merchant_refund_no"`
		BizNo            string    `json:"biz_no"`
		PayNo            string    `json:"pay_no"`
		MerchantID       uint64    `json:"merchant_id"`
		ChannelID        uint64    `json:"channel_id"`
		Amount           int64     `json:"amount"`
		Currency         string    `json:"currency"`
		Status           string    `json:"status"`
		ProviderRefundNo string    `json:"provider_refund_no"`
		CreatedAt        time.Time `json:"created_at"`
		UpdatedAt        time.Time `json:"updated_at"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.RefundNo, &v.MerchantRefundNo, &v.BizNo, &v.PayNo, &v.MerchantID, &v.ChannelID, &v.Amount, &v.Currency, &v.Status, &v.ProviderRefundNo, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if s.Runtime != nil && s.Runtime.Merchant.Conn != nil {
		merchantNames := map[uint64]string{}
		for i := range out {
			mid := out[i].MerchantID
			if _, ok := merchantNames[mid]; !ok {
				var m struct {
					Name string `json:"name"`
				}
				if err = s.Runtime.Merchant.Call(ctx, "merchant.get", map[string]uint64{"id": mid}, &m); err != nil {
					return nil, err
				}
				merchantNames[mid] = m.Name
			}
			out[i].MerchantName = merchantNames[mid]
		}
	}
	return out, nil
}

func (s Service) notifyList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		State      string `json:"state"`
		Limit      int    `json:"limit"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if q.State != "" && q.State != "PENDING" && q.State != "SUCCESS" && q.State != "EXHAUSTED" {
		return nil, rpcwire.Bad("invalid notification state")
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	if q.Limit < 1 || q.Limit > 500 {
		return nil, rpcwire.Bad("limit must be between 1 and 500")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT event_id,merchant_id,biz_no,state,attempts,next_at,last_http_status
 FROM merchant_notify_delivery WHERE (?=0 OR merchant_id=?) AND (?='' OR state=?) ORDER BY next_at DESC,event_id DESC LIMIT ?`, q.MerchantID, q.MerchantID, q.State, q.State, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		EventID        string    `json:"event_id"`
		MerchantID     uint64    `json:"merchant_id"`
		BizNo          string    `json:"biz_no"`
		State          string    `json:"state"`
		Attempts       uint32    `json:"attempts"`
		NextAt         time.Time `json:"next_at"`
		LastHTTPStatus int       `json:"last_http_status"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.EventID, &v.MerchantID, &v.BizNo, &v.State, &v.Attempts, &v.NextAt, &v.LastHTTPStatus); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
