package ledger

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type adjustmentLineInput struct {
	AccountID uint64 `json:"account_id"`
	Direction string `json:"direction"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Memo      string `json:"memo"`
}
type adjustmentCommand struct {
	caseActor
	RequestKey      string                `json:"request_key"`
	AdjustmentNo    string                `json:"adjustment_no"`
	ExpectedVersion uint64                `json:"expected_version"`
	Status          string                `json:"status"`
	AdjustmentType  string                `json:"adjustment_type"`
	SourceJournalNo string                `json:"source_journal_no"`
	CaseNo          string                `json:"case_no"`
	Currency        string                `json:"currency"`
	TotalAmount     int64                 `json:"total_amount"`
	Reason          string                `json:"reason"`
	DecisionNote    string                `json:"decision_note"`
	Lines           []adjustmentLineInput `json:"lines"`
}
type adjustmentLine struct {
	LineNo    uint16 `json:"line_no"`
	AccountID uint64 `json:"account_id"`
	Direction string `json:"direction"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Memo      string `json:"memo"`
}
type adjustmentView struct {
	AdjustmentNo    string           `json:"adjustment_no"`
	AdjustmentType  string           `json:"adjustment_type"`
	SourceJournalNo string           `json:"source_journal_no"`
	CaseNo          string           `json:"case_no"`
	Currency        string           `json:"currency"`
	TotalAmount     int64            `json:"total_amount"`
	Reason          string           `json:"reason"`
	Status          string           `json:"status"`
	MakerID         string           `json:"maker_id"`
	CheckerID       string           `json:"checker_id"`
	JournalNo       string           `json:"journal_no"`
	Version         uint64           `json:"version"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
	ApprovedAt      sql.NullTime     `json:"approved_at"`
	PostedAt        sql.NullTime     `json:"posted_at"`
	Lines           []adjustmentLine `json:"lines"`
}

func adjustmentPermission(q adjustmentCommand, p string) error { return q.require(p) }
func hasPermission(permissions []string, want string) bool {
	for _, p := range permissions {
		if p == want {
			return true
		}
	}
	return false
}

func validateAdjustmentAccountPolicy(ctx context.Context, tx *sql.Tx, lines []adjustmentLineInput, permissions []string) error {
	ids := make([]uint64, 0, len(lines))
	seen := map[uint64]bool{}
	for _, l := range lines {
		if !seen[l.AccountID] {
			seen[l.AccountID] = true
			ids = append(ids, l.AccountID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		var kind, required string
		var enabled int
		err := tx.QueryRowContext(ctx, "SELECT a.account_type,p.required_permission,p.enabled FROM ledger_account a JOIN ledger_adjustment_account_policy p ON p.account_type=a.account_type WHERE a.id=? FOR UPDATE", id).Scan(&kind, &required, &enabled)
		if err == sql.ErrNoRows {
			return status.Error(codes.FailedPrecondition, "account type has no adjustment policy")
		}
		if err != nil {
			return err
		}
		if enabled != 1 {
			return status.Error(codes.PermissionDenied, "adjustments are disabled for this account type")
		}
		if required != "" && !hasPermission(permissions, required) {
			return status.Error(codes.PermissionDenied, "operator lacks permission for account type "+kind)
		}
	}
	return nil
}

func validAdjustmentLines(lines []adjustmentLineInput, currency string, total int64) error {
	if len(lines) < 2 || len(lines) > 100 || !regexpCurrency.MatchString(currency) || total <= 0 {
		return rpcwire.Bad("invalid adjustment lines, currency or total")
	}
	var debit, credit int64
	for _, l := range lines {
		if l.AccountID == 0 || l.Amount <= 0 || l.Currency != currency || (l.Direction != "DEBIT" && l.Direction != "CREDIT") || len(l.Memo) > 255 {
			return rpcwire.Bad("invalid adjustment line")
		}
		if l.Direction == "DEBIT" {
			if debit > math.MaxInt64-l.Amount {
				return rpcwire.Bad("debit total overflow")
			}
			debit += l.Amount
		} else {
			if credit > math.MaxInt64-l.Amount {
				return rpcwire.Bad("credit total overflow")
			}
			credit += l.Amount
		}
	}
	if debit == 0 || debit != credit || debit != total {
		return rpcwire.Bad("adjustment must balance and match total_amount")
	}
	return nil
}

var regexpCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func (s Service) handleAdjustment(ctx context.Context, action string, raw []byte) (any, error) {
	var q adjustmentCommand
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	switch action {
	case "ledger.adjustment.create":
		if err := adjustmentPermission(q, "ledger.adjustment.create"); err != nil {
			return nil, err
		}
		return s.createAdjustment(ctx, q)
	case "ledger.adjustment.list":
		if err := adjustmentPermission(q, "ledger.adjustment.read"); err != nil {
			return nil, err
		}
		return s.listAdjustments(ctx, q)
	case "ledger.adjustment.report":
		if err := adjustmentPermission(q, "ledger.adjustment.read"); err != nil {
			return nil, err
		}
		return s.adjustmentReport(ctx)
	case "ledger.adjustment.accounts":
		if err := adjustmentPermission(q, "ledger.adjustment.read"); err != nil {
			return nil, err
		}
		return s.listAdjustmentAccounts(ctx, q)
	case "ledger.adjustment.get":
		if err := adjustmentPermission(q, "ledger.adjustment.read"); err != nil {
			return nil, err
		}
		return s.getAdjustment(ctx, q)
	case "ledger.adjustment.update":
		if err := adjustmentPermission(q, "ledger.adjustment.create"); err != nil {
			return nil, err
		}
		return s.updateAdjustment(ctx, q)
	case "ledger.adjustment.submit":
		if err := adjustmentPermission(q, "ledger.adjustment.create"); err != nil {
			return nil, err
		}
		return s.submitAdjustment(ctx, q)
	case "ledger.adjustment.approve", "ledger.adjustment.reject":
		if err := adjustmentPermission(q, "ledger.adjustment.approve"); err != nil {
			return nil, err
		}
		return s.decideAdjustment(ctx, q, action)
	case "ledger.adjustment.cancel":
		if err := adjustmentPermission(q, "ledger.adjustment.create"); err != nil {
			return nil, err
		}
		return s.cancelAdjustment(ctx, q)
	case "ledger.adjustment.post":
		if err := adjustmentPermission(q, "ledger.adjustment.post"); err != nil {
			return nil, err
		}
		return s.postAdjustment(ctx, q)
	default:
		return nil, status.Error(codes.Unimplemented, "unknown adjustment action")
	}
}

func adjustmentReplay(ctx context.Context, tx *sql.Tx, no, key, actor, action string) (any, bool, error) {
	var oldActor, oldAction string
	err := tx.QueryRowContext(ctx, "SELECT actor_id,action FROM ledger_adjustment_event WHERE adjustment_no=? AND request_key=?", no, key).Scan(&oldActor, &oldAction)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if oldActor != actor || oldAction != action {
		return nil, false, status.Error(codes.AlreadyExists, "adjustment request key already used")
	}
	v, err := scanAdjustment(ctx, tx, no, true)
	return v, true, err
}

func adjustmentEvent(ctx context.Context, tx *sql.Tx, no, action, from, to, actor, reason, key string, version uint64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ledger_adjustment_event(adjustment_no,action,from_status,to_status,actor_id,reason,request_key,request_version) VALUES(?,?,?,?,?,?,?,?)`, no, action, from, to, actor, reason, key, version)
	return err
}

type adjustmentQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func scanAdjustment(ctx context.Context, tx adjustmentQueryer, no string, withLines bool) (adjustmentView, error) {
	var v adjustmentView
	err := tx.QueryRowContext(ctx, `SELECT adjustment_no,adjustment_type,source_journal_no,case_no,currency,total_amount,reason,status,maker_id,checker_id,journal_no,version,created_at,updated_at,approved_at,posted_at FROM ledger_adjustment_request WHERE adjustment_no=?`, no).Scan(&v.AdjustmentNo, &v.AdjustmentType, &v.SourceJournalNo, &v.CaseNo, &v.Currency, &v.TotalAmount, &v.Reason, &v.Status, &v.MakerID, &v.CheckerID, &v.JournalNo, &v.Version, &v.CreatedAt, &v.UpdatedAt, &v.ApprovedAt, &v.PostedAt)
	if err != nil {
		return v, err
	}
	if withLines {
		rows, e := tx.QueryContext(ctx, `SELECT line_no,account_id,direction,amount,currency,memo FROM ledger_adjustment_line WHERE adjustment_no=? ORDER BY line_no`, no)
		if e != nil {
			return v, e
		}
		defer rows.Close()
		v.Lines = []adjustmentLine{}
		for rows.Next() {
			var l adjustmentLine
			if e = rows.Scan(&l.LineNo, &l.AccountID, &l.Direction, &l.Amount, &l.Currency, &l.Memo); e != nil {
				return v, e
			}
			v.Lines = append(v.Lines, l)
		}
		if e = rows.Err(); e != nil {
			return v, e
		}
	}
	return v, nil
}

