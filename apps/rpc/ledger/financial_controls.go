package ledger

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type financialControlCommand struct {
	caseActor
	RequestKey   string `json:"request_key"`
	Reason       string `json:"reason"`
	PeriodKey    string `json:"period_key"`
	SnapshotDate string `json:"snapshot_date"`
	Currency     string `json:"currency"`
	FromDate     string `json:"from_date"`
	ToDate       string `json:"to_date"`
}

func (s Service) handleFinancialControl(ctx context.Context, action string, raw []byte) (any, error) {
	var q financialControlCommand
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	switch action {
	case "ledger.accounting-period.create":
		if err := q.require("ledger.accounting.period.create"); err != nil {
			return nil, err
		}
		return s.createAccountingPeriod(ctx, q)
	case "ledger.accounting-period.close":
		if err := q.require("ledger.accounting.period.close"); err != nil {
			return nil, err
		}
		return s.changeAccountingPeriod(ctx, q, false)
	case "ledger.accounting-period.reopen":
		if err := q.require("ledger.accounting.period.reopen"); err != nil {
			return nil, err
		}
		return s.changeAccountingPeriod(ctx, q, true)
	case "ledger.trial-balance.snapshot":
		if err := q.require("ledger.trial_balance.snapshot"); err != nil {
			return nil, err
		}
		return s.createTrialBalanceSnapshot(ctx, q)
	case "ledger.trial-balance.report":
		if err := q.require("ledger.trial_balance.read"); err != nil {
			return nil, err
		}
		return s.readTrialBalance(ctx, q)
	case "ledger.adjustment.audit-export":
		if err := q.require("ledger.adjustment.audit_export"); err != nil {
			return nil, err
		}
		return s.exportAdjustmentAudit(ctx, q)
	default:
		return nil, status.Error(codes.Unimplemented, "unknown financial control action")
	}
}

