package merchant

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Service struct {
	DB  *sql.DB
	Key []byte
}

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)

type Merchant struct {
	ID     uint64 `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status int    `json:"status"`
}
type Credential struct {
	ID         uint64 `json:"id"`
	MerchantID uint64 `json:"merchant_id"`
	APIKey     string `json:"api_key"`
	Status     int    `json:"status"`
}

func (s Service) Handle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "merchant.names":
		return s.merchantNames(ctx, c.Body)
	case "merchant.create":
		return s.createMerchant(ctx, c.Body)
	case "health.ready":
		if e := s.DB.PingContext(ctx); e != nil {
			return nil, status.Error(codes.Unavailable, "database unavailable")
		}
		return map[string]string{"status": "READY"}, nil
	case "portal.login":
		return s.portalLogin(ctx, c.Body)
	case "portal.mfa.status", "portal.mfa.begin", "portal.mfa.confirm", "portal.mfa.disable", "portal.reauthenticate", "portal.authorize", "portal.logout", "portal.password", "portal.users", "portal.user.save", "portal.credentials", "portal.credential.create", "portal.credential.revoke":
		return s.portalCommand(ctx, c.Action, c.Body)
	case "portal.admin.users", "portal.admin.owner.save":
		return s.portalAdmin(ctx, c.Action, c.Body)
	case "notify.sign":
		return s.signNotification(ctx, c.Body)
	case "open.authenticate":
		return s.authenticate(ctx, c.Body)
	case "merchant.list":
		rows, e := s.DB.QueryContext(ctx, "SELECT id,merchant_code,name,status FROM merchant ORDER BY id DESC LIMIT 500")
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		out := []Merchant{}
		for rows.Next() {
			var m Merchant
			if e = rows.Scan(&m.ID, &m.Code, &m.Name, &m.Status); e != nil {
				return nil, e
			}
			out = append(out, m)
		}
		return out, rows.Err()
	case "merchant.profile.get", "merchant.profile.save":
		return s.merchantProfile(ctx, c.Body, c.Action == "merchant.profile.save")
	case "merchant.settlement-policy.list-due":
		return s.listSettlementPolicies(ctx, c.Body)
	case "merchant.settlement-policy.get", "merchant.settlement-policy.save":
		return s.settlementPolicy(ctx, c.Body, c.Action == "merchant.settlement-policy.save")
	case "merchant.get":
		var q struct {
			ID uint64 `json:"id"`
		}
		if e := rpcwire.Decode(c.Body, &q); e != nil {
			return nil, e
		}
		if q.ID == 0 {
			return nil, rpcwire.Bad("merchant required")
		}
		var m Merchant
		e := s.DB.QueryRowContext(ctx, "SELECT id,merchant_code,name,status FROM merchant WHERE id=?", q.ID).Scan(&m.ID, &m.Code, &m.Name, &m.Status)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "merchant not found")
		}
		return m, e
	case "merchant.save":
		var m Merchant
		if e := rpcwire.Decode(c.Body, &m); e != nil {
			return nil, e
		}
		m.Name = strings.TrimSpace(m.Name)
		if m.Name == "" || len(m.Name) > 128 || !codePattern.MatchString(m.Code) || (m.Status != 0 && m.Status != 1) {
			return nil, rpcwire.Bad("invalid merchant")
		}
		if m.ID == 0 {
			r, e := s.DB.ExecContext(ctx, "INSERT INTO merchant(merchant_code,name,status) VALUES(?,?,?)", m.Code, m.Name, m.Status)
			if e != nil {
				return nil, e
			}
			id, e := r.LastInsertId()
			return map[string]int64{"id": id}, e
		}
		tx, e := s.DB.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		var code string
		if e = tx.QueryRowContext(ctx, "SELECT merchant_code FROM merchant WHERE id=? FOR UPDATE", m.ID).Scan(&code); errors.Is(e, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "merchant not found")
		} else if e != nil {
			return nil, e
		}
		if code != m.Code {
			return nil, rpcwire.Bad("merchant code is immutable")
		}
		if _, e = tx.ExecContext(ctx, "UPDATE merchant SET name=?,status=? WHERE id=?", m.Name, m.Status, m.ID); e != nil {
			return nil, e
		}
		return map[string]uint64{"id": m.ID}, tx.Commit()
	case "merchant.exists":
		var r struct {
			ID uint64 `json:"id"`
		}
		if e := rpcwire.Decode(c.Body, &r); e != nil {
			return nil, e
		}
		var enabled int
		if e := s.DB.QueryRowContext(ctx, "SELECT status FROM merchant WHERE id=?", r.ID).Scan(&enabled); errors.Is(e, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "merchant not found")
		} else if e != nil {
			return nil, e
		}
		return map[string]int{"status": enabled}, nil
	case "credential.list", "credential.create", "credential.revoke":
		var r struct {
			MerchantID uint64 `json:"merchant_id"`
			ID         uint64 `json:"id"`
		}
		if e := rpcwire.Decode(c.Body, &r); e != nil {
			return nil, e
		}
		if r.MerchantID == 0 {
			return nil, rpcwire.Bad("merchant required")
		}
		if c.Action == "credential.list" {
			rows, e := s.DB.QueryContext(ctx, "SELECT id,merchant_id,api_key,status FROM merchant_api_credential WHERE merchant_id=? ORDER BY id DESC LIMIT 500", r.MerchantID)
			if e != nil {
				return nil, e
			}
			defer rows.Close()
			out := []Credential{}
			for rows.Next() {
				var v Credential
				if e = rows.Scan(&v.ID, &v.MerchantID, &v.APIKey, &v.Status); e != nil {
					return nil, e
				}
				out = append(out, v)
			}
			return out, rows.Err()
		}
		if c.Action == "credential.revoke" {
			res, e := s.DB.ExecContext(ctx, "UPDATE merchant_api_credential SET status=0 WHERE id=? AND merchant_id=? AND status=1", r.ID, r.MerchantID)
			if e != nil {
				return nil, e
			}
			n, e := res.RowsAffected()
			if e != nil {
				return nil, e
			}
			if n != 1 {
				return nil, status.Error(codes.FailedPrecondition, "credential not active")
			}
			return map[string]bool{"ok": true}, nil
		}
		tx, e := s.DB.BeginTx(ctx, nil)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		var st int
		if e = tx.QueryRowContext(ctx, "SELECT status FROM merchant WHERE id=? FOR UPDATE", r.MerchantID).Scan(&st); errors.Is(e, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "merchant not found")
		} else if e != nil {
			return nil, e
		}
		if st != 1 {
			return nil, status.Error(codes.FailedPrecondition, "merchant disabled")
		}
		key, e := auth.Random(24)
		if e != nil {
			return nil, e
		}
		key = "mpay_" + key
		value, e := auth.Random(32)
		if e != nil {
			return nil, e
		}
		encrypted, e := secret.Seal(s.Key, []byte(value), []byte(key))
		if e != nil {
			return nil, e
		}
		res, e := tx.ExecContext(ctx, "INSERT INTO merchant_api_credential(merchant_id,api_key,secret_cipher) VALUES(?,?,?)", r.MerchantID, key, encrypted)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		if e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		// Plaintext is returned only once to the authenticated administrator.
		return map[string]any{"id": id, "api_key": key, "api_secret": value}, nil
	default:
		return nil, status.Error(codes.Unimplemented, "unknown merchant action")
	}
}
