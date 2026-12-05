package ledger

import (
	"context"
	"database/sql"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type settlementSummary struct {
	BatchNo       string    `json:"batch_no"`
	ChannelID     uint64    `json:"channel_id"`
	Currency      string    `json:"currency"`
	StatementDate time.Time `json:"statement_date"`
	TotalAmount   int64     `json:"total_amount"`
	MatchedAmount int64     `json:"matched_amount"`
	State         string    `json:"state"`
	TotalLines    uint32    `json:"total_lines"`
	MatchedLines  uint32    `json:"matched_lines"`
	PaymentAmount int64     `json:"payment_amount"`
	RefundAmount  int64     `json:"refund_amount"`
}

const settlementColumns = "batch_no,channel_id,currency,statement_date,total_amount,matched_amount,state,total_lines,matched_lines,payment_amount,refund_amount"

func readSettlement(row interface{ Scan(...any) error }) (settlementSummary, error) {
	var v settlementSummary
	e := row.Scan(&v.BatchNo, &v.ChannelID, &v.Currency, &v.StatementDate, &v.TotalAmount, &v.MatchedAmount, &v.State, &v.TotalLines, &v.MatchedLines, &v.PaymentAmount, &v.RefundAmount)
	return v, e
}

func (s Service) settlementList(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		ChannelID     uint64 `json:"channel_id"`
		State         string `json:"state"`
		StatementDate string `json:"statement_date"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.State != "" && q.State != "IMPORTED" && q.State != "MATCHED" && q.State != "MISMATCH" && q.State != "SETTLED" {
		return nil, rpcwire.Bad("invalid settlement state")
	}
	if q.StatementDate != "" {
		if _, e := time.Parse("2006-01-02", q.StatementDate); e != nil {
			return nil, rpcwire.Bad("invalid statement date")
		}
	}
	query := "SELECT " + settlementColumns + " FROM ledger_settlement_batch WHERE (?=0 OR channel_id=?) AND (?='' OR state=?)"
	args := []any{q.ChannelID, q.ChannelID, q.State, q.State}
	if q.StatementDate != "" {
		query += " AND statement_date=?"
		args = append(args, q.StatementDate)
	}
	query += " ORDER BY statement_date DESC,batch_no DESC LIMIT 200"
	rows, e := s.DB.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []settlementSummary{}
	for rows.Next() {
		v, e := readSettlement(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) settlementDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		BatchNo string `json:"batch_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !code.MatchString(q.BatchNo) {
		return nil, rpcwire.Bad("invalid batch number")
	}
	v, e := readSettlement(s.DB.QueryRowContext(ctx, "SELECT "+settlementColumns+" FROM ledger_settlement_batch WHERE batch_no=?", q.BatchNo))
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "settlement batch not found")
	}
	return v, e
}

type settlementLineView struct {
	LineNo           uint32 `json:"line_no"`
	TransactionType  string `json:"transaction_type"`
	ProviderTradeNo  string `json:"provider_trade_no"`
	ProviderRefundNo string `json:"provider_refund_no"`
	PayNo            string `json:"pay_no"`
	Amount           int64  `json:"amount"`
	Currency         string `json:"currency"`
	State            string `json:"state"`
}

func (s Service) settlementLines(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		BatchNo   string `json:"batch_no"`
		AfterLine uint32 `json:"after_line"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !code.MatchString(q.BatchNo) {
		return nil, rpcwire.Bad("invalid batch number")
	}
	var found int
	if e := s.DB.QueryRowContext(ctx, "SELECT 1 FROM ledger_settlement_batch WHERE batch_no=?", q.BatchNo).Scan(&found); e != nil {
		if e == sql.ErrNoRows {
			return nil, status.Error(codes.NotFound, "settlement batch not found")
		}
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT line_no,transaction_type,COALESCE(provider_trade_no,''),COALESCE(provider_refund_no,''),COALESCE(pay_no,''),amount,currency,state FROM ledger_settlement_line WHERE batch_no=? AND line_no>? ORDER BY line_no LIMIT 201", q.BatchNo, q.AfterLine)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []settlementLineView{}
	for rows.Next() {
		var v settlementLineView
		if e = rows.Scan(&v.LineNo, &v.TransactionType, &v.ProviderTradeNo, &v.ProviderRefundNo, &v.PayNo, &v.Amount, &v.Currency, &v.State); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	more := len(out) > 200
	if more {
		out = out[:200]
	}
	var next uint32
	if len(out) > 0 {
		next = out[len(out)-1].LineNo
	}
	return map[string]any{"items": out, "has_more": more, "next_line": next}, nil
}