func (s Service) createAccountingPeriod(ctx context.Context, q financialControlCommand) (any, error) {
	if !validRequestKey(q.RequestKey) || !regexpPeriod.MatchString(q.PeriodKey) {
		return nil, rpcwire.Bad("valid period key and request key are required")
	}
	var prior string
	err := s.DB.QueryRowContext(ctx, "SELECT JSON_UNQUOTE(JSON_EXTRACT(details,'$.period_key')) FROM ledger_financial_control_event WHERE event_type='ACCOUNTING_PERIOD_CREATED' AND request_key=?", q.RequestKey).Scan(&prior)
	if err == nil {
		if prior != q.PeriodKey {
			return nil, status.Error(codes.AlreadyExists, "period creation request key reused")
		}
		return map[string]any{"period_key": prior, "idempotent": true}, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT IGNORE INTO ledger_accounting_period(period_key,start_date,end_date,status) VALUES(?,STR_TO_DATE(CONCAT(?,'-01'),'%Y-%m-%d'),LAST_DAY(STR_TO_DATE(CONCAT(?,'-01'),'%Y-%m-%d')),'OPEN')`, q.PeriodKey, q.PeriodKey, q.PeriodKey)
	if err != nil {
		return nil, err
	}
	var start, end time.Time
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT start_date,end_date,status FROM ledger_accounting_period WHERE period_key=? FOR UPDATE", q.PeriodKey).Scan(&start, &end, &state); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ledger_financial_control_event(event_type,actor_id,request_key,details) VALUES('ACCOUNTING_PERIOD_CREATED',?,?,JSON_OBJECT('period_key',?,'status',?))", q.ActorID, q.RequestKey, q.PeriodKey, state); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"period_key": q.PeriodKey, "start_date": start.Format("2006-01-02"), "end_date": end.Format("2006-01-02"), "status": state}, nil
}

func (s Service) changeAccountingPeriod(ctx context.Context, q financialControlCommand, reopen bool) (any, error) {
	if !validRequestKey(q.RequestKey) || !regexpPeriod.MatchString(q.PeriodKey) || strings.TrimSpace(q.Reason) == "" || len(q.Reason) > 1024 {
		return nil, rpcwire.Bad("period key, request key and reason are required")
	}
	action := "CLOSED"
	if reopen {
		action = "REOPENED"
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var prior string
	err = tx.QueryRowContext(ctx, "SELECT action FROM ledger_accounting_period_event WHERE period_key=? AND request_key=?", q.PeriodKey, q.RequestKey).Scan(&prior)
	if err == nil {
		if prior != action {
			return nil, status.Error(codes.AlreadyExists, "accounting period request key reused")
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return map[string]any{"period_key": q.PeriodKey, "status": action, "idempotent": true}, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM ledger_accounting_period WHERE period_key=? FOR UPDATE", q.PeriodKey).Scan(&state); err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "accounting period not found")
	} else if err != nil {
		return nil, err
	}
	if reopen {
		if state != "CLOSED" {
			return nil, status.Error(codes.FailedPrecondition, "only a closed accounting period can be reopened")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_accounting_period SET status='OPEN',reopened_by=?,reopened_at=UTC_TIMESTAMP(6) WHERE period_key=?", q.ActorID, q.PeriodKey); err != nil {
			return nil, err
		}
	} else {
		if state != "OPEN" {
			return nil, status.Error(codes.FailedPrecondition, "accounting period is not open")
		}
		var pending int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM ledger_adjustment_request WHERE status='APPROVED' AND accounting_date IS NULL AND DATE(created_at) BETWEEN (SELECT start_date FROM ledger_accounting_period WHERE period_key=?) AND (SELECT end_date FROM ledger_accounting_period WHERE period_key=?)", q.PeriodKey, q.PeriodKey).Scan(&pending); err != nil {
			return nil, err
		}
		if pending > 0 {
			return nil, status.Error(codes.FailedPrecondition, "approved adjustments must be posted or cancelled before period close")
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_accounting_period SET status='CLOSED',closed_by=?,closed_at=UTC_TIMESTAMP(6) WHERE period_key=?", q.ActorID, q.PeriodKey); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ledger_accounting_period_event(period_key,action,actor_id,reason,request_key) VALUES(?,?,?,?,?)", q.PeriodKey, action, q.ActorID, q.Reason, q.RequestKey); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ledger_financial_control_event(event_type,actor_id,request_key,details) VALUES(?,?,?,JSON_OBJECT('period_key',?,'reason',?))", "ACCOUNTING_PERIOD_"+action, q.ActorID, q.RequestKey, q.PeriodKey, q.Reason); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"period_key": q.PeriodKey, "status": action}, nil
}

var regexpPeriod = regexp.MustCompile(`^20[0-9]{2}-(0[1-9]|1[0-2])$`)

func (s Service) createTrialBalanceSnapshot(ctx context.Context, q financialControlCommand) (any, error) {
	if !validRequestKey(q.RequestKey) || !regexpCurrency.MatchString(q.Currency) {
		return nil, rpcwire.Bad("request key and three-letter currency are required")
	}
	var day string
	if err := s.DB.QueryRowContext(ctx, "SELECT CAST(CURDATE() AS CHAR)").Scan(&day); err != nil {
		return nil, err
	}
	if q.SnapshotDate != "" && q.SnapshotDate != day {
		return nil, status.Error(codes.InvalidArgument, "only a current-day snapshot can be generated from live account balances")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: false})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id uint64
	err = tx.QueryRowContext(ctx, "SELECT id FROM ledger_trial_balance_snapshot WHERE snapshot_date=? AND currency=?", day, q.Currency).Scan(&id)
	if err == nil {
		var state string
		if err = tx.QueryRowContext(ctx, "SELECT status FROM ledger_trial_balance_snapshot WHERE id=?", id).Scan(&state); err != nil {
			return nil, err
		}
		if state == "COMPLETED" || state == "RUNNING" {
			if err = tx.Commit(); err != nil {
				return nil, err
			}
			return map[string]any{"snapshot_id": id, "snapshot_date": day, "currency": q.Currency, "status": state, "idempotent": true}, nil
		}
		if state != "FAILED" {
			return nil, status.Error(codes.FailedPrecondition, "unknown trial balance snapshot state")
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM ledger_trial_balance_snapshot_line WHERE snapshot_id=?", id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ledger_trial_balance_snapshot SET status='RUNNING',account_count=0,debit_total=0,credit_total=0,created_by=?,completed_at=NULL WHERE id=?", q.ActorID, id); err != nil {
			return nil, err
		}
	} else if err == sql.ErrNoRows {
		res, e := tx.ExecContext(ctx, "INSERT INTO ledger_trial_balance_snapshot(snapshot_date,currency,status,created_by) VALUES(?,?,'RUNNING',?)", day, q.Currency, q.ActorID)
		if e != nil {
			return nil, e
		}
		lastID, e := res.LastInsertId()
		if e != nil {
			return nil, e
		}
		id = uint64(lastID)
	} else {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,account_key,account_type,currency,debit_total,credit_total FROM ledger_account WHERE currency=? ORDER BY id`, q.Currency)
	if err != nil {
		return nil, err
	}
	type line struct {
		id                  uint64
		key, kind, currency string
		debit, credit       int64
	}
	var all []line
	var debitTotal, creditTotal int64
	for rows.Next() {
		var v line
		if err = rows.Scan(&v.id, &v.key, &v.kind, &v.currency, &v.debit, &v.credit); err != nil {
			rows.Close()
			return nil, err
		}
		if v.debit < 0 || v.credit < 0 || debitTotal > math.MaxInt64-v.debit || creditTotal > math.MaxInt64-v.credit {
			rows.Close()
			return nil, errors.New("trial balance aggregate overflow")
		}
		debitTotal += v.debit
		creditTotal += v.credit
		all = append(all, v)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, v := range all {
		nd, nc := int64(0), int64(0)
		if v.debit > v.credit {
			nd = v.debit - v.credit
		} else {
			nc = v.credit - v.debit
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_trial_balance_snapshot_line(snapshot_id,account_id,account_key,account_type,currency,debit_total,credit_total,net_debit,net_credit) VALUES(?,?,?,?,?,?,?,?,?)`, id, v.id, v.key, v.kind, v.currency, v.debit, v.credit, nd, nc); err != nil {
			return nil, err
		}
	}
	state := "COMPLETED"
	if debitTotal != creditTotal {
		state = "FAILED"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE ledger_trial_balance_snapshot SET status=?,account_count=?,debit_total=?,credit_total=?,completed_at=UTC_TIMESTAMP(6) WHERE id=?", state, len(all), debitTotal, creditTotal, id); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ledger_financial_control_event(event_type,actor_id,request_key,details) VALUES('TRIAL_BALANCE_SNAPSHOT',?,?,JSON_OBJECT('snapshot_date',?,'snapshot_id',?,'status',?,'debit_total',?,'credit_total',?))", q.ActorID, q.RequestKey, day, id, state, debitTotal, creditTotal); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if state != "COMPLETED" {
		return map[string]any{"snapshot_id": id, "snapshot_date": day, "status": state, "debit_total": debitTotal, "credit_total": creditTotal}, status.Error(codes.FailedPrecondition, "trial balance does not balance")
	}
	return map[string]any{"snapshot_id": id, "snapshot_date": day, "status": state, "account_count": len(all), "debit_total": debitTotal, "credit_total": creditTotal}, nil
}

func (s Service) readTrialBalance(ctx context.Context, q financialControlCommand) (any, error) {
	if q.SnapshotDate == "" {
		if err := s.DB.QueryRowContext(ctx, "SELECT CAST(CURDATE() AS CHAR)").Scan(&q.SnapshotDate); err != nil {
			return nil, err
		}
	}
	if !regexpCurrency.MatchString(q.Currency) {
		return nil, rpcwire.Bad("currency is required")
	}
	var id uint64
	var state string
	var count int
	var debit, credit string
	if err := s.DB.QueryRowContext(ctx, "SELECT id,status,account_count,debit_total,credit_total FROM ledger_trial_balance_snapshot WHERE snapshot_date=? AND currency=?", q.SnapshotDate, q.Currency).Scan(&id, &state, &count, &debit, &credit); err == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "trial balance snapshot not found")
	} else if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT account_id,account_key,account_type,currency,debit_total,credit_total,net_debit,net_credit FROM ledger_trial_balance_snapshot_line WHERE snapshot_id=? ORDER BY account_id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		AccountID   uint64 `json:"account_id"`
		AccountKey  string `json:"account_key"`
		AccountType string `json:"account_type"`
		Currency    string `json:"currency"`
		Debit       int64  `json:"debit_total"`
		Credit      int64  `json:"credit_total"`
		NetDebit    int64  `json:"net_debit"`
		NetCredit   int64  `json:"net_credit"`
	}
	items := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.AccountID, &v.AccountKey, &v.AccountType, &v.Currency, &v.Debit, &v.Credit, &v.NetDebit, &v.NetCredit); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return map[string]any{"snapshot_id": id, "snapshot_date": q.SnapshotDate, "currency": q.Currency, "status": state, "account_count": count, "debit_total": debit, "credit_total": credit, "accounts": items}, rows.Err()
}

func (s Service) exportAdjustmentAudit(ctx context.Context, q financialControlCommand) (any, error) {
	if q.FromDate == "" || q.ToDate == "" {
		return nil, rpcwire.Bad("from_date and to_date are required")
	}
	from, err := time.Parse("2006-01-02", q.FromDate)
	if err != nil {
		return nil, rpcwire.Bad("invalid from_date")
	}
	to, err := time.Parse("2006-01-02", q.ToDate)
	if err != nil {
		return nil, rpcwire.Bad("invalid to_date")
	}
	if to.Before(from) || to.Sub(from) > 89*24*time.Hour {
		return nil, rpcwire.Bad("audit export range must be 0..90 days")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT e.created_at,e.adjustment_no,e.action,e.from_status,e.to_status,e.actor_id,e.reason,e.request_key,e.request_version,r.adjustment_type,r.currency,r.total_amount,r.journal_no FROM ledger_adjustment_event e JOIN ledger_adjustment_request r ON r.adjustment_no=e.adjustment_no WHERE e.created_at>=? AND e.created_at<? ORDER BY e.id LIMIT 5001`, from.Format("2006-01-02"), to.AddDate(0, 0, 1).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err = w.Write([]string{"created_at", "adjustment_no", "action", "from_status", "to_status", "actor_id", "reason", "request_key", "request_version", "adjustment_type", "currency", "total_amount_minor", "journal_no"}); err != nil {
		return nil, err
	}
	count := 0
	for rows.Next() {
		var ts time.Time
		var fields [11]string
		var version uint64
		dest := []any{&ts, &fields[0], &fields[1], &fields[2], &fields[3], &fields[4], &fields[5], &fields[6], &version, &fields[7], &fields[8], &fields[9], &fields[10]}
		if err = rows.Scan(dest...); err != nil {
			return nil, err
		}
		record := []string{ts.UTC().Format(time.RFC3339Nano), safeCSV(fields[0]), safeCSV(fields[1]), safeCSV(fields[2]), safeCSV(fields[3]), safeCSV(fields[4]), safeCSV(fields[5]), safeCSV(fields[6]), fmt.Sprint(version), safeCSV(fields[7]), safeCSV(fields[8]), safeCSV(fields[9]), safeCSV(fields[10])}
		if err = w.Write(record); err != nil {
			return nil, err
		}
		count++
		if count > 5000 {
			return nil, status.Error(codes.ResourceExhausted, "audit export exceeds 5000 rows; narrow the date range")
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	w.Flush()
	if err = w.Error(); err != nil {
		return nil, err
	}
	return map[string]any{"filename": fmt.Sprintf("ledger-adjustment-audit-%s-%s.csv", q.FromDate, q.ToDate), "content_type": "text/csv; charset=utf-8", "rows": count, "csv": b.String()}, nil
}

func safeCSV(value string) string {
	if value != "" && (value[0] == '=' || value[0] == '+' || value[0] == '-' || value[0] == '@' || value[0] == '\t' || value[0] == '\r') {
		return "'" + value
	}
	return value
}
