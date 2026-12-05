package merchant

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	portalName      = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,64}$`)
	portalToken     = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	portalHashSlots = make(chan struct{}, 4)
)

type PortalIdentity struct {
	ID         uint64   `json:"id"`
	MerchantID uint64   `json:"merchant_id"`
	Username   string   `json:"username"`
	Role       string   `json:"role"`
	Status     int      `json:"status"`
	Scopes     []string `json:"scopes"`
}
type portalAccount struct {
	PortalIdentity
	Hash   string
	Failed int
	Locked sql.NullTime
}

const portalCols = "u.id,u.merchant_id,u.username,u.role,u.status,u.password_hash,u.failed_count,u.locked_until"

func scanPortal(r *sql.Row) (portalAccount, error) {
	var a portalAccount
	e := r.Scan(&a.ID, &a.MerchantID, &a.Username, &a.Role, &a.Status, &a.Hash, &a.Failed, &a.Locked)
	return a, e
}

func portalDeny() error {
	return status.Error(codes.Unauthenticated, "invalid merchant credentials or session")
}
func hashPortalToken(token string) []byte { b := sha256.Sum256([]byte(token)); return b[:] }
func portalHashGuard(ctx context.Context) (func(), error) {
	select {
	case portalHashSlots <- struct{}{}:
		return func() { <-portalHashSlots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func portalFailure(ctx context.Context, tx *sql.Tx, a portalAccount, now time.Time) (any, error) {
	n := a.Failed + 1
	var until any
	if a.Locked.Valid && !a.Locked.Time.After(now) {
		n = 1
	}
	if n >= 5 {
		until = now.Add(15 * time.Minute)
	}
	if _, e := tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=?,locked_until=? WHERE id=?", n, until, a.ID); e != nil {
		return nil, e
	}
	if e := tx.Commit(); e != nil {
		return nil, e
	}
	return nil, portalDeny()
}

func (s Service) portalLogin(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantCode string `json:"merchant_code"`
		Username     string `json:"username"`
		Password     string `json:"password"`
		Factor       string `json:"factor"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !codePattern.MatchString(q.MerchantCode) || !portalName.MatchString(q.Username) || len(q.Password) > 256 {
		return nil, portalDeny()
	}
	release, e := portalHashGuard(ctx)
	if e != nil {
		return nil, e
	}
	defer release()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var mid uint64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM merchant WHERE merchant_code=? AND status=1 FOR UPDATE", q.MerchantCode).Scan(&mid); e == sql.ErrNoRows {
		return nil, portalDeny()
	}
	if e != nil {
		return nil, e
	}
	a, e := scanPortal(tx.QueryRowContext(ctx, "SELECT "+portalCols+" FROM merchant_portal_user u WHERE u.merchant_id=? AND u.username=? FOR UPDATE", mid, q.Username))
	if errors.Is(e, sql.ErrNoRows) {
		return nil, portalDeny()
	}
	if e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	if a.Status != 1 || a.Locked.Valid && a.Locked.Time.After(now) {
		return nil, portalDeny()
	}
	if !auth.CheckPassword(q.Password, a.Hash) {
		return portalFailure(ctx, tx, a, now)
	}
	ok, e := s.portalFactor(ctx, tx, a.ID, q.Factor, now)
	if e != nil {
		return nil, e
	}
	if !ok {
		return portalFailure(ctx, tx, a, now)
	}
	if e = loadScopes(ctx, tx, &a.PortalIdentity); e != nil {
		return nil, e
	}
	tok, e := auth.Random(32)
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=? AND expires_at<=UTC_TIMESTAMP(6)", a.ID); e != nil {
		return nil, e
	}
	// One current session per portal user, with bounded lifetime.
	if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=?", a.ID); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_portal_session(token_hash,user_id,expires_at) VALUES(?,?,?)", hashPortalToken(tok), a.ID, now.Add(2*time.Hour)); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=0,locked_until=NULL WHERE id=?", a.ID); e != nil {
		return nil, e
	}
	return map[string]any{"token": tok, "identity": a.PortalIdentity}, tx.Commit()
}

