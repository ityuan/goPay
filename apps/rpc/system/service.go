package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,64}$`)
	Permissions     = []string{"system:health:read", "system:config:read", "system:config:write", "system:config:storage:read", "system:config:storage:write", "system:config:storage:test", "system:file:read", "system:file:write", "system:admin:read", "system:admin:write", "system:role:read", "system:role:write", "merchant:read", "merchant:write", "merchant:credential:write", "channel:read", "channel:write", "trade:read", "trade:query", "trade:exception:manage", "trade:transfer:review", "trade:notify:retry", "ledger:reconcile:read", "ledger:reconcile:create", "ledger:reconcile:manage", "ledger:reconcile:approve", "ledger:reconcile:evidence", "ledger:adjustment:read", "ledger:adjustment:create", "ledger:adjustment:approve", "ledger:adjustment:post", "ledger:account:read", "ledger:journal:read", "ledger:settlement:read", "ledger:settlement:write", "ledger:reconcile:run", "ledger:payout:read", "ledger:payout:prepare", "ledger:payout:confirm", "ledger:payout:fail"}
)

type Service struct {
	DB             *sql.DB
	JWTKey         []byte
	ConfigKey      []byte
	StorageAllowed string
}
type Identity struct {
	ID          uint64   `json:"id"`
	Username    string   `json:"username"`
	Root        bool     `json:"root"`
	Permissions []string `json:"permissions"`
}
type account struct {
	ID, Version    uint64
	Username, Hash string
	Role           sql.NullInt64
	Root           bool
	Status         int
	Failed         int
	Locked         sql.NullTime
}

func readAccount(row *sql.Row) (account, error) {
	var a account
	e := row.Scan(&a.ID, &a.Username, &a.Hash, &a.Role, &a.Root, &a.Status, &a.Version, &a.Failed, &a.Locked)
	return a, e
}

const accountCols = "id,username,password_hash,role_id,is_root,status,token_version,failed_count,locked_until"

func (s Service) Install(ctx context.Context, user, password string) error {
	if !usernamePattern.MatchString(user) {
		return rpcwire.Bad("invalid username")
	}
	hash, e := auth.PasswordHash(password)
	if e != nil {
		return rpcwire.Bad(e.Error())
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var done bool
	if e = tx.QueryRowContext(ctx, "SELECT installed FROM sys_install WHERE id=1 FOR UPDATE").Scan(&done); e != nil {
		return e
	}
	if done {
		return status.Error(codes.AlreadyExists, "already installed")
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO sys_admin(username,password_hash,is_root) VALUES(?,?,1)", user, hash); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sys_install SET installed=1 WHERE id=1"); e != nil {
		return e
	}
	return tx.Commit()
}

func (s Service) identity(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, a account,
) (Identity, error) {
	i := Identity{ID: a.ID, Username: a.Username, Root: a.Root, Permissions: []string{}}
	if a.Root {
		i.Permissions = append([]string(nil), Permissions...)
		return i, nil
	}
	if !a.Role.Valid {
		return i, nil
	}
	var raw []byte
	if e := q.QueryRowContext(ctx, "SELECT permissions FROM sys_role WHERE id=?", a.Role.Int64).Scan(&raw); e != nil {
		return i, e
	}
	return i, json.Unmarshal(raw, &i.Permissions)
}

func (s Service) login(ctx context.Context, raw []byte) (any, error) {
	var r struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Factor   string `json:"factor"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	deny := status.Error(codes.Unauthenticated, "invalid username, password or verification code")
	if !usernamePattern.MatchString(r.Username) || len(r.Password) > 256 {
		return nil, deny
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	a, e := readAccount(tx.QueryRowContext(ctx, "SELECT "+accountCols+" FROM sys_admin WHERE username=? FOR UPDATE", r.Username))
	if errors.Is(e, sql.ErrNoRows) {
		return nil, deny
	}
	if e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	if a.Status != 1 || a.Locked.Valid && a.Locked.Time.After(now) {
		return nil, deny
	}
	valid := auth.CheckPassword(r.Password, a.Hash)
	if valid {
		valid, e = s.verifyLoginFactor(ctx, tx, a.ID, r.Factor, now)
		if e != nil {
			return nil, e
		}
	}
	if !valid {
		failed := a.Failed + 1
		var locked any
		if a.Locked.Valid && !a.Locked.Time.After(now) {
			failed = 1
		}
		if failed >= 5 {
			locked = now.Add(15 * time.Minute)
		}
		if _, e = tx.ExecContext(ctx, "UPDATE sys_admin SET failed_count=?,locked_until=? WHERE id=?", failed, locked, a.ID); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return nil, deny
	}
	var rawTTL []byte
	var ttl int
	if e = tx.QueryRowContext(ctx, "SELECT config_value FROM sys_config WHERE config_key='security.session_minutes'").Scan(&rawTTL); e != nil {
		return nil, e
	}
	if json.Unmarshal(rawTTL, &ttl) != nil || ttl < 5 || ttl > 1440 {
		return nil, errors.New("invalid session config")
	}
	token, c, e := auth.Issue(s.JWTKey, a.ID, a.Version, now, time.Duration(ttl)*time.Minute)
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO sys_session(jti,admin_id,expires_at) VALUES(?,?,?)", c.ID, a.ID, time.Unix(c.Expiry, 0).UTC()); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sys_admin SET failed_count=0,locked_until=NULL WHERE id=?", a.ID); e != nil {
		return nil, e
	}
	i, e := s.identity(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"token": token, "identity": i}, nil
}

