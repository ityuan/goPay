package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type caseActor struct {
	ActorID     string   `json:"actor_id"`
	Permissions []string `json:"permissions"`
}

func (a caseActor) require(permission string) error {
	if !code.MatchString(a.ActorID) {
		return status.Error(codes.Unauthenticated, "authenticated operator identity required")
	}
	for _, p := range a.Permissions {
		if p == permission || p == "ledger.reconcile.case.admin" || (p == "ledger.adjustment.admin" && strings.HasPrefix(permission, "ledger.adjustment.")) {
			return nil
		}
	}
	return status.Error(codes.PermissionDenied, "operator lacks required permission")
}

type caseRequest struct {
	caseActor
	RequestKey      string `json:"request_key"`
	CaseNo          string `json:"case_no"`
	ExpectedVersion uint64 `json:"expected_version"`
	Reason          string `json:"reason"`
}

type caseItem struct {
	CaseNo               string       `json:"case_no"`
	RunNo                string       `json:"run_no"`
	ReconciliationItemID uint64       `json:"reconciliation_item_id"`
	ChannelID            uint64       `json:"channel_id"`
	StatementDate        time.Time    `json:"statement_date"`
	EventType            string       `json:"event_type"`
	ExternalRef          string       `json:"external_ref"`
	PayNo                string       `json:"pay_no"`
	ExpectedAmount       int64        `json:"expected_amount"`
	ActualAmount         int64        `json:"actual_amount"`
	Currency             string       `json:"currency"`
	SourceState          string       `json:"source_state"`
	Status               string       `json:"status"`
	AssigneeID           string       `json:"assignee_id"`
	ResolutionType       string       `json:"resolution_type"`
	ResolutionNote       string       `json:"resolution_note"`
	Version              uint64       `json:"version"`
	CreatedAt            time.Time    `json:"created_at"`
	UpdatedAt            time.Time    `json:"updated_at"`
	ResolvedAt           sql.NullTime `json:"-"`
}

func validRequestKey(v string) bool { return code.MatchString(v) }
func (s Service) handleReconciliationCase(ctx context.Context, action string, raw []byte) (any, error) {
	switch action {
	case "ledger.reconcile.case.create-from-item":
		return s.createReconciliationCase(ctx, raw)
	case "ledger.reconcile.case.list":
		return s.listReconciliationCases(ctx, raw)
	case "ledger.reconcile.case.metrics":
		return s.reconciliationCaseMetrics(ctx, raw)
	case "ledger.reconcile.case.report":
		return s.reconciliationCaseReport(ctx, raw)
	case "ledger.reconcile.case.get":
		return s.getReconciliationCase(ctx, raw)
	case "ledger.reconcile.case.assign":
		return s.mutateReconciliationCase(ctx, raw, "ASSIGN")
	case "ledger.reconcile.case.add-note":
		return s.mutateReconciliationCase(ctx, raw, "NOTE")
	case "ledger.reconcile.case.submit-approval":
		return s.mutateReconciliationCase(ctx, raw, "SUBMIT_APPROVAL")
	case "ledger.reconcile.case.approve":
		return s.mutateReconciliationCase(ctx, raw, "APPROVE")
	case "ledger.reconcile.case.reject":
		return s.mutateReconciliationCase(ctx, raw, "REJECT")
	case "ledger.reconcile.case.resolve":
		return s.mutateReconciliationCase(ctx, raw, "RESOLVE")
	case "ledger.reconcile.case.reopen":
		return s.mutateReconciliationCase(ctx, raw, "REOPEN")
	case "ledger.reconcile.case.add-evidence":
		return s.addReconciliationEvidence(ctx, raw)
	case "ledger.reconcile.case.events":
		return s.listReconciliationCaseEvents(ctx, raw)
	case "ledger.reconcile.case.evidence":
		return s.listReconciliationEvidence(ctx, raw)
	default:
		return nil, status.Error(codes.Unimplemented, "unknown reconciliation case action")
	}
}

