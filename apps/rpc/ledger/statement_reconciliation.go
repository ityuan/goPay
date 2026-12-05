package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func normalizeSettlementLine(line SettlementLine) SettlementLine {
	line.TransactionType = strings.ToUpper(strings.TrimSpace(line.TransactionType))
	if line.TransactionType == "" {
		line.TransactionType = "PAYMENT"
	}
	line.ProviderTradeNo = strings.TrimSpace(line.ProviderTradeNo)
	line.ProviderRefundNo = strings.TrimSpace(line.ProviderRefundNo)
	line.PayNo = strings.TrimSpace(line.PayNo)
	line.Currency = strings.ToUpper(strings.TrimSpace(line.Currency))
	return line
}

func settlementExternalRef(line SettlementLine) string {
	if line.TransactionType == "REFUND" {
		return line.ProviderRefundNo
	}
	return line.ProviderTradeNo
}

func settlementRequestHash(v SettlementImport) ([32]byte, error) {
	lines := make([]SettlementLine, len(v.Lines))
	for i, line := range v.Lines {
		lines[i] = normalizeSettlementLine(line)
	}
	sort.Slice(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if a.TransactionType != b.TransactionType {
			return a.TransactionType < b.TransactionType
		}
		if settlementExternalRef(a) != settlementExternalRef(b) {
			return settlementExternalRef(a) < settlementExternalRef(b)
		}
		if a.PayNo != b.PayNo {
			return a.PayNo < b.PayNo
		}
		if a.Amount != b.Amount {
			return a.Amount < b.Amount
		}
		return a.Currency < b.Currency
	})
	payload := struct {
		ChannelID     uint64           `json:"channel_id"`
		Currency      string           `json:"currency"`
		StatementDate string           `json:"statement_date"`
		Lines         []SettlementLine `json:"lines"`
	}{v.ChannelID, v.Currency, v.StatementDate.Format("2006-01-02"), lines}
	raw, err := json.Marshal(payload)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

