package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
)

type ScopeSnapshot struct {
	DailyEnabled bool   `json:"daily_enabled"`
	Limit        int64  `json:"limit"`
	Success      int64  `json:"success_amount"`
	Pending      int64  `json:"pending_amount"`
	Remaining    *int64 `json:"remaining"`
}
type Snapshot struct {
	Day      string         `json:"business_date"`
	Platform ScopeSnapshot  `json:"platform"`
	Merchant *ScopeSnapshot `json:"merchant,omitempty"`
}

func (s QuotaStore) Snapshot(ctx context.Context, channel, merchant uint64) (Snapshot, error) {
	var out Snapshot
	if s.DB == nil || s.Zone == nil {
		return out, errors.New("quota store not initialized")
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	utc, e := dbNow(ctx, tx)
	if e != nil {
		return out, e
	}
	out.Day = utc.In(s.Zone).Format("2006-01-02")
	read := func(mid uint64) (ScopeSnapshot, error) {
		var v ScopeSnapshot
		var raw []byte
		if mid == 0 {
			e = tx.QueryRowContext(ctx, "SELECT trade_limit FROM payment_channel WHERE id=?", channel).Scan(&raw)
		} else {
			e = tx.QueryRowContext(ctx, "SELECT trade_limit FROM merchant_payment_channel WHERE channel_id=? AND merchant_id=?", channel, mid).Scan(&raw)
		}
		if e != nil {
			return v, e
		}
		var cfg tradelimit.Config
		if e = json.Unmarshal(raw, &cfg); e != nil {
			return v, e
		}
		v.DailyEnabled = cfg.Daily.Enabled
		v.Limit = cfg.Daily.MaxAmount
		e = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT success_amount FROM channel_daily_quota WHERE channel_id=? AND merchant_id=? AND stat_date=?),0),COALESCE((SELECT pending_amount FROM channel_pending_quota WHERE channel_id=? AND merchant_id=?),0)", channel, mid, out.Day, channel, mid).Scan(&v.Success, &v.Pending)
		if e != nil {
			return v, e
		}
		if v.DailyEnabled {
			left := int64(0)
			if v.Success <= v.Limit && v.Pending <= v.Limit-v.Success {
				left = v.Limit - v.Success - v.Pending
			}
			v.Remaining = &left
		}
		return v, nil
	}
	out.Platform, e = read(0)
	if e != nil {
		return out, e
	}
	if merchant != 0 {
		v, e := read(merchant)
		if e != nil {
			return out, e
		}
		out.Merchant = &v
	}
	return out, tx.Commit()
}