type portalRequest struct {
	Token       string     `json:"token"`
	Password    string     `json:"password"`
	NewPassword string     `json:"new_password"`
	Factor      string     `json:"factor"`
	Scopes      *[]string  `json:"scopes"`
	Prefixes    []string   `json:"ip_prefixes"`
	ID          uint64     `json:"id"`
	Username    string     `json:"username"`
	Status      int        `json:"status"`
	Name        string     `json:"name"`
	ExpiresAt   *time.Time `json:"expires_at"`
}

func (s Service) portalCommand(ctx context.Context, action string, raw []byte) (any, error) {
	var q portalRequest
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if !portalToken.MatchString(q.Token) {
		return nil, portalDeny()
	}
	if strings.HasPrefix(action, "portal.mfa.") && action != "portal.mfa.status" || action == "portal.reauthenticate" || action == "portal.password" || action == "portal.user.save" || action == "portal.credential.create" || action == "portal.credential.revoke" {
		release, e := portalHashGuard(ctx)
		if e != nil {
			return nil, e
		}
		defer release()
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	// Discover merchant and user, then lock in a single order (merchant -> user).
	var mid, uid uint64
	e = tx.QueryRowContext(ctx, "SELECT u.merchant_id,u.id FROM merchant_portal_session s JOIN merchant_portal_user u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>UTC_TIMESTAMP(6)", hashPortalToken(q.Token)).Scan(&mid, &uid)
	if e == sql.ErrNoRows {
		return nil, portalDeny()
	}
	if e != nil {
		return nil, e
	}
	var enabled int
	if e = tx.QueryRowContext(ctx, "SELECT status FROM merchant WHERE id=? FOR UPDATE", mid).Scan(&enabled); e != nil {
		return nil, e
	}
	if enabled != 1 {
		return nil, portalDeny()
	}
	a, e := scanPortal(tx.QueryRowContext(ctx, "SELECT "+portalCols+" FROM merchant_portal_user u WHERE u.id=? AND u.merchant_id=? FOR UPDATE", uid, mid))
	if e != nil {
		return nil, e
	}
	if a.Status != 1 {
		return nil, portalDeny()
	}
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM merchant_portal_session WHERE token_hash=? AND user_id=? AND expires_at>UTC_TIMESTAMP(6)", hashPortalToken(q.Token), uid).Scan(&n); e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, portalDeny()
	}
	if e = loadScopes(ctx, tx, &a.PortalIdentity); e != nil {
		return nil, e
	}
	if action == "portal.authorize" {
		return a.PortalIdentity, tx.Commit()
	}
	if action == "portal.logout" {
		_, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE token_hash=?", hashPortalToken(q.Token))
		if e != nil {
			return nil, e
		}
		return map[string]bool{"ok": true}, tx.Commit()
	}
	if strings.HasPrefix(action, "portal.mfa.") {
		return s.portalMFA(ctx, tx, a, q, action)
	}
	if action != "portal.password" && action != "portal.reauthenticate" && a.Role != "OWNER" {
		return nil, status.Error(codes.PermissionDenied, "merchant owner required")
	}
	switch action {
	case "portal.users":
		v, e := portalUsers(ctx, tx, mid)
		if e != nil {
			return nil, e
		}
		return v, tx.Commit()
	case "portal.credentials":
		v, e := portalCredentials(ctx, tx, mid)
		if e != nil {
			return nil, e
		}
		return v, tx.Commit()
	}
	now := time.Now().UTC()
	if a.Locked.Valid && a.Locked.Time.After(now) {
		return nil, portalDeny()
	}
	if !auth.CheckPassword(q.Password, a.Hash) {
		return portalFailure(ctx, tx, a, now)
	}
	ok, e := s.portalFactor(ctx, tx, a.ID, q.Factor, now)
	if e != nil {
		return nil, e
	}
	if !ok {
		return portalFailure(ctx, tx, a, now)
	}
	switch action {
	case "portal.reauthenticate":
		if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=0,locked_until=NULL WHERE id=?", uid); e != nil {
			return nil, e
		}
		return a.PortalIdentity, tx.Commit()
	case "portal.password":
		h, e := auth.PasswordHash(q.NewPassword)
		if e != nil {
			return nil, rpcwire.Bad(e.Error())
		}
		if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET password_hash=?,failed_count=0,locked_until=NULL WHERE id=?", h, uid); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=?", uid); e != nil {
			return nil, e
		}
	case "portal.user.save":
		if !portalName.MatchString(q.Username) || (q.Status != 0 && q.Status != 1) {
			return nil, rpcwire.Bad("invalid subaccount")
		}
		if q.Scopes != nil && !validScopes(*q.Scopes) {
			return nil, rpcwire.Bad("invalid subaccount scopes")
		}
		if q.ID == 0 {
			if q.Scopes == nil {
				v := []string{}
				q.Scopes = &v
			}
			h, e := auth.PasswordHash(q.NewPassword)
			if e != nil {
				return nil, rpcwire.Bad(e.Error())
			}
			res, e := tx.ExecContext(ctx, "INSERT INTO merchant_portal_user(merchant_id,username,password_hash,role,status) VALUES(?,?,?,'READER',?)", mid, q.Username, h, q.Status)
			if e != nil {
				return nil, e
			}
			newID, e := res.LastInsertId()
			if e != nil {
				return nil, e
			}
			q.ID = uint64(newID)
		} else {
			var name, role string
			if e = tx.QueryRowContext(ctx, "SELECT username,role FROM merchant_portal_user WHERE id=? AND merchant_id=? FOR UPDATE", q.ID, mid).Scan(&name, &role); e == sql.ErrNoRows {
				return nil, status.Error(codes.NotFound, "subaccount not found")
			}
			if e != nil {
				return nil, e
			}
			if role != "READER" || name != q.Username {
				return nil, rpcwire.Bad("only existing reader accounts can be edited")
			}
			if q.NewPassword != "" {
				h, e := auth.PasswordHash(q.NewPassword)
				if e != nil {
					return nil, rpcwire.Bad(e.Error())
				}
				if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET password_hash=?,status=?,failed_count=0,locked_until=NULL WHERE id=?", h, q.Status, q.ID); e != nil {
					return nil, e
				}
			} else if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET status=? WHERE id=?", q.Status, q.ID); e != nil {
				return nil, e
			}
			if _, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=?", q.ID); e != nil {
				return nil, e
			}
		}
		if q.Scopes != nil {
			b, e := json.Marshal(*q.Scopes)
			if e != nil {
				return nil, e
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_portal_scope(user_id,scopes) VALUES(?,?) ON DUPLICATE KEY UPDATE scopes=VALUES(scopes)", q.ID, string(b)); e != nil {
				return nil, e
			}
		}
	case "portal.credential.create":
		prefixes, e := canonicalPrefixes(q.Prefixes)
		if e != nil {
			return nil, e
		}
		q.Name = strings.TrimSpace(q.Name)
		if q.Name == "" || len(q.Name) > 64 || q.ExpiresAt != nil && (!q.ExpiresAt.After(now) || q.ExpiresAt.After(now.AddDate(2, 0, 0))) {
			return nil, rpcwire.Bad("invalid credential name or expiry")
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
		res, e := tx.ExecContext(ctx, "INSERT INTO merchant_api_credential(merchant_id,api_key,secret_cipher) VALUES(?,?,?)", mid, key, encrypted)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		if e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_credential_policy(credential_id,name,expires_at) VALUES(?,?,?)", id, q.Name, q.ExpiresAt); e != nil {
			return nil, e
		}
		if len(prefixes) > 0 {
			b, e := json.Marshal(prefixes)
			if e != nil {
				return nil, e
			}
			if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_credential_network(credential_id,prefixes) VALUES(?,?)", id, string(b)); e != nil {
				return nil, e
			}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=0,locked_until=NULL WHERE id=?", uid); e != nil {
			return nil, e
		}
		return map[string]any{"id": id, "api_key": key, "api_secret": value}, tx.Commit()
	case "portal.credential.revoke":
		res, e := tx.ExecContext(ctx, "UPDATE merchant_api_credential SET status=0 WHERE id=? AND merchant_id=? AND status=1", q.ID, mid)
		if e != nil {
			return nil, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return nil, e
		}
		if n != 1 {
			return nil, status.Error(codes.NotFound, "active credential not found")
		}
	default:
		return nil, rpcwire.Bad("unknown portal action")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET failed_count=0,locked_until=NULL WHERE id=?", uid); e != nil {
		return nil, e
	}
	return map[string]bool{"ok": true}, tx.Commit()
}