func (s Service) createReconciliationCase(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		caseActor
		RunNo  string `json:"run_no"`
		ItemID uint64 `json:"reconciliation_item_id"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.create"); err != nil {
		return nil, err
	}
	if !code.MatchString(q.RunNo) || q.ItemID == 0 {
		return nil, rpcwire.Bad("run number and reconciliation item are required")
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var item caseItem
	item.RunNo = q.RunNo
	item.ReconciliationItemID = q.ItemID
	err = tx.QueryRowContext(ctx, `SELECT r.channel_id,r.statement_date,i.event_type,i.external_ref,
		i.pay_no,i.expected_amount,i.actual_amount,i.currency,i.state
		FROM ledger_reconciliation_run r JOIN ledger_reconciliation_item i ON i.run_no=r.run_no
		WHERE r.run_no=? AND i.id=? FOR UPDATE`, q.RunNo, q.ItemID).Scan(
		&item.ChannelID, &item.StatementDate, &item.EventType, &item.ExternalRef, &item.PayNo,
		&item.ExpectedAmount, &item.ActualAmount, &item.Currency, &item.SourceState)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "reconciliation item not found")
	}
	if err != nil {
		return nil, err
	}
	if item.SourceState == "MATCHED" {
		return nil, status.Error(codes.FailedPrecondition, "matched item cannot create an exception case")
	}

	var existing string
	err = tx.QueryRowContext(ctx, "SELECT case_no FROM ledger_reconciliation_case WHERE run_no=? AND reconciliation_item_id=? FOR UPDATE", q.RunNo, q.ItemID).Scan(&existing)
	if err == nil {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"case_no": existing, "idempotent": true}, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	caseNo, err := randomNo("RC")
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_case
		(case_no,run_no,reconciliation_item_id,channel_id,statement_date,event_type,external_ref,
		pay_no,expected_amount,actual_amount,currency,source_state,status)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'OPEN')`,
		caseNo, item.RunNo, item.ReconciliationItemID, item.ChannelID, item.StatementDate.Format("2006-01-02"),
		item.EventType, item.ExternalRef, item.PayNo, item.ExpectedAmount, item.ActualAmount, item.Currency, item.SourceState)
	if err != nil {
		return nil, err
	}
	createKey := sha256.Sum256([]byte(q.RunNo + ":" + fmt.Sprint(q.ItemID)))
	if err = insertCaseEvent(ctx, tx, caseNo, "CREATED", "", "OPEN", q.ActorID,
		"Created from reconciliation item", "create:"+hex.EncodeToString(createKey[:]), 1); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"case_no": caseNo, "status": "OPEN", "version": uint64(1)}, nil
}