func sameAdjustmentLines(saved []adjustmentLine, requested []adjustmentLineInput) bool {
	if len(saved) != len(requested) {
		return false
	}
	for i, l := range saved {
		r := requested[i]
		if l.AccountID != r.AccountID || l.Direction != r.Direction || l.Amount != r.Amount || l.Currency != r.Currency || l.Memo != r.Memo {
			return false
		}
	}
	return true
}

func (s Service) createAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !validRequestKey(q.RequestKey) || strings.TrimSpace(q.Reason) == "" || len(q.Reason) > 1024 {
		return nil, rpcwire.Bad("request key and reason are required")
	}
	if q.AdjustmentType != "MANUAL_ADJUSTMENT" && q.AdjustmentType != "JOURNAL_REVERSAL" {
		return nil, rpcwire.Bad("invalid adjustment type")
	}
	if q.AdjustmentType == "MANUAL_ADJUSTMENT" {
		if q.SourceJournalNo != "" || (!code.MatchString(q.CaseNo) && q.CaseNo != "") {
			return nil, rpcwire.Bad("manual adjustment cannot specify source journal")
		}
		if err := validAdjustmentLines(q.Lines, q.Currency, q.TotalAmount); err != nil {
			return nil, err
		}
	} else if !code.MatchString(q.SourceJournalNo) || len(q.Lines) != 0 {
		return nil, rpcwire.Bad("reversal requires source journal and generated lines")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var old string
	err = tx.QueryRowContext(ctx, "SELECT adjustment_no FROM ledger_adjustment_request WHERE request_key=? FOR UPDATE", q.RequestKey).Scan(&old)
	if err == nil {
		v, e := scanAdjustment(ctx, tx, old, true)
		if e != nil {
			return nil, e
		}
		if v.MakerID != q.ActorID || v.AdjustmentType != q.AdjustmentType || v.SourceJournalNo != q.SourceJournalNo || v.CaseNo != q.CaseNo || v.Reason != q.Reason || (q.AdjustmentType == "MANUAL_ADJUSTMENT" && (v.Currency != q.Currency || v.TotalAmount != q.TotalAmount || !sameAdjustmentLines(v.Lines, q.Lines))) {
			return nil, status.Error(codes.AlreadyExists, "request key already used for different adjustment")
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return v, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	lines := q.Lines
	if q.AdjustmentType == "JOURNAL_REVERSAL" {
		var currency, state string
		var amount int64
		if err = tx.QueryRowContext(ctx, "SELECT currency,state,amount FROM ledger_journal WHERE journal_no=? FOR UPDATE", q.SourceJournalNo).Scan(&currency, &state, &amount); err == sql.ErrNoRows {
			return nil, status.Error(codes.NotFound, "source journal not found")
		}
		if err != nil {
			return nil, err
		}
		if state != "POSTED" {
			return nil, status.Error(codes.FailedPrecondition, "source journal is not in POSTED state")
		}
		rows, e := tx.QueryContext(ctx, `SELECT e.account_id,IF(e.direction='DEBIT','CREDIT','DEBIT'),e.amount,e.currency FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id WHERE j.journal_no=? ORDER BY e.id`, q.SourceJournalNo)
		if e != nil {
			return nil, e
		}
		lines = []adjustmentLineInput{}
		for rows.Next() {
			var l adjustmentLineInput
			if e = rows.Scan(&l.AccountID, &l.Direction, &l.Amount, &l.Currency); e != nil {
				rows.Close()
				return nil, e
			}
			lines = append(lines, l)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
		q.Currency = currency
		q.TotalAmount = amount
		if err = validAdjustmentLines(lines, q.Currency, q.TotalAmount); err != nil {
			return nil, status.Error(codes.FailedPrecondition, "source journal entries are not a valid full balanced reversal")
		}
	}
	if err = validateAdjustmentAccountPolicy(ctx, tx, lines, q.Permissions); err != nil {
		return nil, err
	}
	no, err := randomNo("ADJ")
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ledger_adjustment_request(adjustment_no,request_key,adjustment_type,source_journal_no,case_no,currency,total_amount,reason,maker_id) VALUES(?,?,?,?,?,?,?,?,?)`, no, q.RequestKey, q.AdjustmentType, q.SourceJournalNo, q.CaseNo, q.Currency, q.TotalAmount, q.Reason, q.ActorID)
	if err != nil {
		return nil, err
	}
	for i, l := range lines {
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_adjustment_line(adjustment_no,line_no,account_id,direction,amount,currency,memo) VALUES(?,?,?,?,?,?,?)`, no, i+1, l.AccountID, l.Direction, l.Amount, l.Currency, l.Memo); err != nil {
			return nil, err
		}
	}
	if err = adjustmentEvent(ctx, tx, no, "CREATED", "", "DRAFT", q.ActorID, q.Reason, q.RequestKey, 1); err != nil {
		return nil, err
	}
	v, err := scanAdjustment(ctx, tx, no, true)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s Service) listAdjustments(ctx context.Context, q adjustmentCommand) (any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT adjustment_no FROM ledger_adjustment_request WHERE (?='' OR status=?) AND (?='' OR adjustment_type=?) ORDER BY created_at DESC LIMIT 200`, q.Status, q.Status, q.AdjustmentType, q.AdjustmentType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []adjustmentView{}
	for rows.Next() {
		var no string
		if err = rows.Scan(&no); err != nil {
			return nil, err
		}
		v, e := scanAdjustment(ctx, s.DB, no, true)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) getAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !code.MatchString(q.AdjustmentNo) {
		return nil, rpcwire.Bad("invalid adjustment number")
	}
	v, err := scanAdjustment(ctx, s.DB, q.AdjustmentNo, true)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	return v, err
}

func (s Service) updateAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !code.MatchString(q.AdjustmentNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 || strings.TrimSpace(q.Reason) == "" {
		return nil, rpcwire.Bad("invalid update request")
	}
	if err := validAdjustmentLines(q.Lines, q.Currency, q.TotalAmount); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if replay, found, e := adjustmentReplay(ctx, tx, q.AdjustmentNo, q.RequestKey, q.ActorID, "UPDATED"); e != nil {
		return nil, e
	} else if found {
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return replay, nil
	}
	var maker, state, currency, adjustmentType string
	var version uint64
	err = tx.QueryRowContext(ctx, "SELECT maker_id,status,currency,adjustment_type,version FROM ledger_adjustment_request WHERE adjustment_no=? FOR UPDATE", q.AdjustmentNo).Scan(&maker, &state, &currency, &adjustmentType, &version)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	if err != nil {
		return nil, err
	}
	if maker != q.ActorID {
		return nil, status.Error(codes.PermissionDenied, "only maker may edit adjustment")
	}
	if adjustmentType != "MANUAL_ADJUSTMENT" {
		return nil, status.Error(codes.FailedPrecondition, "reversal lines are immutable")
	}
	if state != "DRAFT" && state != "REJECTED" {
		return nil, status.Error(codes.FailedPrecondition, "only draft or rejected adjustment may be edited")
	}
	if version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "adjustment version conflict")
	}
	if q.Currency != currency {
		return nil, status.Error(codes.FailedPrecondition, "currency cannot be changed after creation")
	}
	if err = validateAdjustmentAccountPolicy(ctx, tx, q.Lines, q.Permissions); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM ledger_adjustment_line WHERE adjustment_no=?", q.AdjustmentNo); err != nil {
		return nil, err
	}
	for i, l := range q.Lines {
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_adjustment_line(adjustment_no,line_no,account_id,direction,amount,currency,memo) VALUES(?,?,?,?,?,?,?)`, q.AdjustmentNo, i+1, l.AccountID, l.Direction, l.Amount, l.Currency, l.Memo); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ledger_adjustment_request SET total_amount=?,reason=?,status='DRAFT',checker_id='',version=version+1 WHERE adjustment_no=? AND version=?`, q.TotalAmount, q.Reason, q.AdjustmentNo, version); err != nil {
		return nil, err
	}
	key := q.RequestKey
	if err = adjustmentEvent(ctx, tx, q.AdjustmentNo, "UPDATED", state, "DRAFT", q.ActorID, q.Reason, key, version+1); err != nil {
		return nil, err
	}
	v, err := scanAdjustment(ctx, tx, q.AdjustmentNo, true)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s Service) submitAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !code.MatchString(q.AdjustmentNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 {
		return nil, rpcwire.Bad("invalid submission request")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if replay, found, e := adjustmentReplay(ctx, tx, q.AdjustmentNo, q.RequestKey, q.ActorID, "SUBMITTED"); e != nil {
		return nil, e
	} else if found {
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return replay, nil
	}
	var maker, currency, state string
	var total int64
	var version uint64
	err = tx.QueryRowContext(ctx, "SELECT maker_id,currency,status,total_amount,version FROM ledger_adjustment_request WHERE adjustment_no=? FOR UPDATE", q.AdjustmentNo).Scan(&maker, &currency, &state, &total, &version)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	if err != nil {
		return nil, err
	}
	if maker != q.ActorID {
		return nil, status.Error(codes.PermissionDenied, "only maker may submit adjustment")
	}
	if state != "DRAFT" || version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "adjustment state or version conflict")
	}
	lines, err := loadAdjustmentLines(ctx, tx, q.AdjustmentNo)
	if err != nil {
		return nil, err
	}
	if err = validAdjustmentLines(lines, currency, total); err != nil {
		return nil, err
	}
	if err = lockAdjustmentAccounts(ctx, tx, lines, currency); err != nil {
		return nil, err
	}
	if err = validateAdjustmentAccountPolicy(ctx, tx, lines, q.Permissions); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE ledger_adjustment_request SET status='PENDING_APPROVAL',version=version+1 WHERE adjustment_no=? AND version=?", q.AdjustmentNo, version); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_adjustment_approval(adjustment_no,request_version,submitted_by,submission_note) VALUES(?,?,?,?)`, q.AdjustmentNo, version+1, q.ActorID, q.Reason); err != nil {
		return nil, err
	}
	if err = adjustmentEvent(ctx, tx, q.AdjustmentNo, "SUBMITTED", state, "PENDING_APPROVAL", q.ActorID, q.Reason, q.RequestKey, version+1); err != nil {
		return nil, err
	}
	v, err := scanAdjustment(ctx, tx, q.AdjustmentNo, true)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func loadAdjustmentLines(ctx context.Context, tx *sql.Tx, no string) ([]adjustmentLineInput, error) {
	rows, err := tx.QueryContext(ctx, `SELECT account_id,direction,amount,currency,memo FROM ledger_adjustment_line WHERE adjustment_no=? ORDER BY line_no`, no)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []adjustmentLineInput{}
	for rows.Next() {
		var l adjustmentLineInput
		if err = rows.Scan(&l.AccountID, &l.Direction, &l.Amount, &l.Currency, &l.Memo); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func lockAdjustmentAccounts(ctx context.Context, tx *sql.Tx, lines []adjustmentLineInput, currency string) error {
	ids := make([]uint64, 0, len(lines))
	seen := map[uint64]bool{}
	for _, l := range lines {
		if !seen[l.AccountID] {
			seen[l.AccountID] = true
			ids = append(ids, l.AccountID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		var c string
		var state int
		if err := tx.QueryRowContext(ctx, "SELECT currency,status FROM ledger_account WHERE id=? FOR UPDATE", id).Scan(&c, &state); err == sql.ErrNoRows {
			return status.Error(codes.NotFound, "adjustment account not found")
		} else if err != nil {
			return err
		}
		if c != currency || state != 1 {
			return status.Error(codes.FailedPrecondition, "adjustment account currency mismatch or disabled")
		}
	}
	return nil
}

func (s Service) decideAdjustment(ctx context.Context, q adjustmentCommand, action string) (any, error) {
	if !code.MatchString(q.AdjustmentNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 || strings.TrimSpace(q.DecisionNote) == "" {
		return nil, rpcwire.Bad("decision note and version are required")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	decisionAction := "APPROVED"
	if action == "ledger.adjustment.reject" {
		decisionAction = "REJECTED"
	}
	if replay, found, e := adjustmentReplay(ctx, tx, q.AdjustmentNo, q.RequestKey, q.ActorID, decisionAction); e != nil {
		return nil, e
	} else if found {
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return replay, nil
	}
	var maker, state string
	var version uint64
	var amount int64
	err = tx.QueryRowContext(ctx, "SELECT maker_id,status,version,total_amount FROM ledger_adjustment_request WHERE adjustment_no=? FOR UPDATE", q.AdjustmentNo).Scan(&maker, &state, &version, &amount)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	if err != nil {
		return nil, err
	}
	if state != "PENDING_APPROVAL" || version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "adjustment approval state or version conflict")
	}
	if maker == q.ActorID {
		return nil, status.Error(codes.PermissionDenied, "maker cannot approve own adjustment")
	}
	var threshold uint64
	var highPermission string
	var policyEnabled int
	if err = tx.QueryRowContext(ctx, "SELECT high_value_threshold,high_value_permission,enabled FROM ledger_adjustment_control_policy WHERE id=1").Scan(&threshold, &highPermission, &policyEnabled); err != nil {
		return nil, err
	}
	if policyEnabled == 1 && uint64(amount) >= threshold && !hasPermission(q.Permissions, highPermission) {
		return nil, status.Error(codes.PermissionDenied, "high-value adjustment requires elevated approval permission")
	}
	var approvalID uint64
	var submittedBy string
	err = tx.QueryRowContext(ctx, `SELECT id,submitted_by FROM ledger_adjustment_approval WHERE adjustment_no=? AND request_version=? AND decision='PENDING' FOR UPDATE`, q.AdjustmentNo, version).Scan(&approvalID, &submittedBy)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "pending approval not found")
	}
	if err != nil {
		return nil, err
	}
	if submittedBy != maker || submittedBy == q.ActorID {
		return nil, status.Error(codes.PermissionDenied, "maker-checker separation violated")
	}
	next, decision := "APPROVED", "APPROVED"
	if action == "ledger.adjustment.reject" {
		next, decision = "REJECTED", "REJECTED"
	}
	res, err := tx.ExecContext(ctx, `UPDATE ledger_adjustment_approval SET decided_by=?,decision=?,decision_note=?,decided_at=UTC_TIMESTAMP(6) WHERE id=? AND decision='PENDING'`, q.ActorID, decision, q.DecisionNote, approvalID)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, status.Error(codes.Aborted, "approval already decided")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ledger_adjustment_request SET status=?,checker_id=?,approved_at=IF(?='APPROVED',UTC_TIMESTAMP(6),NULL),version=version+1 WHERE adjustment_no=? AND version=?`, next, q.ActorID, decision, q.AdjustmentNo, version); err != nil {
		return nil, err
	}
	if err = adjustmentEvent(ctx, tx, q.AdjustmentNo, decision, state, next, q.ActorID, q.DecisionNote, q.RequestKey, version+1); err != nil {
		return nil, err
	}
	v, err := scanAdjustment(ctx, tx, q.AdjustmentNo, true)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s Service) cancelAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !code.MatchString(q.AdjustmentNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 {
		return nil, rpcwire.Bad("invalid cancellation")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if replay, found, e := adjustmentReplay(ctx, tx, q.AdjustmentNo, q.RequestKey, q.ActorID, "CANCELLED"); e != nil {
		return nil, e
	} else if found {
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return replay, nil
	}
	var maker, state string
	var version uint64
	err = tx.QueryRowContext(ctx, "SELECT maker_id,status,version FROM ledger_adjustment_request WHERE adjustment_no=? FOR UPDATE", q.AdjustmentNo).Scan(&maker, &state, &version)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	if err != nil {
		return nil, err
	}
	if maker != q.ActorID || (state != "DRAFT" && state != "REJECTED") || version != q.ExpectedVersion {
		return nil, status.Error(codes.FailedPrecondition, "only maker may cancel a draft at the expected version")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE ledger_adjustment_request SET status='CANCELLED',version=version+1 WHERE adjustment_no=? AND version=?", q.AdjustmentNo, version); err != nil {
		return nil, err
	}
	if err = adjustmentEvent(ctx, tx, q.AdjustmentNo, "CANCELLED", state, "CANCELLED", q.ActorID, q.Reason, q.RequestKey, version+1); err != nil {
		return nil, err
	}
	v, err := scanAdjustment(ctx, tx, q.AdjustmentNo, true)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s Service) postAdjustment(ctx context.Context, q adjustmentCommand) (any, error) {
	if !code.MatchString(q.AdjustmentNo) || !validRequestKey(q.RequestKey) || q.ExpectedVersion == 0 {
		return nil, rpcwire.Bad("invalid posting request")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var v adjustmentView
	err = tx.QueryRowContext(ctx, `SELECT adjustment_no,adjustment_type,source_journal_no,case_no,currency,total_amount,reason,status,maker_id,checker_id,journal_no,version,created_at,updated_at,approved_at,posted_at FROM ledger_adjustment_request WHERE adjustment_no=? FOR UPDATE`, q.AdjustmentNo).Scan(&v.AdjustmentNo, &v.AdjustmentType, &v.SourceJournalNo, &v.CaseNo, &v.Currency, &v.TotalAmount, &v.Reason, &v.Status, &v.MakerID, &v.CheckerID, &v.JournalNo, &v.Version, &v.CreatedAt, &v.UpdatedAt, &v.ApprovedAt, &v.PostedAt)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "adjustment not found")
	}
	if err != nil {
		return nil, err
	}
	if v.Status == "POSTED" {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"adjustment_no": v.AdjustmentNo, "status": "POSTED", "journal_no": v.JournalNo, "idempotent": true}, nil
	}
	if v.Status != "APPROVED" || v.Version != q.ExpectedVersion {
		return nil, status.Error(codes.Aborted, "adjustment is not approved at expected version")
	}
	if q.ActorID == v.MakerID {
		return nil, status.Error(codes.PermissionDenied, "maker cannot post own adjustment")
	}
	if v.CheckerID == "" || v.CheckerID == v.MakerID {
		return nil, status.Error(codes.FailedPrecondition, "independent approval missing")
	}
	lines, err := loadAdjustmentLines(ctx, tx, q.AdjustmentNo)
	if err != nil {
		return nil, err
	}
	if err = validAdjustmentLines(lines, v.Currency, v.TotalAmount); err != nil {
		return nil, err
	}
	if v.AdjustmentType == "JOURNAL_REVERSAL" {
		var sourceState string
		if err = tx.QueryRowContext(ctx, "SELECT state FROM ledger_journal WHERE journal_no=? FOR UPDATE", v.SourceJournalNo).Scan(&sourceState); err == sql.ErrNoRows {
			return nil, status.Error(codes.NotFound, "source journal not found")
		} else if err != nil {
			return nil, err
		}
		if sourceState != "POSTED" {
			return nil, status.Error(codes.FailedPrecondition, "source journal has already been reversed or is not postable")
		}
	}
	if err = lockAdjustmentAccounts(ctx, tx, lines, v.Currency); err != nil {
		return nil, err
	}
	if err = validateAdjustmentAccountPolicy(ctx, tx, lines, q.Permissions); err != nil {
		return nil, err
	}
	var periodKey string
	if err = tx.QueryRowContext(ctx, "SELECT period_key FROM ledger_accounting_period WHERE start_date<=CURDATE() AND end_date>=CURDATE() AND status='OPEN' FOR UPDATE").Scan(&periodKey); err == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "no open accounting period for posting date")
	} else if err != nil {
		return nil, err
	}
	// Stable lock order above prevents adjustment-vs-adjustment account deadlocks.
	journalNo, err := randomNo("J")
	if err != nil {
		return nil, err
	}
	eventType := "ledger.adjustment"
	bizNo := v.CaseNo
	if bizNo == "" {
		bizNo = v.AdjustmentNo
	}
	if v.AdjustmentType == "JOURNAL_REVERSAL" {
		eventType = "ledger.reversal"
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ledger_journal(journal_no,idempotency_key,event_type,biz_no,pay_no,merchant_id,channel_id,provider_trade_no,currency,amount,fee_amount,occurred_at) VALUES(?,?,?,?,?,?,?,?,?,?,0,UTC_TIMESTAMP(6))`, journalNo, "adjustment:"+v.AdjustmentNo, eventType, bizNo, "", 0, 0, "", v.Currency, v.TotalAmount)
	if err != nil {
		return nil, err
	}
	jid, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	// Persist immutable journal entries and update account running totals in the same transaction.
	for _, l := range lines {
		if _, err = tx.ExecContext(ctx, "INSERT INTO ledger_entry(journal_id,account_id,direction,amount,currency) VALUES(?,?,?,?,?)", jid, l.AccountID, l.Direction, l.Amount, l.Currency); err != nil {
			return nil, err
		}
		col := "debit_total"
		if l.Direction == "CREDIT" {
			col = "credit_total"
		}
		update, err := tx.ExecContext(ctx, "UPDATE ledger_account SET "+col+"="+col+"+? WHERE id=? AND status=1 AND currency=? AND "+col+"<=?", l.Amount, l.AccountID, v.Currency, int64(math.MaxInt64)-l.Amount)
		if err != nil {
			return nil, err
		}
		affected, err := update.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected != 1 {
			return nil, errors.New("ledger account disabled or total overflow")
		}
	}
	if v.AdjustmentType == "JOURNAL_REVERSAL" {
		res, err = tx.ExecContext(ctx, "UPDATE ledger_journal SET state='REVERSED' WHERE journal_no=? AND state='POSTED'", v.SourceJournalNo)
		if err != nil {
			return nil, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected != 1 {
			return nil, status.Error(codes.Aborted, "source journal already reversed")
		}
	}
	res, err = tx.ExecContext(ctx, `UPDATE ledger_adjustment_request SET status='POSTED',journal_no=?,posted_at=UTC_TIMESTAMP(6),accounting_date=CURDATE(),version=version+1 WHERE adjustment_no=? AND version=? AND status='APPROVED'`, journalNo, v.AdjustmentNo, v.Version)
	if err != nil {
		return nil, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, status.Error(codes.Aborted, "adjustment posting state changed concurrently")
	}
	if err = adjustmentEvent(ctx, tx, v.AdjustmentNo, "POSTED", "APPROVED", "POSTED", q.ActorID, "Ledger journal posted: "+journalNo, q.RequestKey, v.Version+1); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"adjustment_no": v.AdjustmentNo, "status": "POSTED", "journal_no": journalNo}, nil
}

func (s Service) adjustmentReport(ctx context.Context) (any, error) {
	type report struct {
		Total                int64 `json:"total"`
		Draft                int64 `json:"draft"`
		PendingApproval      int64 `json:"pending_approval"`
		Approved             int64 `json:"approved"`
		Rejected             int64 `json:"rejected"`
		Posted               int64 `json:"posted"`
		Cancelled            int64 `json:"cancelled"`
		PostedAmount         int64 `json:"posted_amount"`
		PostedReversals      int64 `json:"posted_reversals"`
		OldestPendingMinutes int64 `json:"oldest_pending_minutes"`
	}
	var r report
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*),
 SUM(status='DRAFT'),SUM(status='PENDING_APPROVAL'),SUM(status='APPROVED'),
 SUM(status='REJECTED'),SUM(status='POSTED'),SUM(status='CANCELLED'),
 COALESCE(SUM(IF(status='POSTED',total_amount,0)),0),
 COALESCE(SUM(status='POSTED' AND adjustment_type='JOURNAL_REVERSAL'),0),
 COALESCE(MAX(IF(status IN ('PENDING_APPROVAL','APPROVED'),TIMESTAMPDIFF(MINUTE,created_at,UTC_TIMESTAMP(6)),0)),0)
 FROM ledger_adjustment_request`).Scan(&r.Total, &r.Draft, &r.PendingApproval, &r.Approved, &r.Rejected, &r.Posted, &r.Cancelled, &r.PostedAmount, &r.PostedReversals, &r.OldestPendingMinutes)
	return r, err
}

func (s Service) listAdjustmentAccounts(ctx context.Context, q adjustmentCommand) (any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,account_key,account_type,currency FROM ledger_account WHERE status=1 AND (?='' OR currency=?) ORDER BY id DESC LIMIT 500`, q.Currency, q.Currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type accountOption struct {
		ID       uint64 `json:"id"`
		Key      string `json:"account_key"`
		Type     string `json:"account_type"`
		Currency string `json:"currency"`
	}
	out := []accountOption{}
	for rows.Next() {
		var v accountOption
		if err = rows.Scan(&v.ID, &v.Key, &v.Type, &v.Currency); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
