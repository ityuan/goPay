package ledger

import (
	"context"
	"database/sql"
	"time"

	"github.com/ityuan/goPay/pkg/dashboard"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func (s Service) dashboard(ctx context.Context, raw []byte) (any, error) {
	var q dashboard.Query
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	w, e := q.Window()
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	fees := func(from, to time.Time) (map[string]string, error) {
		var charged, refunded string
		e := tx.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(CASE WHEN event_type='payment.success' THEN fee_amount ELSE 0 END),0) AS CHAR),CAST(COALESCE(SUM(CASE WHEN event_type='refund.success' THEN fee_amount ELSE 0 END),0) AS CHAR) FROM ledger_journal WHERE currency='CNY' AND event_type IN ('payment.success','refund.success') AND occurred_at>=? AND occurred_at<? AND (?=0 OR merchant_id=?) AND (?=0 OR channel_id=?)`, from, to, q.MerchantID, q.MerchantID, q.ChannelID, q.ChannelID).Scan(&charged, &refunded)
		return map[string]string{"charged": charged, "refunded": refunded}, e
	}
	current, e := fees(w.Start, w.End)
	if e != nil {
		return nil, e
	}
	previous, e := fees(w.PreviousStart, w.PreviousEnd)
	if e != nil {
		return nil, e
	}
	result := map[string]any{"current": current, "previous": previous, "as_of": q.AsOf}
	if q.Funds && q.MerchantID > 0 {
		var balance, reserved string
		if e = tx.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(credit_total-debit_total),0) AS CHAR) FROM ledger_account WHERE status=1 AND currency='CNY' AND merchant_id=? AND account_key=CONCAT('merchant:payable:',?,':CNY')`, q.MerchantID, q.MerchantID).Scan(&balance); e != nil {
			return nil, e
		}
		if e = tx.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(amount),0) AS CHAR) FROM ledger_merchant_payout_batch WHERE merchant_id=? AND currency='CNY' AND state='PREPARED'`, q.MerchantID).Scan(&reserved); e != nil {
			return nil, e
		}
		result["funds"] = map[string]string{"book_balance": balance, "reserved": reserved}
	}
	if q.Reconciliation {
		mid, cid := q.MerchantID, q.ChannelID
		if q.GlobalTodos {
			mid, cid = 0, 0
		}
		var count int64
		if e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ledger_reconciliation_case c WHERE c.status<>'RESOLVED' AND (?=0 OR c.channel_id=?) AND (?=0 OR EXISTS(SELECT 1 FROM ledger_journal j WHERE j.pay_no=c.pay_no AND j.merchant_id=?))`, cid, cid, mid, mid).Scan(&count); e != nil {
			return nil, e
		}
		result["reconciliation_pending"] = count
	}
	return result, tx.Commit()
}