func (s Service) authorize(ctx context.Context, token string) (Identity, auth.Claims, error) {
	c, e := auth.Verify(s.JWTKey, token, time.Now())
	if e != nil {
		return Identity{}, c, status.Error(codes.Unauthenticated, "session expired")
	}
	a, e := readAccount(s.DB.QueryRowContext(ctx, "SELECT "+accountCols+" FROM sys_admin WHERE id=? AND EXISTS(SELECT 1 FROM sys_session WHERE jti=? AND admin_id=? AND expires_at>UTC_TIMESTAMP())", c.Subject, c.ID, c.Subject))
	if errors.Is(e, sql.ErrNoRows) {
		return Identity{}, c, status.Error(codes.Unauthenticated, "session expired")
	}
	if e != nil {
		return Identity{}, c, e
	}
	if a.Status != 1 || a.Version != c.Version {
		return Identity{}, c, status.Error(codes.Unauthenticated, "session revoked")
	}
	i, e := s.identity(ctx, s.DB, a)
	return i, c, e
}

func (s Service) Handle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "health.ready":
		if e := s.DB.PingContext(ctx); e != nil {
			return nil, status.Error(codes.Unavailable, "database unavailable")
		}
		return map[string]string{"status": "READY"}, nil
	case "login":
		return s.login(ctx, c.Body)
	case "mfa.status", "mfa.begin", "mfa.confirm", "mfa.disable":
		return s.manageMFA(ctx, c.Action, c.Body)
	case "authorize", "logout":
		var r struct {
			Token string `json:"token"`
		}
		if e := rpcwire.Decode(c.Body, &r); e != nil {
			return nil, e
		}
		i, claims, e := s.authorize(ctx, r.Token)
		if e != nil {
			return nil, e
		}
		if c.Action == "logout" {
			_, e = s.DB.ExecContext(ctx, "DELETE FROM sys_session WHERE jti=?", claims.ID)
			return map[string]bool{"ok": e == nil}, e
		}
		return i, nil
	case "file.list", "file.get", "file.register":
		return s.fileCatalog(ctx, c.Action, c.Body)
	case "config.storage.get":
		return s.storageGet(ctx)
	case "config.storage.save":
		return s.storageSave(ctx, c.Body)
	case "config.list":
		return s.configList(ctx)
	case "config.update":
		return s.configUpdate(ctx, c.Body)
	case "config.update-batch":
		return s.configUpdateBatch(ctx, c.Body)
	case "role.list":
		return s.roleList(ctx)
	case "role.save":
		return s.roleSave(ctx, c.Body)
	case "admin.list":
		return s.adminList(ctx)
	case "admin.save":
		return s.adminSave(ctx, c.Body)
	default:
		return nil, status.Error(codes.Unimplemented, "unknown system action")
	}
}
