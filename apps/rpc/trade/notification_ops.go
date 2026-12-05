package trade

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	notifyEventIDPattern = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,64}$`)
	notifyActorPattern   = regexp.MustCompile(`^admin_[0-9]{1,20}$`)
)

type NotifyRetryRequest struct {
	EventID    string `json:"event_id"`
	ActorID    string `json:"actor_id"`
	RequestKey string `json:"request_key"`
	Reason     string `json:"reason"`
}

func (s Service) retryNotification(ctx context.Context, raw []byte) (any, error) {
	var q NotifyRetryRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	q.Reason = strings.TrimSpace(q.Reason)
	if !notifyEventIDPattern.MatchString(q.EventID) || !notifyActorPattern.MatchString(q.ActorID) || !idemCode.MatchString(q.RequestKey) || q.Reason == "" || len(q.Reason) > 256 {
		return nil, rpcwire.Bad("invalid notification retry request")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var state string
	err = tx.QueryRowContext(ctx, "SELECT state FROM merchant_notify_delivery WHERE event_id=? FOR UPDATE", q.EventID).Scan(&state)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "notification delivery not found")
	}
	if err != nil {
		return nil, err
	}
	var oldActor, oldReason string
	err = tx.QueryRowContext(ctx, "SELECT actor_id,reason FROM merchant_notify_retry_audit WHERE event_id=? AND request_key=?", q.EventID, q.RequestKey).Scan(&oldActor, &oldReason)
	if err == nil {
		if oldActor != q.ActorID || oldReason != q.Reason {
			return nil, status.Error(codes.AlreadyExists, "notification retry idempotency conflict")
		}
		return map[string]any{"status": state, "idempotent": true}, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	if state != "EXHAUSTED" {
		return nil, status.Error(codes.FailedPrecondition, "only exhausted notifications can be manually retried")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO merchant_notify_retry_audit(event_id,actor_id,request_key,reason) VALUES(?,?,?,?)", q.EventID, q.ActorID, q.RequestKey, q.Reason); err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, "UPDATE merchant_notify_delivery SET state='PENDING',attempts=0,next_at=UTC_TIMESTAMP(6),last_http_status=0 WHERE event_id=? AND state='EXHAUSTED'", q.EventID)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, status.Error(codes.Aborted, "notification state changed; reload")
	}
	return map[string]any{"status": "PENDING", "idempotent": false}, tx.Commit()
}

func (s Service) notificationRetryHistory(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		EventID string `json:"event_id"`
		Limit   int    `json:"limit"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !notifyEventIDPattern.MatchString(q.EventID) {
		return nil, rpcwire.Bad("invalid event_id")
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 200 {
		return nil, rpcwire.Bad("limit must be between 1 and 200")
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT actor_id,request_key,reason,created_at FROM merchant_notify_retry_audit WHERE event_id=? ORDER BY id DESC LIMIT ?", q.EventID, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		ActorID    string    `json:"actor_id"`
		RequestKey string    `json:"request_key"`
		Reason     string    `json:"reason"`
		CreatedAt  time.Time `json:"created_at"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.ActorID, &v.RequestKey, &v.Reason, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
