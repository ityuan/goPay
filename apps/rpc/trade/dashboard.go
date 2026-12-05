package trade

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

// Values are strings for money: aggregate amounts can exceed JavaScript's safe integer range.
func dashboardRows(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]map[string]any, error) {
	rows, e := tx.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	columns, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if e = rows.Scan(pointers...); e != nil {
			return nil, e
		}
		row := map[string]any{}
		for i, key := range columns {
			v := values[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			row[key] = v
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s Service) dashboard(ctx context.Context, raw []byte) (any, error) {
	var q dashboard.Query
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.AsOf.IsZero() {
		q.AsOf = time.Now().UTC()
	}
	w, e := q.Window()
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	scope := ` AND (?=0 OR p.merchant_id=?) AND (?=0 OR p.channel_id=?)`
	filters := []any{q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID}
	metrics := func(from, to time.Time) (map[string]any, error) {
		rows, e := dashboardRows(ctx, tx, `SELECT COUNT(*) count,CAST(COALESCE(SUM(p.amount),0) AS CHAR) amount,COUNT(DISTINCT p.merchant_id) active_merchants FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.status='SUCCESS' AND t.paid_at>=? AND t.paid_at<?`+scope, append([]any{from, to}, filters...)...)
		if e != nil {
			return nil, e
		}
		return rows[0], nil
	}
	current, e := metrics(w.Start, w.End)
	if e != nil {
		return nil, e
	}
	previous, e := metrics(w.PreviousStart, w.PreviousEnd)
	if e != nil {
		return nil, e
	}
	// Completion uses business orders, not the number of retry attempts.
	completion, e := dashboardRows(ctx, tx, `SELECT COUNT(*) total,COALESCE(SUM(b.status='SUCCESS'),0) succeeded FROM biz_order b WHERE b.created_at>=? AND b.created_at<? AND (?=0 OR b.merchant_id=?) AND (?=0 OR EXISTS(SELECT 1 FROM pay_order p WHERE p.biz_no=b.biz_no AND p.channel_id=?))`, w.Start, w.End, q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID)
	if e != nil {
		return nil, e
	}
	group := `DATE_FORMAT(DATE_ADD(t.paid_at,INTERVAL 8 HOUR),'%Y-%m-%d')`
	if w.Hourly {
		group = `DATE_FORMAT(DATE_ADD(t.paid_at,INTERVAL 8 HOUR),'%Y-%m-%d %H:00')`
	}
	trend := func(from, to time.Time) ([]map[string]any, error) {
		return dashboardRows(ctx, tx, `SELECT `+group+` bucket,COUNT(*) count,CAST(COALESCE(SUM(p.amount),0) AS CHAR) amount FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.status='SUCCESS' AND t.paid_at>=? AND t.paid_at<?`+scope+` GROUP BY bucket ORDER BY bucket`, append([]any{from, to}, filters...)...)
	}
	points, e := trend(w.Start, w.End)
	if e != nil {
		return nil, e
	}
	priorPoints, e := trend(w.PreviousStart, w.PreviousEnd)
	if e != nil {
		return nil, e
	}
	methods, e := dashboardRows(ctx, tx, `SELECT r.payment_method,COUNT(*) count,CAST(COALESCE(SUM(p.amount),0) AS CHAR) amount FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no JOIN biz_order_request r ON r.biz_no=p.biz_no WHERE p.status='SUCCESS' AND t.paid_at>=? AND t.paid_at<?`+scope+` GROUP BY r.payment_method ORDER BY SUM(p.amount) DESC`, append([]any{w.Start, w.End}, filters...)...)
	if e != nil {
		return nil, e
	}
	channels := []map[string]any{}
	channelMoney := []map[string]any{}
	if q.Channels {
		channels, e = dashboardRows(ctx, tx, `SELECT p.channel_id,
 COALESCE(SUM(p.created_at>=w.start_at AND p.created_at<w.end_at),0) attempts,
 COALESCE(SUM(p.created_at>=w.start_at AND p.created_at<w.end_at AND p.status='SUCCESS'),0) successful_attempts,
 COALESCE(SUM(p.created_at>=w.start_at AND p.created_at<w.end_at AND p.status='UNKNOWN'),0) unknown_attempts,
 COALESCE(SUM(p.status='SUCCESS' AND t.paid_at>=w.start_at AND t.paid_at<w.end_at),0) count,
 CAST(COALESCE(SUM(CASE WHEN p.status='SUCCESS' AND t.paid_at>=w.start_at AND t.paid_at<w.end_at THEN p.amount ELSE 0 END),0) AS CHAR) amount
 FROM pay_order p
 JOIN (SELECT pay_no FROM pay_order WHERE created_at>=? AND created_at<? UNION SELECT pay_no FROM pay_attempt_runtime WHERE paid_at>=? AND paid_at<?) candidates ON candidates.pay_no=p.pay_no
 LEFT JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no CROSS JOIN (SELECT CAST(? AS DATETIME(6)) start_at,CAST(? AS DATETIME(6)) end_at) w
 WHERE 1=1`+scope+` GROUP BY p.channel_id ORDER BY SUM(CASE WHEN p.status='SUCCESS' AND t.paid_at>=w.start_at AND t.paid_at<w.end_at THEN p.amount ELSE 0 END) DESC,attempts DESC,p.channel_id LIMIT 20`, append([]any{w.Start, w.End, w.Start, w.End, w.Start, w.End}, filters...)...)
		if e != nil {
			return nil, e
		}
		channelMoney = channels
	}
	todos := map[string]any{}
	todoMID, todoCID := q.MerchantID, q.ChannelID
	if q.GlobalTodos {
		todoMID, todoCID = 0, 0
	}
	todoScope := []any{todoMID, todoMID, todoCID, todoCID}
	count := func(key, query string, args ...any) error {
		var n int64
		if e := tx.QueryRowContext(ctx, query, args...).Scan(&n); e != nil {
			return e
		}
		todos[key] = n
		return nil
	}
	if q.Orders {
		if e = count("payments", `SELECT COUNT(*) FROM biz_order b WHERE b.status='UNKNOWN' AND (?=0 OR b.merchant_id=?) AND (?=0 OR EXISTS(SELECT 1 FROM pay_order p WHERE p.biz_no=b.biz_no AND p.channel_id=?))`, todoScope...); e != nil {
			return nil, e
		}
	}
	if q.Refunds {
		if e = count("refunds", `SELECT COUNT(*) FROM refund_order r WHERE r.status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS') AND (?=0 OR r.merchant_id=?) AND (?=0 OR r.channel_id=?)`, todoMID, todoMID, todoCID, todoCID); e != nil {
			return nil, e
		}
	}
	if q.Notifications {
		if e = count("notifications", `SELECT COUNT(*) FROM merchant_notify_delivery n WHERE n.state='EXHAUSTED' AND (?=0 OR n.merchant_id=?) AND (?=0 OR EXISTS(SELECT 1 FROM pay_order p WHERE p.biz_no=n.biz_no AND p.channel_id=?))`, todoMID, todoMID, todoCID, todoCID); e != nil {
			return nil, e
		}
	}
	if q.Transfers {
		state := `state='REQUESTED'`
		if todoMID > 0 {
			state = `state IN ('REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN')`
		}
		if e = count("transfers", `SELECT COUNT(*) FROM trade_transfer_request WHERE `+state+` AND (?=0 OR merchant_id=?) AND (?=0 OR channel_id=?)`, todoMID, todoMID, todoCID, todoCID); e != nil {
			return nil, e
		}
	}
	var refunds, previousRefunds any
	if q.Refunds {
		loadRefund := func(from, to time.Time) (any, error) {
			r, e := dashboardRows(ctx, tx, `SELECT COUNT(*) count,CAST(COALESCE(SUM(amount),0) AS CHAR) amount FROM refund_order WHERE status='SUCCESS' AND success_at>=? AND success_at<? AND (?=0 OR merchant_id=?) AND (?=0 OR channel_id=?)`, from, to, q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID)
			if e != nil {
				return nil, e
			}
			return r[0], nil
		}
		refunds, e = loadRefund(w.Start, w.End)
		if e != nil {
			return nil, e
		}
		previousRefunds, e = loadRefund(w.PreviousStart, w.PreviousEnd)
		if e != nil {
			return nil, e
		}
	}
	recent := []map[string]any{}
	if q.Orders {
		recent, e = dashboardRows(ctx, tx, `SELECT b.biz_no,b.merchant_order_no,b.merchant_id,b.status,b.created_at,CAST(b.amount AS CHAR) amount,r.payment_method,COALESCE(p.pay_no,'') pay_no,COALESCE(p.channel_id,0) channel_id,CAST(CASE WHEN p.fee_bp IS NOT NULL THEN (b.amount DIV 10000)*p.fee_bp+((b.amount MOD 10000)*p.fee_bp DIV 10000) ELSE NULL END AS CHAR) fee_amount FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no LEFT JOIN pay_order p ON p.pay_no=(SELECT px.pay_no FROM pay_order px WHERE px.biz_no=b.biz_no ORDER BY (px.status='SUCCESS') DESC,px.attempt_no DESC LIMIT 1) WHERE b.created_at>=? AND b.created_at<? AND (?=0 OR b.merchant_id=?) AND (?=0 OR p.channel_id=?) ORDER BY b.created_at DESC,b.biz_no DESC LIMIT 5`, w.Start, w.End, q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID)
		if e != nil {
			return nil, e
		}
	}
	ranking := []map[string]any{}
	if q.Ranking {
		ranking, e = dashboardRows(ctx, tx, `SELECT p.merchant_id,COUNT(*) count,CAST(SUM(p.amount) AS CHAR) amount FROM pay_order p JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.status='SUCCESS' AND t.paid_at>=? AND t.paid_at<?`+scope+` GROUP BY p.merchant_id ORDER BY SUM(p.amount) DESC,p.merchant_id LIMIT 5`, append([]any{w.Start, w.End}, filters...)...)
		if e != nil {
			return nil, e
		}
	}
	var missing int64
	if e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pay_order p LEFT JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE p.status='SUCCESS' AND t.paid_at IS NULL`+scope, filters...).Scan(&missing); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"current": current, "previous": previous, "completion": completion[0], "refunds": refunds, "previous_refunds": previousRefunds, "trend": points, "previous_trend": priorPoints, "methods": methods, "channels": channels, "channel_amounts": channelMoney, "todos": todos, "recent": recent, "ranking": ranking, "unrecorded_success_times": missing, "as_of": q.AsOf, "hourly": w.Hourly, "from_date": w.Start.In(dashboard.Zone).Format("2006-01-02"), "to_date": w.Start.In(dashboard.Zone).AddDate(0, 0, w.Days-1).Format("2006-01-02"), "start": w.Start, "end": w.End, "previous_start": w.PreviousStart, "previous_end": w.PreviousEnd, "timezone": "Asia/Shanghai", "range_label": fmt.Sprintf("%d日", w.Days)}, nil
}
