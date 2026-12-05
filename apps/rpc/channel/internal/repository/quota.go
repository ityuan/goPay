// Package repository persists channel-domain quota changes in MySQL.
// Every writer of channel config, authorizations or quota must use the
// same channel-row lock before touching dependent rows.
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
)

var (
	ErrLimit       = tradelimit.ErrLimit
	ErrUnavailable = errors.New("channel or merchant authorization unavailable")
	ErrConflict    = errors.New("reservation conflict")
	ErrNotFound    = errors.New("reservation not found")
)

type Status string

const (
	Reserved  Status = "RESERVED"
	Confirmed Status = "CONFIRMED"
	Released  Status = "RELEASED"
)

type Request struct {
	PayNo                 string
	MerchantID, ChannelID uint64
	Amount                int64
}
type Reservation struct {
	Request
	Status     Status
	PaidAt     sql.NullTime
	ReleasedAt sql.NullTime
}
type Result struct {
	Status Status
	// True when a verified success arrives after release. Caller must
	// persist an exception in trade domain; retry remains idempotent.
	Late bool
}
type QuotaStore struct {
	DB *sql.DB
	// Business zone from validated system config, not machine local time.
	Zone *time.Location
}

func (s QuotaStore) transaction(ctx context.Context, f func(*sql.Tx) (Result, error)) (Result, error) {
	if s.DB == nil || s.Zone == nil {
		return Result{}, errors.New("quota store not initialized")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	r, err := f(tx)
	if err != nil {
		return Result{}, err
	}
	if err = tx.Commit(); err != nil {
		return Result{}, err
	}
	return r, nil
}

func lockChannel(ctx context.Context, tx *sql.Tx, id uint64) ([]byte, int, error) {
	var raw []byte
	var enabled int
	err := tx.QueryRowContext(ctx, "SELECT trade_limit,status FROM payment_channel WHERE id=? FOR UPDATE", id).Scan(&raw, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrUnavailable
	}
	return raw, enabled, err
}

func findReservation(ctx context.Context, tx *sql.Tx, payNo string) (Reservation, error) {
	r := Reservation{Request: Request{PayNo: payNo}}
	err := tx.QueryRowContext(ctx, "SELECT merchant_id,channel_id,amount,status,paid_at,released_at FROM channel_quota_reservation WHERE pay_no=? FOR UPDATE", payNo).Scan(&r.MerchantID, &r.ChannelID, &r.Amount, &r.Status, &r.PaidAt, &r.ReleasedAt)
	return r, err
}

func dbNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	// DSN must set parseTime=true and loc=UTC.
	var t time.Time
	err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&t)
	return t.UTC(), err
}

func ensureUsage(ctx context.Context, tx *sql.Tx, channel, merchant uint64, day string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO channel_pending_quota(channel_id,merchant_id) VALUES(?,?) ON DUPLICATE KEY UPDATE channel_id=channel_id", channel, merchant)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO channel_daily_quota(channel_id,merchant_id,stat_date) VALUES(?,?,?) ON DUPLICATE KEY UPDATE channel_id=channel_id", channel, merchant, day)
	return err
}

func usage(ctx context.Context, tx *sql.Tx, channel, merchant uint64, day string, now time.Time, c tradelimit.Config) (tradelimit.Usage, error) {
	var u tradelimit.Usage
	if err := ensureUsage(ctx, tx, channel, merchant, day); err != nil {
		return u, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT pending_amount FROM channel_pending_quota WHERE channel_id=? AND merchant_id=? FOR UPDATE", channel, merchant).Scan(&u.PendingAmount); err != nil {
		return u, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT success_amount FROM channel_daily_quota WHERE channel_id=? AND merchant_id=? AND stat_date=? FOR UPDATE", channel, merchant, day).Scan(&u.SuccessAmount); err != nil {
		return u, err
	}
	r, err := c.ActiveRule(now)
	if err != nil {
		return u, err
	}
	if !r.Enabled {
		return u, nil
	}
	cutoff := now.UTC().Add(-time.Duration(r.WindowMinutes) * time.Minute)
	q := "SELECT COUNT(*) FROM channel_quota_reservation WHERE channel_id=? AND reserved_at>? AND reserved_at<=?"
	args := []any{channel, cutoff, now.UTC()}
	if merchant != 0 {
		q += " AND merchant_id=?"
		args = append(args, merchant)
	}
	err = tx.QueryRowContext(ctx, q, args...).Scan(&u.WindowCount)
	return u, err
}