func (s Service) importSettlement(ctx context.Context, v SettlementImport) (any, error) {
	if !code.MatchString(v.BatchNo) || v.ChannelID == 0 || v.Currency != "CNY" ||
		v.StatementDate.IsZero() || len(v.Lines) == 0 || len(v.Lines) > 10000 {
		return nil, rpcwire.Bad("invalid settlement statement")
	}
	lines := make([]SettlementLine, len(v.Lines))
	for i, rawLine := range v.Lines {
		line := normalizeSettlementLine(rawLine)
		if line.Amount <= 0 || line.Currency != v.Currency ||
			(line.PayNo != "" && !code.MatchString(line.PayNo)) {
			return nil, rpcwire.Bad("invalid settlement line")
		}
		switch line.TransactionType {
		case "PAYMENT":
			if !code.MatchString(line.ProviderTradeNo) || line.ProviderRefundNo != "" {
				return nil, rpcwire.Bad("invalid payment statement reference")
			}
		case "REFUND":
			if !code.MatchString(line.ProviderRefundNo) || line.ProviderTradeNo != "" {
				return nil, rpcwire.Bad("invalid refund statement reference")
			}
		default:
			return nil, rpcwire.Bad("unsupported settlement transaction type")
		}
		lines[i] = line
	}
	v.Lines = lines
	requestHash, err := settlementRequestHash(v)
	if err != nil {
		return nil, err
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var oldState string
	var oldHash []byte
	var oldTotal, oldMatched, oldPayment, oldRefund int64
	var oldTotalLines, oldMatchedLines uint32
	err = tx.QueryRowContext(ctx, `SELECT state,request_hash,total_amount,matched_amount,
		payment_amount,refund_amount,total_lines,matched_lines
		FROM ledger_settlement_batch WHERE batch_no=? FOR UPDATE`, v.BatchNo,
	).Scan(&oldState, &oldHash, &oldTotal, &oldMatched, &oldPayment, &oldRefund, &oldTotalLines, &oldMatchedLines)
	if err == nil {
		if len(oldHash) != sha256.Size || string(oldHash) != string(requestHash[:]) {
			return nil, status.Error(codes.AlreadyExists, "settlement batch number already used with different or unverifiable content")
		}
		return map[string]any{
			"status": oldState, "total_amount": oldTotal, "matched_amount": oldMatched,
			"payment_amount": oldPayment, "refund_amount": oldRefund,
			"total_lines": oldTotalLines, "matched_lines": oldMatchedLines,
			"idempotent": true,
		}, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return nil, err
	}

	var dayBatch string
	err = tx.QueryRowContext(ctx, `SELECT batch_no FROM ledger_settlement_batch
		WHERE channel_id=? AND currency=? AND statement_date=? FOR UPDATE`,
		v.ChannelID, v.Currency, v.StatementDate.Format("2006-01-02"),
	).Scan(&dayBatch)
	if err == nil {
		return nil, status.Error(codes.AlreadyExists, "a settlement batch already exists for this channel and statement date")
	}
	if err != sql.ErrNoRows {
		return nil, err
	}

	type lineResult struct {
		line  SettlementLine
		state string
		hash  []byte
	}
	items := make([]lineResult, 0, len(lines))
	seen := make(map[string]bool, len(lines))
	var paymentAmount, refundAmount, matchedPayment, matchedRefund int64
	var matchedLines uint32

	for _, line := range lines {
		ref := line.TransactionType + ":" + settlementExternalRef(line)
		duplicate := seen[ref]
		seen[ref] = true
		raw, marshalErr := json.Marshal(line)
		if marshalErr != nil {
			return nil, marshalErr
		}
		digest := sha256.Sum256(raw)
		state := "MISSING"

		if line.TransactionType == "PAYMENT" {
			if paymentAmount > math.MaxInt64-line.Amount {
				return nil, rpcwire.Bad("statement payment total overflow")
			}
			paymentAmount += line.Amount
		} else {
			if refundAmount > math.MaxInt64-line.Amount {
				return nil, rpcwire.Bad("statement refund total overflow")
			}
			refundAmount += line.Amount
		}

		if duplicate {
			state = "DUPLICATE"
		} else if line.TransactionType == "PAYMENT" {
			var payNo, currency string
			var amount int64
			queryErr := tx.QueryRowContext(ctx, `SELECT pay_no,amount,currency FROM ledger_journal
				WHERE provider_trade_no=? AND event_type='payment.success' AND channel_id=? FOR UPDATE`,
				line.ProviderTradeNo, v.ChannelID,
			).Scan(&payNo, &amount, &currency)
			if queryErr == nil {
				if amount == line.Amount && currency == line.Currency && (line.PayNo == "" || line.PayNo == payNo) {
					state = "MATCHED"
					matchedPayment += line.Amount
					matchedLines++
				} else {
					state = "AMOUNT_MISMATCH"
				}
			} else if queryErr != sql.ErrNoRows {
				return nil, queryErr
			}
		} else {
			var payNo, currency string
			var amount int64
			queryErr := tx.QueryRowContext(ctx, `SELECT pay_no,amount,currency FROM ledger_refund
				WHERE provider_refund_no=? AND channel_id=? AND status='SUCCESS' FOR UPDATE`,
				line.ProviderRefundNo, v.ChannelID,
			).Scan(&payNo, &amount, &currency)
			if queryErr == nil {
				if amount == line.Amount && currency == line.Currency && (line.PayNo == "" || line.PayNo == payNo) {
					state = "MATCHED"
					matchedRefund += line.Amount
					matchedLines++
				} else {
					state = "AMOUNT_MISMATCH"
				}
			} else if queryErr != sql.ErrNoRows {
				return nil, queryErr
			}
		}
		items = append(items, lineResult{line: line, state: state, hash: digest[:]})
	}

	totalAmount := paymentAmount - refundAmount
	matchedAmount := matchedPayment - matchedRefund
	batchState := "MATCHED"
	if int(matchedLines) != len(lines) {
		batchState = "MISMATCH"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ledger_settlement_batch
		(batch_no,channel_id,currency,statement_date,total_amount,matched_amount,state,
		 request_hash,total_lines,matched_lines,payment_amount,refund_amount)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.BatchNo, v.ChannelID, v.Currency, v.StatementDate.Format("2006-01-02"),
		totalAmount, matchedAmount, batchState, requestHash[:], len(lines), matchedLines,
		paymentAmount, refundAmount,
	)
	if err != nil {
		return nil, err
	}

	for i, item := range items {
		line := item.line
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_settlement_line
			(batch_no,transaction_type,line_no,provider_trade_no,provider_refund_no,pay_no,
			 amount,currency,state,raw_hash)
			VALUES(?,?,?,?,?,?,?,?,?,?)`,
			v.BatchNo, line.TransactionType, i+1, line.ProviderTradeNo, line.ProviderRefundNo,
			line.PayNo, line.Amount, line.Currency, item.state, item.hash,
		); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"status": batchState, "total_amount": totalAmount, "matched_amount": matchedAmount,
		"payment_amount": paymentAmount, "refund_amount": refundAmount,
		"total_lines": len(lines), "matched_lines": matchedLines,
	}, tx.Commit()
}

func (s Service) postSettlement(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		BatchNo string `json:"batch_no"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !code.MatchString(q.BatchNo) {
		return nil, rpcwire.Bad("invalid batch number")
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var channel uint64
	var currency, state string
	var amount int64
	var totalLines, matchedLines uint32
	err = tx.QueryRowContext(ctx, `SELECT channel_id,currency,state,matched_amount,total_lines,matched_lines
		FROM ledger_settlement_batch WHERE batch_no=? FOR UPDATE`, q.BatchNo,
	).Scan(&channel, &currency, &state, &amount, &totalLines, &matchedLines)
	if err != nil {
		return nil, err
	}
	if state == "SETTLED" {
		return map[string]string{"status": "SETTLED"}, tx.Commit()
	}
	if state != "MATCHED" || totalLines == 0 || matchedLines != totalLines {
		return nil, status.Error(codes.FailedPrecondition, "settlement batch is not fully matched")
	}

	if amount != 0 {
		journalAmount := amount
		if journalAmount < 0 {
			journalAmount = -journalAmount
		}
		idem := "settlement:" + q.BatchNo
		exists, existsErr := s.existing(tx, idem, "channel.settlement", q.BatchNo, "", "", currency, 0, channel, journalAmount, 0)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			bank, accountErr := s.account(tx, "platform:bank-cash:"+currency, "ASSET", currency, 0, 0)
			if accountErr != nil {
				return nil, accountErr
			}
			clearing, accountErr := s.account(tx, fmt.Sprintf("channel:receivable:%d:%s", channel, currency), "ASSET", currency, 0, channel)
			if accountErr != nil {
				return nil, accountErr
			}
			var debit, credit int64
			if accountErr = tx.QueryRowContext(ctx, "SELECT debit_total,credit_total FROM ledger_account WHERE id=? FOR UPDATE", clearing).Scan(&debit, &credit); accountErr != nil {
				return nil, accountErr
			}
			entries := []entry{{bank, "DEBIT", journalAmount}, {clearing, "CREDIT", journalAmount}}
			if amount > 0 {
				if debit-credit < amount {
					return nil, status.Error(codes.FailedPrecondition, "settlement exceeds channel receivable balance")
				}
			} else {
				if credit-debit < journalAmount {
					return nil, status.Error(codes.FailedPrecondition, "negative settlement exceeds channel credit balance")
				}
				entries = []entry{{clearing, "DEBIT", journalAmount}, {bank, "CREDIT", journalAmount}}
			}
			if _, err = s.journal(tx, idem, "channel.settlement", q.BatchNo, "", 0, "", currency, channel, journalAmount, 0, time.Now(), entries); err != nil {
				return nil, err
			}
		}
	}
	result, err := tx.ExecContext(ctx, "UPDATE ledger_settlement_batch SET state='SETTLED' WHERE batch_no=? AND state='MATCHED'", q.BatchNo)
	if err != nil {
		return nil, err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if updated != 1 {
		return nil, status.Error(codes.Aborted, "settlement batch state changed")
	}
	return map[string]string{"status": "SETTLED"}, tx.Commit()
}

type normalizedReconciliationLine struct {
	line      ReconciliationLine
	eventType string
}

func normalizeReconciliationLine(line ReconciliationLine) normalizedReconciliationLine {
	line.EventType = strings.ToUpper(strings.TrimSpace(line.EventType))
	if line.EventType == "" {
		if strings.TrimSpace(line.PayNo) != "" {
			line.EventType = "PAYMENT"
		} else {
			line.EventType = "PAYOUT"
		}
	}
	line.ExternalRef = strings.TrimSpace(line.ExternalRef)
	line.PayNo = strings.TrimSpace(line.PayNo)
	line.Currency = strings.ToUpper(strings.TrimSpace(line.Currency))
	return normalizedReconciliationLine{line: line, eventType: line.EventType}
}

func reconciliationRequestHash(v ReconciliationRun, lines []normalizedReconciliationLine) ([32]byte, error) {
	sorted := make([]ReconciliationLine, len(lines))
	for i, normalized := range lines {
		sorted[i] = normalized.line
		sorted[i].EventType = normalized.eventType
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.EventType != b.EventType {
			return a.EventType < b.EventType
		}
		if a.ExternalRef != b.ExternalRef {
			return a.ExternalRef < b.ExternalRef
		}
		if a.PayNo != b.PayNo {
			return a.PayNo < b.PayNo
		}
		if a.Amount != b.Amount {
			return a.Amount < b.Amount
		}
		return a.Currency < b.Currency
	})
	payload := struct {
		Source        string               `json:"source"`
		ChannelID     uint64               `json:"channel_id"`
		StatementDate string               `json:"statement_date"`
		Lines         []ReconciliationLine `json:"lines"`
	}{v.Source, v.ChannelID, v.StatementDate.Format("2006-01-02"), sorted}
	raw, err := json.Marshal(payload)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

func statementDateBounds(value time.Time) (time.Time, time.Time) {
	year, month, day := value.Date()
	start := time.Date(year, month, day, 0, 0, 0, 0, value.Location()).UTC()
	end := time.Date(year, month, day+1, 0, 0, 0, 0, value.Location()).UTC()
	return start, end
}

func (s Service) reconcile(ctx context.Context, v ReconciliationRun) (any, error) {
	if !code.MatchString(v.RunNo) || !code.MatchString(v.Source) || v.StatementDate.IsZero() ||
		len(v.Lines) > 10000 || (len(v.Lines) == 0 && v.ChannelID == 0) {
		return nil, rpcwire.Bad("invalid reconciliation run")
	}
	lines := make([]normalizedReconciliationLine, len(v.Lines))
	for i, rawLine := range v.Lines {
		line := normalizeReconciliationLine(rawLine)
		if !code.MatchString(line.line.ExternalRef) || (line.line.PayNo != "" && !code.MatchString(line.line.PayNo)) ||
			line.line.Amount <= 0 || line.line.Currency != "CNY" {
			return nil, rpcwire.Bad("invalid reconciliation line")
		}
		switch line.eventType {
		case "PAYMENT", "REFUND":
			if v.ChannelID == 0 {
				return nil, rpcwire.Bad("channel is required for payment and refund reconciliation")
			}
		case "PAYOUT":
		default:
			return nil, rpcwire.Bad("unsupported reconciliation event type")
		}
		lines[i] = line
	}
	requestHash, err := reconciliationRequestHash(v, lines)
	if err != nil {
		return nil, err
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var oldState string
	var oldHash []byte
	err = tx.QueryRowContext(ctx, "SELECT state,request_hash FROM ledger_reconciliation_run WHERE run_no=? FOR UPDATE", v.RunNo).Scan(&oldState, &oldHash)
	if err == nil {
		if len(oldHash) != sha256.Size || string(oldHash) != string(requestHash[:]) {
			return nil, status.Error(codes.AlreadyExists, "reconciliation run number already used with different or unverifiable content")
		}
		return map[string]any{"status": oldState, "idempotent": true}, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return nil, err
	}

	start, end := statementDateBounds(v.StatementDate)
	seen := make(map[string]bool, len(lines))
	type reconciliationResult struct {
		line      ReconciliationLine
		eventType string
		expected  int64
		state     string
	}
	items := make([]reconciliationResult, 0, len(lines))
	var matched, mismatch uint32

	for _, normalized := range lines {
		line, eventType := normalized.line, normalized.eventType
		key := eventType + ":" + line.ExternalRef
		state := "MISSING"
		var expected int64
		if seen[key] {
			state = "DUPLICATE"
		} else {
			seen[key] = true
			var payNo, currency string
			var queryErr error
			switch eventType {
			case "PAYMENT":
				queryErr = tx.QueryRowContext(ctx, `SELECT pay_no,amount,currency FROM ledger_journal
					WHERE provider_trade_no=? AND event_type='payment.success' AND channel_id=?
					  AND occurred_at>=? AND occurred_at<? FOR UPDATE`,
					line.ExternalRef, v.ChannelID, start, end,
				).Scan(&payNo, &expected, &currency)
			case "REFUND":
				queryErr = tx.QueryRowContext(ctx, `SELECT pay_no,amount,currency FROM ledger_journal
					WHERE provider_trade_no=? AND event_type='refund.success' AND channel_id=?
					  AND occurred_at>=? AND occurred_at<? FOR UPDATE`,
					line.ExternalRef, v.ChannelID, start, end,
				).Scan(&payNo, &expected, &currency)
			case "PAYOUT":
				queryErr = tx.QueryRowContext(ctx, `SELECT pay_no,amount,currency FROM ledger_journal
					WHERE provider_trade_no=? AND event_type='merchant.payout'
					  AND occurred_at>=? AND occurred_at<? FOR UPDATE`,
					line.ExternalRef, start, end,
				).Scan(&payNo, &expected, &currency)
			}
			if queryErr == nil {
				if expected == line.Amount && currency == line.Currency && (line.PayNo == "" || line.PayNo == payNo) {
					state = "MATCHED"
				} else {
					state = "AMOUNT_MISMATCH"
				}
			} else if queryErr != sql.ErrNoRows {
				return nil, queryErr
			}
		}
		if state == "MATCHED" {
			matched++
		} else {
			mismatch++
		}
		items = append(items, reconciliationResult{line: line, eventType: eventType, expected: expected, state: state})
	}

	// A complete channel-day reconciliation must also report ledger entries
	// absent from the external statement, not only rows present in the file.
	if v.ChannelID > 0 {
		rows, queryErr := tx.QueryContext(ctx, `SELECT event_type,provider_trade_no,pay_no,amount,currency
			FROM ledger_journal
			WHERE channel_id=? AND event_type IN ('payment.success','refund.success')
			  AND occurred_at>=? AND occurred_at<? ORDER BY id`, v.ChannelID, start, end)
		if queryErr != nil {
			return nil, queryErr
		}
		for rows.Next() {
			var journalType, externalRef, payNo, currency string
			var amount int64
			if queryErr = rows.Scan(&journalType, &externalRef, &payNo, &amount, &currency); queryErr != nil {
				rows.Close()
				return nil, queryErr
			}
			eventType := "PAYMENT"
			if journalType == "refund.success" {
				eventType = "REFUND"
			}
			key := eventType + ":" + externalRef
			if !seen[key] {
				seen[key] = true
				items = append(items, reconciliationResult{
					line:      ReconciliationLine{EventType: eventType, ExternalRef: externalRef, PayNo: payNo, Amount: 0, Currency: currency},
					eventType: eventType, expected: amount, state: "MISSING",
				})
				mismatch++
			}
		}
		queryErr = rows.Err()
		rows.Close()
		if queryErr != nil {
			return nil, queryErr
		}
	}

	runState := "COMPLETED"
	if mismatch > 0 {
		runState = "MISMATCH"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_run
		(run_no,source,channel_id,statement_date,total_lines,matched_lines,mismatch_lines,state,request_hash)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		v.RunNo, v.Source, v.ChannelID, v.StatementDate.Format("2006-01-02"),
		len(items), matched, mismatch, runState, requestHash[:],
	)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger_reconciliation_item
			(run_no,external_ref,event_type,pay_no,expected_amount,actual_amount,currency,state)
			VALUES(?,?,?,?,?,?,?,?)`,
			v.RunNo, item.line.ExternalRef, item.eventType, item.line.PayNo,
			item.expected, item.line.Amount, item.line.Currency, item.state,
		); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"status": runState, "total_lines": len(items),
		"matched_lines": matched, "mismatch_lines": mismatch,
	}, tx.Commit()
}

func (s Service) reconciliationRuns(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		Source string `json:"source"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT run_no,source,channel_id,statement_date,total_lines,
		matched_lines,mismatch_lines,state,created_at FROM ledger_reconciliation_run
		WHERE (?='' OR source=?) ORDER BY created_at DESC LIMIT 200`, q.Source, q.Source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		RunNo     string    `json:"run_no"`
		Source    string    `json:"source"`
		ChannelID uint64    `json:"channel_id"`
		Date      time.Time `json:"statement_date"`
		Total     uint32    `json:"total_lines"`
		Matched   uint32    `json:"matched_lines"`
		Mismatch  uint32    `json:"mismatch_lines"`
		State     string    `json:"state"`
		Created   time.Time `json:"created_at"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.RunNo, &v.Source, &v.ChannelID, &v.Date, &v.Total, &v.Matched, &v.Mismatch, &v.State, &v.Created); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type ReconciliationItem struct {
	ExternalRef    string    `json:"external_ref"`
	EventType      string    `json:"event_type"`
	PayNo          string    `json:"pay_no"`
	ExpectedAmount int64     `json:"expected_amount"`
	ActualAmount   int64     `json:"actual_amount"`
	Currency       string    `json:"currency"`
	State          string    `json:"state"`
	CreatedAt      time.Time `json:"created_at"`
}

func (s Service) reconciliationItems(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		RunNo string `json:"run_no"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !code.MatchString(q.RunNo) {
		return nil, rpcwire.Bad("invalid reconciliation run number")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT external_ref,event_type,pay_no,expected_amount,
		actual_amount,currency,state,created_at FROM ledger_reconciliation_item
		WHERE run_no=? ORDER BY id LIMIT 10000`, q.RunNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReconciliationItem{}
	for rows.Next() {
		var v ReconciliationItem
		if err = rows.Scan(&v.ExternalRef, &v.EventType, &v.PayNo, &v.ExpectedAmount, &v.ActualAmount, &v.Currency, &v.State, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
