package ledger

import (
	"context"
	"database/sql"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func appendHold(ctx context.Context, tx *sql.Tx, no, event string, amount int64) error {
	_, e := tx.ExecContext(ctx, "INSERT INTO ledger_payout_hold_event(batch_no,event_type,amount) VALUES(?,?,?)", no, event, amount)
	return e
}

type holdRow struct {
	BatchNo       string     `json:"batch_no"`
	MerchantID    uint64     `json:"merchant_id"`
	Amount        int64      `json:"amount"`
	Currency      string     `json:"currency"`
	State         string     `json:"state"`
	FrozenMinor   int64      `json:"frozen_minor"`
	CreatedAt     time.Time  `json:"created_at"`
	PaidAt        *time.Time `json:"paid_at"`
	BankReference string     `json:"bank_reference"`
}

const holdCols = "batch_no,merchant_id,amount,currency,state,CASE WHEN state='PREPARED' THEN amount ELSE 0 END,created_at,paid_at,COALESCE(bank_reference,'')"

func scanHold(r interface{ Scan(...any) error }) (holdRow, error) {
	var v holdRow
	e := r.Scan(&v.BatchNo, &v.MerchantID, &v.Amount, &v.Currency, &v.State, &v.FrozenMinor, &v.CreatedAt, &v.PaidAt, &v.BankReference)
	return v, e
}

func (s Service) holdQuery(ctx context.Context, action string, raw []byte) (any, error) {
	if action == "ledger.hold.get" {
		var q struct {
			BatchNo string `json:"batch_no"`
		}
		if e := rpcwire.Decode(raw, &q); e != nil {
			return nil, e
		}
		if !code.MatchString(q.BatchNo) || len(q.BatchNo) > 64 {
			return nil, rpcwire.Bad("invalid batch number")
		}
		v, e := scanHold(s.DB.QueryRowContext(ctx, "SELECT "+holdCols+" FROM ledger_merchant_payout_batch WHERE batch_no=?", q.BatchNo))
		if e == sql.ErrNoRows {
			return nil, status.Error(codes.NotFound, "hold not found")
		}
		if e != nil {
			return nil, e
		}
		rows, e := s.DB.QueryContext(ctx, "SELECT event_type,amount,created_at FROM ledger_payout_hold_event WHERE batch_no=? ORDER BY id", q.BatchNo)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		events := []map[string]any{}
		for rows.Next() {
			var kind string
			var amount int64
			var at time.Time
			if e = rows.Scan(&kind, &amount, &at); e != nil {
				return nil, e
			}
			events = append(events, map[string]any{"event_type": kind, "amount": amount, "created_at": at})
		}
		return map[string]any{"hold": v, "events": events, "scope": "PAYOUT_RESERVATION"}, rows.Err()
	}
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		State      string `json:"state"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.State != "" && q.State != "PREPARED" && q.State != "PAID" && q.State != "FAILED" {
		return nil, rpcwire.Bad("invalid hold state")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT "+holdCols+" FROM ledger_merchant_payout_batch WHERE (?=0 OR merchant_id=?) AND (?='' OR state=?) ORDER BY created_at DESC,batch_no DESC LIMIT 200", q.MerchantID, q.MerchantID, q.State, q.State)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []holdRow{}
	for rows.Next() {
		v, e := scanHold(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