func validateRequest(r Request) error {
	if r.PayNo == "" || len(r.PayNo) > 64 || r.MerchantID == 0 || r.ChannelID == 0 || r.Amount <= 0 {
		return errors.New("invalid reserve request")
	}
	return nil
}

// Reserve serializes all admissions for the physical channel. Idempotent
// retry returns existing state, not a new admission. A commit/network error
// is ambiguous: caller must recover by original pay_no, never change channel.
func (s QuotaStore) Reserve(ctx context.Context, r Request) (Result, error) {
	return s.ReserveWith(ctx, r, nil)
}

// ReserveWith writes an immutable execution snapshot in the same transaction.
// The hook runs only for a new reservation, after both quotas are checked.
func (s QuotaStore) ReserveWith(ctx context.Context, r Request, hook func(*sql.Tx) error) (Result, error) {
	if err := validateRequest(r); err != nil {
		return Result{}, err
	}
	return s.transaction(ctx, func(tx *sql.Tx) (Result, error) {
		pRaw, pEnabled, err := lockChannel(ctx, tx, r.ChannelID)
		if err != nil {
			return Result{}, err
		}
		old, err := findReservation(ctx, tx, r.PayNo)
		if err == nil {
			if old.Request != r {
				return Result{}, ErrConflict
			}
			return Result{Status: old.Status}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Result{}, err
		}
		var mRaw []byte
		var mEnabled int
		err = tx.QueryRowContext(ctx, "SELECT trade_limit,status FROM merchant_payment_channel WHERE merchant_id=? AND channel_id=? FOR UPDATE", r.MerchantID, r.ChannelID).Scan(&mRaw, &mEnabled)
		if errors.Is(err, sql.ErrNoRows) {
			return Result{}, ErrUnavailable
		}
		if err != nil {
			return Result{}, err
		}
		if pEnabled != 1 || mEnabled != 1 {
			return Result{}, ErrUnavailable
		}
		var p, m tradelimit.Config
		if err = json.Unmarshal(pRaw, &p); err != nil {
			return Result{}, err
		}
		if err = json.Unmarshal(mRaw, &m); err != nil {
			return Result{}, err
		}
		utc, err := dbNow(ctx, tx)
		if err != nil {
			return Result{}, err
		}
		now := utc.In(s.Zone)
		day := now.Format("2006-01-02")
		pu, err := usage(ctx, tx, r.ChannelID, 0, day, now, p)
		if err != nil {
			return Result{}, err
		}
		mu, err := usage(ctx, tx, r.ChannelID, r.MerchantID, day, now, m)
		if err != nil {
			return Result{}, err
		}
		if err = tradelimit.CheckBoth(p, m, pu, mu, r.Amount, now); err != nil {
			return Result{}, err
		}
		for _, id := range []uint64{0, r.MerchantID} {
			if _, err = tx.ExecContext(ctx, "UPDATE channel_pending_quota SET pending_amount=pending_amount+?,pending_count=pending_count+1 WHERE channel_id=? AND merchant_id=?", r.Amount, r.ChannelID, id); err != nil {
				return Result{}, err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE channel_daily_quota SET order_count=order_count+1 WHERE channel_id=? AND merchant_id=? AND stat_date=?", r.ChannelID, id, day); err != nil {
				return Result{}, err
			}
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO channel_quota_reservation(pay_no,merchant_id,channel_id,amount,stat_date,status,reserved_at) VALUES(?,?,?,?,?,'RESERVED',?)", r.PayNo, r.MerchantID, r.ChannelID, r.Amount, day, utc)
		if err != nil {
			return Result{}, err
		}
		if hook != nil {
			if err = hook(tx); err != nil {
				return Result{}, err
			}
		}
		return Result{Status: Reserved}, nil
	})
}

func (s QuotaStore) channelFor(ctx context.Context, payNo string) (uint64, error) {
	if s.DB == nil || s.Zone == nil {
		return 0, errors.New("quota store not initialized")
	}
	var id uint64
	err := s.DB.QueryRowContext(ctx, "SELECT channel_id FROM channel_quota_reservation WHERE pay_no=?", payNo).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func decreasePending(ctx context.Context, tx *sql.Tx, r Reservation, merchant uint64) error {
	res, err := tx.ExecContext(ctx, "UPDATE channel_pending_quota SET pending_amount=pending_amount-?,pending_count=pending_count-1 WHERE channel_id=? AND merchant_id=? AND pending_amount>=? AND pending_count>0", r.Amount, r.ChannelID, merchant, r.Amount)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("pending quota invariant violated")
	}
	return nil
}

// Confirm accepts only trusted upstream evidence via internal application
// layer. A RELEASED reservation may later succeed; account the actual fact
// without subtracting pending twice. Refund never calls Release.
func (s QuotaStore) Confirm(ctx context.Context, payNo string, paidAt time.Time) (Result, error) {
	if paidAt.IsZero() {
		return Result{}, errors.New("verified paid time required")
	}
	channel, err := s.channelFor(ctx, payNo)
	if err != nil {
		return Result{}, err
	}
	paidAt = paidAt.UTC().Truncate(time.Microsecond)
	return s.transaction(ctx, func(tx *sql.Tx) (Result, error) {
		if _, _, err := lockChannel(ctx, tx, channel); err != nil {
			return Result{}, err
		}
		r, err := findReservation(ctx, tx, payNo)
		if err != nil {
			return Result{}, err
		}
		if r.Status == Confirmed {
			if !r.PaidAt.Valid || !r.PaidAt.Time.Equal(paidAt) {
				return Result{}, ErrConflict
			}
			return Result{Status: Confirmed, Late: r.ReleasedAt.Valid}, nil
		}
		if r.Status != Reserved && r.Status != Released {
			return Result{}, ErrConflict
		}
		day := paidAt.In(s.Zone).Format("2006-01-02")
		for _, id := range []uint64{0, r.MerchantID} {
			if err = ensureUsage(ctx, tx, r.ChannelID, id, day); err != nil {
				return Result{}, err
			}
			if r.Status == Reserved {
				if err = decreasePending(ctx, tx, r, id); err != nil {
					return Result{}, err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE channel_daily_quota SET success_amount=success_amount+?,success_count=success_count+1 WHERE channel_id=? AND merchant_id=? AND stat_date=?", r.Amount, r.ChannelID, id, day); err != nil {
				return Result{}, err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE channel_quota_reservation SET status='CONFIRMED',paid_at=?,confirmed_at=UTC_TIMESTAMP(6) WHERE pay_no=?", paidAt, payNo)
		if err != nil {
			return Result{}, err
		}
		return Result{Status: Confirmed, Late: r.Status == Released}, nil
	})
}

// Release requires affirmative evidence that the upstream cannot charge.
// The calling application must authenticate/validate that evidence.
func (s QuotaStore) Release(ctx context.Context, payNo, verifiedReason string) (Result, error) {
	if verifiedReason == "" {
		return Result{}, errors.New("verified reason required")
	}
	channel, err := s.channelFor(ctx, payNo)
	if err != nil {
		return Result{}, err
	}
	return s.transaction(ctx, func(tx *sql.Tx) (Result, error) {
		if _, _, err := lockChannel(ctx, tx, channel); err != nil {
			return Result{}, err
		}
		r, err := findReservation(ctx, tx, payNo)
		if err != nil {
			return Result{}, err
		}
		if r.Status == Released {
			return Result{Status: Released}, nil
		}
		if r.Status != Reserved {
			return Result{}, fmt.Errorf("%w: cannot release %s", ErrConflict, r.Status)
		}
		for _, id := range []uint64{0, r.MerchantID} {
			if err = decreasePending(ctx, tx, r, id); err != nil {
				return Result{}, err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE channel_quota_reservation SET status='RELEASED',released_at=UTC_TIMESTAMP(6) WHERE pay_no=?", payNo)
		if err != nil {
			return Result{}, err
		}
		return Result{Status: Released}, nil
	})
}
