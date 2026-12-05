package ledger

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type JournalDetail struct {
	JournalNo       string         `json:"journal_no"`
	EventType       string         `json:"event_type"`
	BizNo           string         `json:"biz_no"`
	PayNo           string         `json:"pay_no"`
	MerchantID      uint64         `json:"merchant_id"`
	ChannelID       uint64         `json:"channel_id"`
	ProviderTradeNo string         `json:"provider_trade_no"`
	Currency        string         `json:"currency"`
	Amount          int64          `json:"amount"`
	FeeAmount       int64          `json:"fee_amount"`
	State           string         `json:"state"`
	OccurredAt      time.Time      `json:"occurred_at"`
	CreatedAt       time.Time      `json:"created_at"`
	Entries         []JournalEntry `json:"entries"`
}
type JournalEntry struct {
	AccountKey  string `json:"account_key"`
	AccountType string `json:"account_type"`
	Direction   string `json:"direction"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency"`
}

func (s Service) journalDetail(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		JournalNo string `json:"journal_no"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !code.MatchString(q.JournalNo) {
		return nil, rpcwire.Bad("invalid journal number")
	}
	var v JournalDetail
	err := s.DB.QueryRowContext(ctx, `SELECT journal_no,event_type,biz_no,pay_no,merchant_id,channel_id,provider_trade_no,currency,amount,fee_amount,state,occurred_at,created_at
 FROM ledger_journal WHERE journal_no=?`, q.JournalNo).Scan(&v.JournalNo, &v.EventType, &v.BizNo, &v.PayNo, &v.MerchantID, &v.ChannelID, &v.ProviderTradeNo, &v.Currency, &v.Amount, &v.FeeAmount, &v.State, &v.OccurredAt, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "journal not found")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.account_key,a.account_type,e.direction,e.amount,e.currency
 FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id JOIN ledger_account a ON a.id=e.account_id
 WHERE j.journal_no=? ORDER BY e.id`, q.JournalNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	v.Entries = []JournalEntry{}
	var debit, credit big.Int
	for rows.Next() {
		var e JournalEntry
		if err = rows.Scan(&e.AccountKey, &e.AccountType, &e.Direction, &e.Amount, &e.Currency); err != nil {
			return nil, err
		}
		if e.Direction == "DEBIT" {
			debit.Add(&debit, big.NewInt(e.Amount))
		} else if e.Direction == "CREDIT" {
			credit.Add(&credit, big.NewInt(e.Amount))
		} else {
			return nil, status.Error(codes.DataLoss, "invalid journal entry direction")
		}
		v.Entries = append(v.Entries, e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(v.Entries) < 2 || debit.Cmp(&credit) != 0 {
		return nil, status.Error(codes.DataLoss, "journal entry integrity check failed")
	}
	return v, nil
}

type AccountActivity struct {
	AccountKey   string                 `json:"account_key"`
	AccountType  string                 `json:"account_type"`
	Currency     string                 `json:"currency"`
	MerchantID   uint64                 `json:"merchant_id"`
	ChannelID    uint64                 `json:"channel_id"`
	DebitTotal   int64                  `json:"debit_total"`
	CreditTotal  int64                  `json:"credit_total"`
	BalanceMinor int64                  `json:"current_balance_minor"`
	Entries      []AccountActivityEntry `json:"entries"`
}
type AccountActivityEntry struct {
	JournalNo       string    `json:"journal_no"`
	EventType       string    `json:"event_type"`
	BizNo           string    `json:"biz_no"`
	PayNo           string    `json:"pay_no"`
	ProviderTradeNo string    `json:"provider_trade_no"`
	Direction       string    `json:"direction"`
	Amount          int64     `json:"amount"`
	OccurredAt      time.Time `json:"occurred_at"`
}

func (s Service) accountActivity(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		AccountKey string `json:"account_key"`
		FromDate   string `json:"from_date"`
		ToDate     string `json:"to_date"`
		Limit      int    `json:"limit"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	q.AccountKey = strings.TrimSpace(q.AccountKey)
	if q.AccountKey == "" || len(q.AccountKey) > 160 || strings.ContainsAny(q.AccountKey, "\r\n") {
		return nil, rpcwire.Bad("invalid account_key")
	}
	if q.Limit == 0 {
		q.Limit = 200
	}
	if q.Limit < 1 || q.Limit > 1000 {
		return nil, rpcwire.Bad("limit must be between 1 and 1000")
	}
	now := time.Now().UTC().Truncate(24 * time.Hour)
	from := now.AddDate(0, 0, -365)
	to := now.AddDate(0, 0, 1)
	var err error
	if q.FromDate != "" {
		from, err = time.ParseInLocation("2006-01-02", q.FromDate, time.UTC)
		if err != nil {
			return nil, rpcwire.Bad("invalid from_date")
		}
	}
	if q.ToDate != "" {
		d, e := time.ParseInLocation("2006-01-02", q.ToDate, time.UTC)
		if e != nil {
			return nil, rpcwire.Bad("invalid to_date")
		}
		to = d.AddDate(0, 0, 1)
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, rpcwire.Bad("account activity range must be 1 to 366 days")
	}
	var out AccountActivity
	err = s.DB.QueryRowContext(ctx, `SELECT account_key,account_type,currency,merchant_id,channel_id,debit_total,credit_total,debit_total-credit_total
 FROM ledger_account WHERE account_key=?`, q.AccountKey).Scan(&out.AccountKey, &out.AccountType, &out.Currency, &out.MerchantID, &out.ChannelID, &out.DebitTotal, &out.CreditTotal, &out.BalanceMinor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "ledger account not found")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT j.journal_no,j.event_type,j.biz_no,j.pay_no,j.provider_trade_no,e.direction,e.amount,j.occurred_at
 FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id JOIN ledger_account a ON a.id=e.account_id
 WHERE a.account_key=? AND j.occurred_at>=? AND j.occurred_at<?
 ORDER BY j.occurred_at DESC,j.id DESC,e.id DESC LIMIT ?`, q.AccountKey, from, to, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out.Entries = []AccountActivityEntry{}
	for rows.Next() {
		var v AccountActivityEntry
		if err = rows.Scan(&v.JournalNo, &v.EventType, &v.BizNo, &v.PayNo, &v.ProviderTradeNo, &v.Direction, &v.Amount, &v.OccurredAt); err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, v)
	}
	return out, rows.Err()
}