func portalUsers(ctx context.Context, tx *sql.Tx, mid uint64) ([]PortalIdentity, error) {
	rows, e := tx.QueryContext(ctx, "SELECT id,merchant_id,username,role,status FROM merchant_portal_user WHERE merchant_id=? ORDER BY id LIMIT 500", mid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PortalIdentity{}
	for rows.Next() {
		var a PortalIdentity
		if e = rows.Scan(&a.ID, &a.MerchantID, &a.Username, &a.Role, &a.Status); e != nil {
			return nil, e
		}
		out = append(out, a)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	for i := range out {
		if e = loadScopes(ctx, tx, &out[i]); e != nil {
			return nil, e
		}
	}
	return out, nil
}

func portalCredentials(ctx context.Context, tx *sql.Tx, mid uint64) (any, error) {
	rows, e := tx.QueryContext(ctx, "SELECT c.id,c.api_key,c.status,COALESCE(p.name,''),p.expires_at,c.created_at,COALESCE(n.prefixes,JSON_ARRAY()) FROM merchant_api_credential c LEFT JOIN merchant_credential_policy p ON p.credential_id=c.id LEFT JOIN merchant_credential_network n ON n.credential_id=c.id WHERE c.merchant_id=? ORDER BY c.id DESC LIMIT 500", mid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id uint64
		var key, name string
		var st int
		var expiry *time.Time
		var created time.Time
		var networks []byte
		if e = rows.Scan(&id, &key, &st, &name, &expiry, &created, &networks); e != nil {
			return nil, e
		}
		if len(key) > 12 {
			key = key[:7] + "…" + key[len(key)-4:]
		}
		out = append(out, map[string]any{"id": id, "api_key": key, "name": name, "status": st, "expires_at": expiry, "created_at": created, "ip_prefixes": json.RawMessage(networks)})
	}
	return out, rows.Err()
}

func (s Service) portalAdmin(ctx context.Context, action string, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	if action == "portal.admin.owner.save" {
		release, e := portalHashGuard(ctx)
		if e != nil {
			return nil, e
		}
		defer release()
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var mid uint64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM merchant WHERE id=? FOR UPDATE", q.MerchantID).Scan(&mid); e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "merchant not found")
	}
	if e != nil {
		return nil, e
	}
	if action == "portal.admin.users" {
		v, e := portalUsers(ctx, tx, mid)
		if e != nil {
			return nil, e
		}
		return v, tx.Commit()
	}
	if !portalName.MatchString(q.Username) {
		return nil, rpcwire.Bad("invalid owner username")
	}
	h, e := auth.PasswordHash(q.Password)
	if e != nil {
		return nil, rpcwire.Bad(e.Error())
	}
	var uid uint64
	var name string
	e = tx.QueryRowContext(ctx, "SELECT id,username FROM merchant_portal_user WHERE merchant_id=? AND role='OWNER' FOR UPDATE", mid).Scan(&uid, &name)
	if e == sql.ErrNoRows {
		_, e = tx.ExecContext(ctx, "INSERT INTO merchant_portal_user(merchant_id,username,password_hash,role) VALUES(?,?,?,'OWNER')", mid, q.Username, h)
	} else if e == nil {
		if name != q.Username {
			return nil, rpcwire.Bad("owner username is immutable")
		}
		if _, e = tx.ExecContext(ctx, "UPDATE merchant_portal_user SET password_hash=?,failed_count=0,locked_until=NULL WHERE id=?", h, uid); e != nil {
			return nil, e
		}
		_, e = tx.ExecContext(ctx, "DELETE FROM merchant_portal_session WHERE user_id=?", uid)
	}
	if e != nil {
		return nil, e
	}
	return map[string]bool{"ok": true}, tx.Commit()
}
