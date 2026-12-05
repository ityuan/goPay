package system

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

func (s Service) mfaKey() []byte {
	m := hmac.New(sha256.New, s.JWTKey)
	m.Write([]byte("gopay-admin-mfa-encryption-v1"))
	return m.Sum(nil)
}
func mfaAAD(id uint64) []byte { return []byte(fmt.Sprintf("admin-mfa:%d", id)) }
func (s Service) recoveryHash(id uint64, code string) []byte {
	m := hmac.New(sha256.New, s.JWTKey)
	m.Write([]byte(fmt.Sprintf("gopay-admin-recovery-v1:%d:%s", id, code)))
	return m.Sum(nil)
}

// The caller holds the sys_admin row lock. All factor operations serialize on it.
func (s Service) verifyLoginFactor(ctx context.Context, tx *sql.Tx, id uint64, code string, now time.Time) (bool, error) {
	var cipher string
	var enabled bool
	var last int64
	e := tx.QueryRowContext(ctx, "SELECT secret_cipher,enabled,last_step FROM sys_admin_mfa WHERE admin_id=?", id).Scan(&cipher, &enabled, &last)
	if e == sql.ErrNoRows {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	if !enabled {
		return true, nil
	}
	if len(code) == 6 {
		key, e := secret.Open(s.mfaKey(), cipher, mfaAAD(id))
		if e != nil {
			return false, e
		}
		defer clear(key)
		step, ok := matchTOTP(key, code, now, last)
		if !ok {
			return false, nil
		}
		_, e = tx.ExecContext(ctx, "UPDATE sys_admin_mfa SET last_step=? WHERE admin_id=?", step, id)
		return e == nil, e
	}
	if len(code) < 16 || len(code) > 64 {
		return false, nil
	}
	r, e := tx.ExecContext(ctx, "UPDATE sys_admin_mfa_recovery SET used_at=UTC_TIMESTAMP(6) WHERE admin_id=? AND code_hash=? AND used_at IS NULL", id, s.recoveryHash(id, code))
	if e != nil {
		return false, e
	}
	n, e := r.RowsAffected()
	return n == 1, e
}

func (s Service) manageMFA(ctx context.Context, action string, raw []byte) (any, error) {
	var q struct {
		Token    string `json:"token"`
		Password string `json:"password"`
		Factor   string `json:"factor"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	claims, e := auth.Verify(s.JWTKey, q.Token, time.Now())
	if e != nil {
		return nil, status.Error(codes.Unauthenticated, "session expired")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	a, e := readAccount(tx.QueryRowContext(ctx, "SELECT "+accountCols+" FROM sys_admin WHERE id=? FOR UPDATE", claims.Subject))
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.Unauthenticated, "session expired")
	}
	if e != nil {
		return nil, e
	}
	if a.Status != 1 || a.Version != claims.Version {
		return nil, status.Error(codes.Unauthenticated, "session revoked")
	}
	var active int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_session WHERE jti=? AND admin_id=? AND expires_at>UTC_TIMESTAMP()", claims.ID, a.ID).Scan(&active); e != nil {
		return nil, e
	}
	if active != 1 {
		return nil, status.Error(codes.Unauthenticated, "session expired")
	}
	var cipher string
	var enabled bool
	var until time.Time
	var version uint64
	e = tx.QueryRowContext(ctx, "SELECT secret_cipher,enabled,pending_until,pending_version FROM sys_admin_mfa WHERE admin_id=?", a.ID).Scan(&cipher, &enabled, &until, &version)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	now := time.Now().UTC()
	if action == "mfa.status" {
		var remaining int
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_admin_mfa_recovery WHERE admin_id=? AND used_at IS NULL", a.ID).Scan(&remaining); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": enabled, "recovery_remaining": remaining}, tx.Commit()
	}
	if a.Locked.Valid && a.Locked.Time.After(now) {
		return nil, status.Error(codes.PermissionDenied, "account temporarily locked")
	}
	// Re-authentication errors share the account lockout counter, without
	// exposing whether the password or second factor was wrong.
	deny := func() (any, error) {
		failed := a.Failed + 1
		var locked any
		if a.Locked.Valid && !a.Locked.Time.After(now) {
			failed = 1
		}
		if failed >= 5 {
			locked = now.Add(15 * time.Minute)
		}
		if _, e := tx.ExecContext(ctx, "UPDATE sys_admin SET failed_count=?,locked_until=? WHERE id=?", failed, locked, a.ID); e != nil {
			return nil, e
		}
		if e := tx.Commit(); e != nil {
			return nil, e
		}
		return nil, status.Error(codes.PermissionDenied, "invalid password or verification code")
	}
	if !auth.CheckPassword(q.Password, a.Hash) {
		return deny()
	}
	switch action {
	case "mfa.begin":
		if enabled {
			return nil, status.Error(codes.FailedPrecondition, "MFA already enabled")
		}
		key := make([]byte, 20)
		if _, e = rand.Read(key); e != nil {
			return nil, e
		}
		defer clear(key)
		enc, e := secret.Seal(s.mfaKey(), key, mfaAAD(a.ID))
		if e != nil {
			return nil, e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO sys_admin_mfa(admin_id,secret_cipher,enabled,pending_until,pending_version,last_step) VALUES(?,?,0,?,?,-1) ON DUPLICATE KEY UPDATE secret_cipher=VALUES(secret_cipher),pending_until=VALUES(pending_until),pending_version=VALUES(pending_version),last_step=-1", a.ID, enc, now.Add(10*time.Minute), a.Version)
		if e != nil {
			return nil, e
		}
		return map[string]any{"secret": base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key), "expires_at": now.Add(10 * time.Minute)}, tx.Commit()
	case "mfa.confirm":
		if enabled || cipher == "" || !until.After(now) || version != a.Version {
			return nil, status.Error(codes.FailedPrecondition, "enrollment expired; begin again")
		}
		key, e := secret.Open(s.mfaKey(), cipher, mfaAAD(a.ID))
		if e != nil {
			return nil, e
		}
		defer clear(key)
		step, ok := matchTOTP(key, q.Factor, now, -1)
		if !ok {
			return deny()
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM sys_admin_mfa_recovery WHERE admin_id=?", a.ID); e != nil {
			return nil, e
		}
		recovery := make([]string, 0, 8)
		for i := 0; i < 8; i++ {
			v, e := auth.Random(18)
			if e != nil {
				return nil, e
			}
			recovery = append(recovery, v)
			if _, e = tx.ExecContext(ctx, "INSERT INTO sys_admin_mfa_recovery(admin_id,code_hash) VALUES(?,?)", a.ID, s.recoveryHash(a.ID, v)); e != nil {
				return nil, e
			}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE sys_admin_mfa SET enabled=1,last_step=? WHERE admin_id=?", step, a.ID); e != nil {
			return nil, e
		}
		if e = s.revokeForMFA(ctx, tx, a.ID); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": true, "recovery_codes": recovery}, tx.Commit()
	case "mfa.disable":
		if !enabled {
			return nil, status.Error(codes.FailedPrecondition, "MFA not enabled")
		}
		ok, e := s.verifyLoginFactor(ctx, tx, a.ID, strings.TrimSpace(q.Factor), now)
		if e != nil {
			return nil, e
		}
		if !ok {
			return deny()
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM sys_admin_mfa_recovery WHERE admin_id=?", a.ID); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM sys_admin_mfa WHERE admin_id=?", a.ID); e != nil {
			return nil, e
		}
		if e = s.revokeForMFA(ctx, tx, a.ID); e != nil {
			return nil, e
		}
		return map[string]any{"enabled": false}, tx.Commit()
	}
	return nil, rpcwire.Bad("unknown MFA action")
}

func (s Service) revokeForMFA(ctx context.Context, tx *sql.Tx, id uint64) error {
	if _, e := tx.ExecContext(ctx, "UPDATE sys_admin SET token_version=token_version+1,failed_count=0,locked_until=NULL WHERE id=?", id); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, "DELETE FROM sys_session WHERE admin_id=?", id)
	return e
}
