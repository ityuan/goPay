package merchant

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func totpCode(key []byte, step int64) string {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(b[:])
	sum := m.Sum(nil)
	off := int(sum[len(sum)-1] & 15)
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000)
}

func matchTOTP(key []byte, code string, now time.Time, last int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / 30
	for _, n := range []int64{step, step - 1, step + 1} {
		if n > last && subtle.ConstantTimeCompare([]byte(totpCode(key, n)), []byte(code)) == 1 {
			return n, true
		}
	}
	return 0, false
}

func (s Service) portalMFAKey() []byte {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("gopay-merchant-mfa-v1"))
	return m.Sum(nil)
}
func portalMFAAAD(uid uint64) []byte { return []byte(fmt.Sprintf("portal-mfa:%d", uid)) }
func (s Service) portalRecoveryHash(uid uint64, code string) []byte {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte(fmt.Sprintf("portal-recovery-v1:%d:%s", uid, code)))
	return m.Sum(nil)
}

func (s Service) portalFactor(ctx context.Context, tx *sql.Tx, uid uint64, code string, now time.Time) (bool, error) {
	var cipher string
	var enabled bool
	var last int64
	e := tx.QueryRowContext(ctx, "SELECT secret_cipher,enabled,last_step FROM merchant_portal_mfa WHERE user_id=?", uid).Scan(&cipher, &enabled, &last)
	if e == sql.ErrNoRows {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	if !enabled {
		return true, nil
	}
	code = strings.TrimSpace(code)
	if len(code) == 6 {
		key, e := secret.Open(s.portalMFAKey(), cipher, portalMFAAAD(uid))
		if e != nil {
			return false, e
		}
		defer clear(key)
		step, ok := matchTOTP(key, code, now, last)
		if !ok {
			return false, nil
		}
		_, e = tx.ExecContext(ctx, "UPDATE merchant_portal_mfa SET last_step=? WHERE user_id=?", step, uid)
		return e == nil, e
	}
	if len(code) < 16 || len(code) > 64 {
		return false, nil
	}
	r, e := tx.ExecContext(ctx, "UPDATE merchant_portal_recovery SET used_at=UTC_TIMESTAMP(6) WHERE user_id=? AND code_hash=? AND used_at IS NULL", uid, s.portalRecoveryHash(uid, code))
	if e != nil {
		return false, e
	}
	n, e := r.RowsAffected()
	return n == 1, e
}

func (s Service) portalMFA(ctx context.Context, tx *sql.Tx, a portalAccount, q portalRequest, action string) (any, error) {
	var cipher string
	var enabled bool
	var until time.Time
	var pending []byte
	e := tx.QueryRowContext(ctx, "SELECT secret_cipher,enabled,pending_until,pending_session FROM merchant_portal_mfa WHERE user_id=?", a.ID).Scan(&cipher, &enabled, &until, &pending)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	now := time.Now().UTC()
	if action == "portal.mfa.status" {
		var n int
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM merchant_portal_recovery WHERE user_id=? AND used_at IS NULL", a.ID).Scan(&n); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": enabled, "recovery_remaining": n}, tx.Commit()
	}
	if a.Locked.Valid && a.Locked.Time.After(now) {
		return nil, portalDeny()
	}
	if !auth.CheckPassword(q.Password, a.Hash) {
		return portalFailure(ctx, tx, a, now)
	}
	switch action {
	case "portal.mfa.begin":
		if enabled {
			return nil, status.Error(codes.FailedPrecondition, "MFA already enabled")
		}
		key := make([]byte, 20)
		if _, e = rand.Read(key); e != nil {
			return nil, e
		}
		defer clear(key)
		enc, e := secret.Seal(s.portalMFAKey(), key, portalMFAAAD(a.ID))
		if e != nil {
			return nil, e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO merchant_portal_mfa(user_id,secret_cipher,enabled,pending_until,pending_session,last_step) VALUES(?,?,0,?,?,-1) ON DUPLICATE KEY UPDATE secret_cipher=VALUES(secret_cipher),pending_until=VALUES(pending_until),pending_session=VALUES(pending_session),last_step=-1", a.ID, enc, now.Add(10*time.Minute), hashPortalToken(q.Token))
		if e != nil {
			return nil, e
		}
		return map[string]any{"secret": base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key), "expires_at": now.Add(10 * time.Minute)}, tx.Commit()
	case "portal.mfa.confirm":
		if enabled || cipher == "" || !until.After(now) || !hmac.Equal(pending, hashPortalToken(q.Token)) {
			return nil, status.Error(codes.FailedPrecondition, "enrollment expired")
		}
		key, e := secret.Open(s.portalMFAKey(), cipher, portalMFAAAD(a.ID))
		if e != nil {
			return nil, e
		}
		defer clear(key)
		step, ok := matchTOTP(key, q.Factor, now, -1)
		if !ok {
			return portalFailure(ctx, tx, a, now)
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_recovery WHERE user_id=?", a.ID); e != nil {
			return nil, e
		}
		recovery := []string{}
		for i := 0; i < 8; i++ {
			v, e := auth.Random(18)
			if e != nil {
				return nil, e
			}
			recovery = append(recovery, v)
			if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_portal_recovery(user_id,code_hash) VALUES(?,?)", a.ID, s.portalRecoveryHash(a.ID, v)); e != nil {
				return nil, e
			}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_mfa SET enabled=1,last_step=? WHERE user_id=?", step, a.ID); e != nil {
			return nil, e
		}
		if e = revokePortalMFA(ctx, tx, a.ID); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": true, "recovery_codes": recovery}, tx.Commit()
	case "portal.mfa.disable":
		if !enabled {
			return nil, status.Error(codes.FailedPrecondition, "MFA not enabled")
		}
		ok, e := s.portalFactor(ctx, tx, a.ID, q.Factor, now)
		if e != nil {
			return nil, e
		}
		if !ok {
			return portalFailure(ctx, tx, a, now)
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_recovery WHERE user_id=?", a.ID); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_mfa WHERE user_id=?", a.ID); e != nil {
			return nil, e
		}
		if e = revokePortalMFA(ctx, tx, a.ID); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": false}, tx.Commit()
	}
	return nil, rpcwire.Bad("unknown MFA action")
}

func revokePortalMFA(ctx context.Context, tx *sql.Tx, uid uint64) error {
	if _, e := tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=0,locked_until=NULL WHERE id=?", uid); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=?", uid)
	return e
}
