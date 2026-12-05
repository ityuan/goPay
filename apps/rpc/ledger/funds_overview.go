package ledger

import (
	"context"
	"database/sql"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

type fundsAccountTotal struct {
	AccountType string `json:"account_type"`
	Count       uint64 `json:"count"`
	Debit       string `json:"debit_total"`
	Credit      string `json:"credit_total"`
	Net         string `json:"net_debit"`
}

func (s Service) fundsOverview(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		Currency   string `json:"currency"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.Currency == "" {
		q.Currency = "CNY"
	}
	if q.Currency != "CNY" {
		return nil, rpcwire.Bad("unsupported currency")
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var at time.Time
	if e = tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&at); e != nil {
		return nil, e
	}
	var payable, receivable, bank string
	var count uint64
	e = tx.QueryRowContext(ctx, `SELECT COUNT(*),
 COALESCE(SUM(CASE WHEN account_key LIKE 'merchant:payable:%' THEN credit_total-debit_total ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN account_key LIKE 'channel:receivable:%' THEN debit_total-credit_total ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN account_key=CONCAT('platform:bank-cash:',currency) THEN debit_total-credit_total ELSE 0 END),0)
 FROM ledger_account WHERE status=1 AND currency=? AND (?=0 OR merchant_id=?)`, q.Currency, q.MerchantID, q.MerchantID).Scan(&count, &payable, &receivable, &bank)
	if e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT account_type,COUNT(*),COALESCE(SUM(debit_total),0),COALESCE(SUM(credit_total),0),COALESCE(SUM(debit_total)-SUM(credit_total),0)
 FROM ledger_account WHERE status=1 AND currency=? AND (?=0 OR merchant_id=?) GROUP BY account_type ORDER BY account_type`, q.Currency, q.MerchantID, q.MerchantID)
	if e != nil {
		return nil, e
	}
	totals := []fundsAccountTotal{}
	for rows.Next() {
		var v fundsAccountTotal
		if e = rows.Scan(&v.AccountType, &v.Count, &v.Debit, &v.Credit, &v.Net); e != nil {
			rows.Close()
			return nil, e
		}
		totals = append(totals, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	result := map[string]any{"currency": q.Currency, "merchant_id": q.MerchantID, "as_of": at, "account_count": count, "merchant_payable": payable, "accounts": totals}
	if q.MerchantID == 0 {
		result["channel_receivable"] = receivable
		result["bank_book_balance"] = bank
	}
	return result, tx.Commit()
}
