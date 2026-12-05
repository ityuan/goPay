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

var exceptionKey = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,128}$`)

func exceptionTransition(state, action, assignee, actor string) (string, string, bool) {
	switch action {
	case "claim":
		if state == "OPEN" || state == "ESCALATED" {
			return "INVESTIGATING", actor, true
		}
	case "note":
		if state == "INVESTIGATING" && assignee == actor {
			return state, assignee, true
		}
	case "escalate":
		if state == "INVESTIGATING" && assignee == actor {
			return "ESCALATED", assignee, true
		}
	case "review":
		if state == "ESCALATED" && assignee != actor {
			return "REVIEWED", assignee, true
		}
	case "reopen":
		if state == "REVIEWED" {
			return "OPEN", "", true
		}
	}
	return state, assignee, false
}

func (s Service) exceptionProcess(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		EventKey   string `json:"event_key"`
		Action     string `json:"action"`
		Reason     string `json:"reason"`
		ActorID    string `json:"actor_id"`
		RequestKey string `json:"request_key"`
		Version    uint64 `json:"version"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	q.Reason = strings.TrimSpace(q.Reason)
	if !exceptionKey.MatchString(q.EventKey) || !notifyActorPattern.MatchString(q.ActorID) || !idemCode.MatchString(q.RequestKey) || q.Reason == "" || len(q.Reason) > 512 {
		return nil, rpcwire.Bad("invalid exception command")
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var key string
	if e = tx.QueryRowContext(ctx, "SELECT event_key FROM trade_exception WHERE event_key=? FOR UPDATE", q.EventKey).Scan(&key); e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "exception not found")
	}
	if e != nil {
		return nil, e
	}
	var actor, action, reason, result string
	var resultVersion uint64
	e = tx.QueryRowContext(ctx, "SELECT actor_id,action,reason,to_state,resulting_version FROM trade_exception_case_event WHERE event_key=? AND request_key=?", key, q.RequestKey).Scan(&actor, &action, &reason, &result, &resultVersion)
	if e == nil {
		if actor != q.ActorID || action != q.Action || reason != q.Reason || resultVersion != q.Version+1 {
			return nil, status.Error(codes.AlreadyExists, "exception request conflict")
		}
		return map[string]any{"state": result, "version": resultVersion}, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return nil, e
	}
	var state, assignee string
	var version uint64
	e = tx.QueryRowContext(ctx, "SELECT state,assignee,version FROM trade_exception_case WHERE event_key=?", key).Scan(&state, &assignee, &version)
	if e == sql.ErrNoRows {
		state = "OPEN"
		version = 0
	} else if e != nil {
		return nil, e
	}
	if version != q.Version {
		return nil, status.Error(codes.Aborted, "case changed; reload")
	}
	next, who, ok := exceptionTransition(state, q.Action, assignee, q.ActorID)
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, "invalid case transition or reviewer")
	}
	if version == 0 {
		_, e = tx.ExecContext(ctx, "INSERT INTO trade_exception_case(event_key,state,version,assignee) VALUES(?,?,1,?)", key, next, who)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE trade_exception_case SET state=?,version=version+1,assignee=? WHERE event_key=?", next, who, key)
	}
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO trade_exception_case_event(event_key,request_key,actor_id,action,reason,from_state,to_state,resulting_version) VALUES(?,?,?,?,?,?,?,?)", key, q.RequestKey, q.ActorID, q.Action, q.Reason, state, next, version+1); e != nil {
		return nil, e
	}
	return map[string]any{"state": next, "version": version + 1}, tx.Commit()
}

func (s Service) exceptionDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		EventKey string `json:"event_key"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !exceptionKey.MatchString(q.EventKey) {
		return nil, rpcwire.Bad("invalid event key")
	}
	var no, reason, state, assignee, payState string
	var version uint64
	e := s.DB.QueryRowContext(ctx, "SELECT x.pay_no,x.reason,COALESCE(c.state,'OPEN'),COALESCE(c.assignee,''),COALESCE(c.version,0),p.status FROM trade_exception x JOIN pay_order p ON p.pay_no=x.pay_no LEFT JOIN trade_exception_case c ON c.event_key=x.event_key WHERE x.event_key=?", q.EventKey).Scan(&no, &reason, &state, &assignee, &version, &payState)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "exception not found")
	}
	if e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,actor_id,action,reason,from_state,to_state,created_at FROM trade_exception_case_event WHERE event_key=? ORDER BY id DESC LIMIT 200", q.EventKey)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	events := []map[string]any{}
	for rows.Next() {
		var id uint64
		var actor, action, reason, from, to string
		var at time.Time
		if e = rows.Scan(&id, &actor, &action, &reason, &from, &to, &at); e != nil {
			return nil, e
		}
		events = append(events, map[string]any{"id": id, "actor_id": actor, "action": action, "reason": reason, "from_state": from, "to_state": to, "created_at": at})
	}
	return map[string]any{"pay_no": no, "reason": reason, "state": state, "assignee": assignee, "version": version, "payment_status": payState, "events": events}, rows.Err()
}
