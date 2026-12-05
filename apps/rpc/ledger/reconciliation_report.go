package ledger

import (
	"context"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) reconciliationCaseReport(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		caseActor
		FromDate string `json:"from_date"`
		ToDate   string `json:"to_date"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	var from, to time.Time
	var err error
	if q.FromDate != "" {
		from, err = time.Parse("2006-01-02", q.FromDate)
		if err != nil {
			return nil, rpcwire.Bad("invalid from_date")
		}
	}
	if q.ToDate != "" {
		to, err = time.Parse("2006-01-02", q.ToDate)
		if err != nil {
			return nil, rpcwire.Bad("invalid to_date")
		}
	}
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		return nil, rpcwire.Bad("to_date precedes from_date")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT DATE(created_at),COUNT(*),
 SUM(status='RESOLVED'),SUM(status='PENDING_APPROVAL'),
 SUM(status<>'RESOLVED' AND updated_at<UTC_TIMESTAMP(6)-INTERVAL 60 MINUTE),
 COALESCE(AVG(IF(resolved_at IS NULL,NULL,TIMESTAMPDIFF(SECOND,created_at,resolved_at))),0)
 FROM ledger_reconciliation_case
 WHERE (?='' OR DATE(created_at)>=?) AND (?='' OR DATE(created_at)<=?)
 GROUP BY DATE(created_at) ORDER BY DATE(created_at) DESC LIMIT 90`, q.FromDate, q.FromDate, q.ToDate, q.ToDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type daily struct {
		Date                 time.Time `json:"date"`
		Created              int64     `json:"created"`
		Resolved             int64     `json:"resolved"`
		PendingApproval      int64     `json:"pending_approval"`
		Overdue              int64     `json:"overdue"`
		AvgResolutionSeconds float64   `json:"avg_resolution_seconds"`
	}
	out := []daily{}
	for rows.Next() {
		var v daily
		if err = rows.Scan(&v.Date, &v.Created, &v.Resolved, &v.PendingApproval, &v.Overdue, &v.AvgResolutionSeconds); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
