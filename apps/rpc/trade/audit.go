package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

func auditHash(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func appendPayEvent(ctx context.Context, tx *sql.Tx, no, from, to, event string) error {
	_, e := tx.ExecContext(ctx, "INSERT INTO pay_state_event(pay_no,from_state,to_state,event_type) VALUES(?,?,?,?)", no, from, to, event)
	return e
}

func (s Service) paymentEvents(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo string `json:"pay_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(q.PayNo) || len(q.PayNo) > 64 {
		return nil, rpcwire.Bad("invalid payment number")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,from_state,to_state,event_type,created_at FROM pay_state_event WHERE pay_no=? ORDER BY id LIMIT 500", q.PayNo)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uint64
		var from, to, event string
		var at time.Time
		if e = rows.Scan(&id, &from, &to, &event, &at); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"id": id, "from_state": from, "to_state": to, "event_type": event, "created_at": at})
	}
	return out, rows.Err()
}

func (s Service) callbackAudit(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo   string `json:"pay_no"`
		Outcome string `json:"outcome"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.PayNo != "" && (!orderCode.MatchString(q.PayNo) || len(q.PayNo) > 64) {
		return nil, rpcwire.Bad("invalid payment number")
	}
	if q.Outcome != "" && q.Outcome != "RECEIVED" && q.Outcome != "ACCEPTED" && q.Outcome != "REJECTED" {
		return nil, rpcwire.Bad("invalid outcome")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,pay_no,body_sha256,body_size,outcome,result_code,received_at,completed_at FROM provider_callback_audit WHERE (?='' OR pay_no=?) AND (?='' OR outcome=?) ORDER BY id DESC LIMIT 200", q.PayNo, q.PayNo, q.Outcome, q.Outcome)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, size uint64
		var no, hash, outcome, code string
		var received time.Time
		var completed *time.Time
		if e = rows.Scan(&id, &no, &hash, &size, &outcome, &code, &received, &completed); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"id": id, "pay_no": no, "body_sha256": hash, "body_size": size, "outcome": outcome, "result_code": code, "received_at": received, "completed_at": completed})
	}
	return out, rows.Err()
}

func (s Service) notificationAttempts(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		EventID string `json:"event_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !notifyEventIDPattern.MatchString(q.EventID) {
		return nil, rpcwire.Bad("invalid event_id")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,attempt_no,destination_host,body_sha256,body_size,http_status,result_code,resulting_state,duration_ms,created_at FROM merchant_notify_attempt WHERE event_id=? ORDER BY id DESC LIMIT 200", q.EventID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, no, size, duration uint64
		var host, hash, code, state string
		var httpStatus int
		var at time.Time
		if e = rows.Scan(&id, &no, &host, &hash, &size, &httpStatus, &code, &state, &duration, &at); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"id": id, "attempt_no": no, "destination_host": host, "body_sha256": hash, "body_size": size, "http_status": httpStatus, "result_code": code, "resulting_state": state, "duration_ms": duration, "created_at": at})
	}
	return out, rows.Err()
}

func (s Service) exceptionList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo string `json:"pay_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.PayNo != "" && !orderCode.MatchString(q.PayNo) {
		return nil, rpcwire.Bad("invalid payment number")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT x.event_key,x.pay_no,x.reason,x.created_at,p.biz_no,p.merchant_id,p.status,COALESCE(c.state,'OPEN'),COALESCE(c.version,0),COALESCE(c.assignee,'') FROM trade_exception x JOIN pay_order p ON p.pay_no=x.pay_no LEFT JOIN trade_exception_case c ON c.event_key=x.event_key WHERE (?='' OR x.pay_no=?) ORDER BY x.created_at DESC,x.event_key DESC LIMIT 200", q.PayNo, q.PayNo)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, no, reason, biz, state, caseState, assignee string
		var mid, version uint64
		var at time.Time
		if e = rows.Scan(&key, &no, &reason, &at, &biz, &mid, &state, &caseState, &version, &assignee); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"event_key": key, "pay_no": no, "reason": reason, "created_at": at, "biz_no": biz, "merchant_id": mid, "status": state, "case_state": caseState, "version": version, "assignee": assignee})
	}
	return out, rows.Err()
}
