package trade

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Manual operator query uses the same verified adapter and fact recorder as
// the worker, and competes for the same work lease. It never dispatches,
// reroutes, closes, releases a reservation, or accepts a client-supplied fact.
func (rt *Runtime) queryUpstream(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo      string `json:"pay_no"`
		ActorID    string `json:"actor_id"`
		Reason     string `json:"reason"`
		RequestKey string `json:"request_key"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	q.Reason = strings.TrimSpace(q.Reason)
	if !orderCode.MatchString(q.PayNo) || len(q.PayNo) > 64 || !notifyActorPattern.MatchString(q.ActorID) || !idemCode.MatchString(q.RequestKey) || q.Reason == "" || len(q.Reason) > 256 {
		return nil, rpcwire.Bad("invalid query request")
	}
	tx, e := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var biz string
	e = tx.QueryRowContext(ctx, "SELECT biz_no FROM pay_order WHERE pay_no=?", q.PayNo).Scan(&biz)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "payment not found")
	}
	if e != nil {
		return nil, e
	}
	var businessState string
	if e = tx.QueryRowContext(ctx, "SELECT status FROM biz_order WHERE biz_no=? FOR UPDATE", biz).Scan(&businessState); e != nil {
		return nil, e
	}
	var id uint64
	var oldActor, oldReason, outcome, providerState string
	e = tx.QueryRowContext(ctx, "SELECT id,actor_id,reason,outcome,provider_status FROM pay_query_audit WHERE pay_no=? AND request_key=?", q.PayNo, q.RequestKey).Scan(&id, &oldActor, &oldReason, &outcome, &providerState)
	if e == nil {
		if oldActor != q.ActorID || oldReason != q.Reason {
			return nil, status.Error(codes.AlreadyExists, "query request conflict")
		}
		return map[string]any{"outcome": outcome, "provider_status": providerState, "idempotent": true}, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return nil, e
	}
	a, e := attempt(ctx, tx, biz)
	if e != nil {
		return nil, e
	}
	if a.PayNo != q.PayNo || string(a.State) != "DISPATCHING" && string(a.State) != "PAYING" && string(a.State) != "UNKNOWN" {
		return nil, status.Error(codes.FailedPrecondition, "only current unresolved upstream attempt may be queried")
	}
	if _, e = tx.ExecContext(ctx, "INSERT IGNORE INTO trade_work_schedule(biz_no,next_at) VALUES(?,UTC_TIMESTAMP(6))", biz); e != nil {
		return nil, e
	}
	lease, e := tx.ExecContext(ctx, "UPDATE trade_work_schedule SET next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)) WHERE biz_no=? AND next_at<=UTC_TIMESTAMP(6)", biz)
	if e != nil {
		return nil, e
	}
	n, e := lease.RowsAffected()
	if e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, status.Error(codes.FailedPrecondition, "worker lease or query cooldown active; refresh later")
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO pay_query_audit(pay_no,actor_id,reason,request_key) VALUES(?,?,?,?)", q.PayNo, q.ActorID, q.Reason, q.RequestKey)
	if e != nil {
		return nil, e
	}
	rowID, e := res.LastInsertId()
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	callCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
	fact, callErr := rt.provider(callCtx, "exec.query", a.PayNo, nil, nil)
	cancel()
	finish, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finishCancel()
	outcome = "UNCONFIRMED"
	providerState = ""
	if callErr == nil {
		switch fact.Status {
		case contract.Success, contract.Closed, contract.Failed:
			providerState = string(fact.Status)
			if e = rt.record(finish, a, fact); e == nil {
				outcome = "RECORDED"
			}
		default:
			outcome = "NO_TERMINAL_FACT"
		}
	}
	// Keep the lease on uncertain results. The regular worker resumes after
	// the lease deadline; never overwrite its later claim.
	if _, e = rt.DB.ExecContext(finish, "UPDATE pay_query_audit SET outcome=?,provider_status=?,completed_at=UTC_TIMESTAMP(6) WHERE id=?", outcome, providerState, rowID); e != nil {
		return nil, e
	}
	return map[string]any{"outcome": outcome, "provider_status": providerState, "idempotent": false}, nil
}

func (s Service) paymentQueryAudit(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		PayNo string `json:"pay_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !orderCode.MatchString(q.PayNo) || len(q.PayNo) > 64 {
		return nil, rpcwire.Bad("invalid payment number")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,actor_id,reason,outcome,provider_status,created_at,completed_at FROM pay_query_audit WHERE pay_no=? ORDER BY id DESC LIMIT 200", q.PayNo)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uint64
		var actor, reason, outcome, provider string
		var created time.Time
		var completed *time.Time
		if e = rows.Scan(&id, &actor, &reason, &outcome, &provider, &created, &completed); e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"id": id, "actor_id": actor, "reason": reason, "outcome": outcome, "provider_status": provider, "created_at": created, "completed_at": completed})
	}
	return out, rows.Err()
}