func insertCaseEvent(ctx context.Context, tx *sql.Tx, caseNo, action, from, to, actor, reason, requestKey string, version uint64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_case_event
		(case_no,action,from_status,to_status,actor_id,reason,request_key,case_version)
		VALUES(?,?,?,?,?,?,?,?)`, caseNo, action, from, to, actor, reason, requestKey, version)
	return err
}

func (s Service) listReconciliationCases(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		caseActor
		Status     string `json:"status"`
		AssigneeID string `json:"assignee_id"`
		Limit      int    `json:"limit"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT case_no,run_no,reconciliation_item_id,channel_id,
		statement_date,event_type,external_ref,pay_no,expected_amount,actual_amount,currency,
		source_state,status,assignee_id,resolution_type,resolution_note,version,created_at,updated_at,resolved_at
		FROM ledger_reconciliation_case WHERE (?='' OR status=? OR (?='UNRESOLVED' AND status<>'RESOLVED')) AND (?='' OR assignee_id=?)
		ORDER BY updated_at DESC,id DESC LIMIT ?`, q.Status, q.Status, q.Status, q.AssigneeID, q.AssigneeID, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []caseItem{}
	for rows.Next() {
		var v caseItem
		if err = rows.Scan(&v.CaseNo, &v.RunNo, &v.ReconciliationItemID, &v.ChannelID, &v.StatementDate,
			&v.EventType, &v.ExternalRef, &v.PayNo, &v.ExpectedAmount, &v.ActualAmount, &v.Currency,
			&v.SourceState, &v.Status, &v.AssigneeID, &v.ResolutionType, &v.ResolutionNote, &v.Version,
			&v.CreatedAt, &v.UpdatedAt, &v.ResolvedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanReconciliationCase(row interface{ Scan(...any) error }) (caseItem, error) {
	var v caseItem
	err := row.Scan(&v.CaseNo, &v.RunNo, &v.ReconciliationItemID, &v.ChannelID, &v.StatementDate,
		&v.EventType, &v.ExternalRef, &v.PayNo, &v.ExpectedAmount, &v.ActualAmount, &v.Currency,
		&v.SourceState, &v.Status, &v.AssigneeID, &v.ResolutionType, &v.ResolutionNote, &v.Version,
		&v.CreatedAt, &v.UpdatedAt, &v.ResolvedAt)
	return v, err
}

const reconciliationCaseColumns = `case_no,run_no,reconciliation_item_id,channel_id,statement_date,
	event_type,external_ref,pay_no,expected_amount,actual_amount,currency,source_state,status,
	assignee_id,resolution_type,resolution_note,version,created_at,updated_at,resolved_at`

func (s Service) getReconciliationCase(ctx context.Context, raw []byte) (any, error) {
	var q caseRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	if !code.MatchString(q.CaseNo) {
		return nil, rpcwire.Bad("invalid case number")
	}
	v, err := scanReconciliationCase(s.DB.QueryRowContext(ctx, "SELECT "+reconciliationCaseColumns+" FROM ledger_reconciliation_case WHERE case_no=?", q.CaseNo))
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "case not found")
	}
	return v, err
}

func caseEventAction(action string) string {
	switch action {
	case "ASSIGN":
		return "ASSIGNED"
	case "NOTE":
		return "NOTE"
	case "SUBMIT_APPROVAL":
		return "SUBMITTED_FOR_APPROVAL"
	case "APPROVE":
		return "APPROVED"
	case "REJECT":
		return "REJECTED"
	case "RESOLVE":
		return "RESOLVED"
	case "REOPEN":
		return "REOPENED"
	}
	return action
}

func caseEventReplay(ctx context.Context, tx *sql.Tx, caseNo, requestKey, actorID, expectedAction string) (any, bool, error) {
	var oldActor, oldAction, oldStatus, oldReason string
	var oldVersion uint64
	err := tx.QueryRowContext(ctx, `SELECT actor_id,action,to_status,reason,case_version
		FROM ledger_reconciliation_case_event WHERE case_no=? AND request_key=? FOR UPDATE`,
		caseNo, requestKey).Scan(&oldActor, &oldAction, &oldStatus, &oldReason, &oldVersion)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if oldActor != actorID || oldAction != expectedAction {
		return nil, false, status.Error(codes.AlreadyExists, "request key already used for a different operation")
	}
	return map[string]any{"case_no": caseNo, "status": oldStatus, "version": oldVersion, "reason": oldReason, "idempotent": true}, true, nil
}

func (s Service) mutateReconciliationCase(ctx context.Context, raw []byte, action string) (any, error) {
	var q struct {
		caseRequest
		AssigneeID     string `json:"assignee_id"`
		ResolutionType string `json:"resolution_type"`
		DecisionNote   string `json:"decision_note"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !code.MatchString(q.CaseNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 {
		return nil, rpcwire.Bad("case number, request key and expected version are required")
	}
	permission := "ledger.reconcile.case.manage"
	if action == "APPROVE" || action == "REJECT" {
		permission = "ledger.reconcile.case.approve"
	}
	if err := q.require(permission); err != nil {
		return nil, err
	}
	if len(q.Reason) > 1024 || len(q.DecisionNote) > 1024 {
		return nil, rpcwire.Bad("reason too long")
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	replay, found, replayErr := caseEventReplay(ctx, tx, q.CaseNo, q.RequestKey, q.ActorID, caseEventAction(action))
	if replayErr != nil {
		return nil, replayErr
	}
	if found {
		return replay, tx.Commit()
	}
	var current caseItem
	current, err = scanReconciliationCase(tx.QueryRowContext(ctx, "SELECT "+reconciliationCaseColumns+" FROM ledger_reconciliation_case WHERE case_no=? FOR UPDATE", q.CaseNo))
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "case not found")
	}
	if err != nil {
		return nil, err
	}
	if current.Version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "case version conflict")
	}

	var next, event string
	switch action {
	case "ASSIGN":
		if current.Status != "OPEN" && current.Status != "INVESTIGATING" && current.Status != "REOPENED" {
			return nil, status.Error(codes.FailedPrecondition, "case cannot be assigned in current state")
		}
		target := q.AssigneeID
		if target == "" {
			target = q.ActorID
		}
		if !code.MatchString(target) {
			return nil, rpcwire.Bad("invalid assignee")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_reconciliation_case SET status='INVESTIGATING',assignee_id=?,version=version+1 WHERE case_no=? AND version=?", target, q.CaseNo, q.ExpectedVersion); err != nil {
			return nil, err
		}
		next, event = "INVESTIGATING", "ASSIGNED"
	case "NOTE":
		if current.Status == "RESOLVED" {
			return nil, status.Error(codes.FailedPrecondition, "resolved case must be reopened before adding notes")
		}
		if strings.TrimSpace(q.Reason) == "" {
			return nil, rpcwire.Bad("note is required")
		}
		if err = insertCaseEvent(ctx, tx, q.CaseNo, "NOTE", current.Status, current.Status, q.ActorID, q.Reason, q.RequestKey, current.Version); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"case_no": q.CaseNo, "status": current.Status, "version": current.Version}, nil
	case "SUBMIT_APPROVAL":
		if current.Status != "INVESTIGATING" || current.AssigneeID == "" {
			return nil, status.Error(codes.FailedPrecondition, "case must be assigned and investigated before approval")
		}
		if strings.TrimSpace(q.Reason) == "" {
			return nil, rpcwire.Bad("submission note is required")
		}
		next = "PENDING_APPROVAL"
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_reconciliation_case SET status=?,version=version+1 WHERE case_no=? AND version=?", next, q.CaseNo, q.ExpectedVersion); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_case_approval
			(case_no,case_version,submitted_by,submission_note) VALUES(?,?,?,?)`,
			q.CaseNo, q.ExpectedVersion+1, q.ActorID, q.Reason); err != nil {
			return nil, err
		}
		event = "SUBMITTED_FOR_APPROVAL"
	case "APPROVE", "REJECT":
		if current.Status != "PENDING_APPROVAL" {
			return nil, status.Error(codes.FailedPrecondition, "case is not pending approval")
		}
		var submittedBy string
		var approvalID uint64
		err = tx.QueryRowContext(ctx, `SELECT id,submitted_by FROM ledger_reconciliation_case_approval
			WHERE case_no=? AND case_version=? AND decision='PENDING' FOR UPDATE`, q.CaseNo, q.ExpectedVersion).Scan(&approvalID, &submittedBy)
		if err == sql.ErrNoRows {
			return nil, status.Error(codes.FailedPrecondition, "pending approval record not found")
		}
		if err != nil {
			return nil, err
		}
		if submittedBy == q.ActorID {
			return nil, status.Error(codes.PermissionDenied, "maker cannot approve their own submission")
		}
		note := strings.TrimSpace(q.DecisionNote)
		if note == "" {
			note = strings.TrimSpace(q.Reason)
		}
		if note == "" {
			return nil, rpcwire.Bad("approval decision note is required")
		}
		if action == "APPROVE" {
			next, event = "APPROVED", "APPROVED"
		} else {
			next, event = "INVESTIGATING", "REJECTED"
		}
		result, execErr := tx.ExecContext(ctx, `UPDATE ledger_reconciliation_case_approval
			SET decided_by=?,decision=?,decision_note=?,decided_at=UTC_TIMESTAMP(6)
			WHERE id=? AND decision='PENDING'`, q.ActorID, action, note, approvalID)
		if execErr != nil {
			return nil, execErr
		}
		affected, execErr := result.RowsAffected()
		if execErr != nil {
			return nil, execErr
		}
		if affected != 1 {
			return nil, status.Error(codes.Aborted, "approval already decided")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_reconciliation_case SET status=?,version=version+1 WHERE case_no=? AND version=?", next, q.CaseNo, q.ExpectedVersion); err != nil {
			return nil, err
		}
	case "RESOLVE":
		if current.Status != "APPROVED" {
			return nil, status.Error(codes.FailedPrecondition, "case must be approved before resolution")
		}
		if !code.MatchString(q.ResolutionType) || strings.TrimSpace(q.Reason) == "" {
			return nil, rpcwire.Bad("resolution type and note are required")
		}
		next, event = "RESOLVED", "RESOLVED"
		if _, err = tx.ExecContext(ctx, `UPDATE ledger_reconciliation_case SET status=?,resolution_type=?,
			resolution_note=?,resolved_at=UTC_TIMESTAMP(6),version=version+1 WHERE case_no=? AND version=?`,
			next, q.ResolutionType, q.Reason, q.CaseNo, q.ExpectedVersion); err != nil {
			return nil, err
		}
	case "REOPEN":
		if current.Status != "RESOLVED" {
			return nil, status.Error(codes.FailedPrecondition, "only resolved cases can be reopened")
		}
		if strings.TrimSpace(q.Reason) == "" {
			return nil, rpcwire.Bad("reopen reason is required")
		}
		next, event = "REOPENED", "REOPENED"
		if _, err = tx.ExecContext(ctx, `UPDATE ledger_reconciliation_case SET status=?,resolution_type='',
			resolution_note='',resolved_at=NULL,version=version+1 WHERE case_no=? AND version=?`,
			next, q.CaseNo, q.ExpectedVersion); err != nil {
			return nil, err
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "unsupported case action")
	}
	newVersion := q.ExpectedVersion + 1
	if err = insertCaseEvent(ctx, tx, q.CaseNo, event, current.Status, next, q.ActorID, q.Reason, q.RequestKey, newVersion); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"case_no": q.CaseNo, "status": next, "version": newVersion}, nil
}

func (s Service) addReconciliationEvidence(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		caseRequest
		ObjectKey string `json:"object_key"`
		Filename  string `json:"filename"`
		MIME      string `json:"mime_type"`
		Size      uint64 `json:"byte_size"`
		SHA256    string `json:"sha256"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.evidence"); err != nil {
		return nil, err
	}
	if !code.MatchString(q.CaseNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 ||
		q.ObjectKey == "" || len(q.ObjectKey) > 512 || strings.Contains(q.ObjectKey, "..") ||
		strings.Contains(q.ObjectKey, "://") || strings.HasPrefix(q.ObjectKey, "/") ||
		q.Filename == "" || len(q.Filename) > 255 || q.MIME == "" || len(q.MIME) > 128 ||
		q.Size == 0 || q.Size > 50*1024*1024 {
		return nil, rpcwire.Bad("invalid evidence metadata")
	}
	digest, err := hex.DecodeString(q.SHA256)
	if err != nil || len(digest) != sha256.Size {
		return nil, rpcwire.Bad("invalid evidence SHA-256")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	replay, found, replayErr := caseEventReplay(ctx, tx, q.CaseNo, q.RequestKey, q.ActorID, "EVIDENCE_ADDED")
	if replayErr != nil {
		return nil, replayErr
	}
	if found {
		expectedReason := "Evidence metadata registered: " + q.Filename + ":" + strings.ToLower(q.SHA256)
		if replay.(map[string]any)["reason"] != expectedReason {
			return nil, status.Error(codes.AlreadyExists, "request key already used for different evidence")
		}
		return replay, tx.Commit()
	}
	var state string
	var version uint64
	if err = tx.QueryRowContext(ctx, "SELECT status,version FROM ledger_reconciliation_case WHERE case_no=? FOR UPDATE", q.CaseNo).Scan(&state, &version); err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "case not found")
	}
	if err != nil {
		return nil, err
	}
	if version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "case version conflict")
	}
	if state == "RESOLVED" {
		return nil, status.Error(codes.FailedPrecondition, "resolved case must be reopened before adding evidence")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_case_evidence
		(case_no,object_key,original_filename,mime_type,byte_size,sha256,uploaded_by)
		VALUES(?,?,?,?,?,?,?)`, q.CaseNo, q.ObjectKey, q.Filename, q.MIME, q.Size, digest, q.ActorID)
	if err != nil {
		return nil, err
	}
	if err = insertCaseEvent(ctx, tx, q.CaseNo, "EVIDENCE_ADDED", state, state, q.ActorID,
		"Evidence metadata registered: "+q.Filename+":"+strings.ToLower(q.SHA256), q.RequestKey, version); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"case_no": q.CaseNo, "status": state, "version": version}, nil
}

func (s Service) listReconciliationCaseEvents(ctx context.Context, raw []byte) (any, error) {
	var q caseRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	if !code.MatchString(q.CaseNo) {
		return nil, rpcwire.Bad("invalid case number")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT action,from_status,to_status,actor_id,reason,request_key,case_version,created_at
		FROM ledger_reconciliation_case_event WHERE case_no=? ORDER BY id LIMIT 1000`, q.CaseNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type event struct {
		Action     string    `json:"action"`
		From       string    `json:"from_status"`
		To         string    `json:"to_status"`
		Actor      string    `json:"actor_id"`
		Reason     string    `json:"reason"`
		RequestKey string    `json:"request_key"`
		Version    uint64    `json:"case_version"`
		Created    time.Time `json:"created_at"`
	}
	out := []event{}
	for rows.Next() {
		var v event
		if err = rows.Scan(&v.Action, &v.From, &v.To, &v.Actor, &v.Reason, &v.RequestKey, &v.Version, &v.Created); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) listReconciliationEvidence(ctx context.Context, raw []byte) (any, error) {
	var q caseRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	if !code.MatchString(q.CaseNo) {
		return nil, rpcwire.Bad("invalid case number")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,object_key,original_filename,mime_type,byte_size,LOWER(HEX(sha256)),uploaded_by,created_at
		FROM ledger_reconciliation_case_evidence WHERE case_no=? ORDER BY id LIMIT 500`, q.CaseNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type evidence struct {
		ID         uint64    `json:"id"`
		ObjectKey  string    `json:"object_key"`
		Filename   string    `json:"filename"`
		MIME       string    `json:"mime_type"`
		Size       uint64    `json:"byte_size"`
		SHA256     string    `json:"sha256"`
		UploadedBy string    `json:"uploaded_by"`
		Created    time.Time `json:"created_at"`
	}
	out := []evidence{}
	for rows.Next() {
		var v evidence
		if err = rows.Scan(&v.ID, &v.ObjectKey, &v.Filename, &v.MIME, &v.Size, &v.SHA256, &v.UploadedBy, &v.Created); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) reconciliationCaseMetrics(ctx context.Context, raw []byte) (any, error) {
	var q caseActor
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if err := q.require("ledger.reconcile.case.read"); err != nil {
		return nil, err
	}
	type metrics struct {
		Total             int64 `json:"total"`
		Open              int64 `json:"open"`
		Investigating     int64 `json:"investigating"`
		PendingApproval   int64 `json:"pending_approval"`
		Approved          int64 `json:"approved"`
		Resolved          int64 `json:"resolved"`
		Overdue1h         int64 `json:"overdue_1h"`
		Overdue24h        int64 `json:"overdue_24h"`
		OldestOpenMinutes int64 `json:"oldest_open_minutes"`
	}
	var m metrics
	err := s.DB.QueryRowContext(ctx, `SELECT
		COUNT(*),
		COALESCE(SUM(status='OPEN'),0),
		COALESCE(SUM(status IN ('INVESTIGATING','REOPENED')),0),
		COALESCE(SUM(status='PENDING_APPROVAL'),0),
		COALESCE(SUM(status='APPROVED'),0),
		COALESCE(SUM(status='RESOLVED'),0),
		COALESCE(SUM(status<>'RESOLVED' AND updated_at<UTC_TIMESTAMP(6)-INTERVAL 1 HOUR),0),
		COALESCE(SUM(status<>'RESOLVED' AND updated_at<UTC_TIMESTAMP(6)-INTERVAL 24 HOUR),0),
		COALESCE(MAX(IF(status<>'RESOLVED',TIMESTAMPDIFF(MINUTE,updated_at,UTC_TIMESTAMP(6)),0)),0)
		FROM ledger_reconciliation_case`).Scan(&m.Total, &m.Open, &m.Investigating, &m.PendingApproval, &m.Approved, &m.Resolved, &m.Overdue1h, &m.Overdue24h, &m.OldestOpenMinutes)
	return m, err
}
