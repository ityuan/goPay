package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/mail"
	"net/url"
	"strings"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ConfigItem struct {
	Key     string          `json:"key"`
	Group   string          `json:"group"`
	Value   json.RawMessage `json:"value"`
	Version uint64          `json:"version"`
}

func (s Service) configList(ctx context.Context) (any, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT config_key,group_code,config_value,version FROM sys_config WHERE config_key<>'storage.settings' ORDER BY group_code,config_key")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []ConfigItem{}
	for rows.Next() {
		var v ConfigItem
		if e = rows.Scan(&v.Key, &v.Group, &v.Value, &v.Version); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) configUpdate(ctx context.Context, raw []byte) (any, error) {
	var v struct {
		Key     string          `json:"key"`
		Value   json.RawMessage `json:"value"`
		Version uint64          `json:"version"`
	}
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	valid := validConfigValue(v.Key, v.Value)
	if !valid {
		return nil, rpcwire.Bad("invalid or read-only configuration")
	}
	res, e := s.DB.ExecContext(ctx, "UPDATE sys_config SET config_value=?,version=version+1 WHERE config_key=? AND version=?", string(v.Value), v.Key, v.Version)
	if e != nil {
		return nil, e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, status.Error(codes.Aborted, "configuration changed; reload")
	}
	return map[string]bool{"ok": true}, nil
}

func validConfigValue(key string, raw json.RawMessage) bool {
	switch key {
	case "site.name":
		var x string
		return json.Unmarshal(raw, &x) == nil && len(strings.TrimSpace(x)) > 0 && len(x) <= 128
	case "payment.callback_base":
		var x string
		if json.Unmarshal(raw, &x) != nil || x != strings.TrimSpace(x) || len(x) > 1800 {
			return false
		}
		u, e := url.Parse(x)
		return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
	case "payment.expire_seconds", "security.session_minutes":
		var x int
		if json.Unmarshal(raw, &x) != nil {
			return false
		}
		if key == "payment.expire_seconds" {
			return x >= 60 && x <= 86400
		}
		return x >= 5 && x <= 1440
	case "notify.retry_seconds":
		var x []int
		if json.Unmarshal(raw, &x) != nil || len(x) == 0 || len(x) > 12 {
			return false
		}
		last := 0
		for _, n := range x {
			if n < 1 || n > 86400 || n <= last {
				return false
			}
			last = n
		}
		return true
	default:
		// Transfer switch and business timezone remain read-only. Removed config keys are rejected.
		return false
	}
}

type Role struct {
	Description string   `json:"description"`
	ID          uint64   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

func (s Service) roleList(ctx context.Context) (any, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT id,name,permissions,description FROM sys_role ORDER BY id LIMIT 500")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var v Role
		var b []byte
		if e = rows.Scan(&v.ID, &v.Name, &b, &v.Description); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &v.Permissions); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) roleSave(ctx context.Context, raw []byte) (any, error) {
	var v Role
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	v.Name = strings.TrimSpace(v.Name)
	if len(v.Description) > 256 || v.Name == "" || len(v.Name) > 64 {
		return nil, rpcwire.Bad("invalid role name")
	}
	allowed := map[string]bool{}
	for _, p := range Permissions {
		allowed[p] = true
	}
	for _, p := range v.Permissions {
		if !allowed[p] {
			return nil, rpcwire.Bad("unknown permission")
		}
	}
	if v.Permissions == nil {
		v.Permissions = []string{}
	}
	b, e := json.Marshal(v.Permissions)
	if e != nil {
		return nil, e
	}
	if v.ID == 0 {
		res, e := s.DB.ExecContext(ctx, "INSERT INTO sys_role(name,permissions,description) VALUES(?,?,?)", v.Name, string(b), v.Description)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		return map[string]int64{"id": id}, e
	}
	_, e = s.DB.ExecContext(ctx, "UPDATE sys_role SET name=?,permissions=?,description=? WHERE id=?", v.Name, string(b), v.Description, v.ID)
	return map[string]uint64{"id": v.ID}, e
}

type AdminRow struct {
	DisplayName string `json:"display_name"`
	Phone       string `json:"phone"`
	Email       string `json:"email"`
	ID          uint64 `json:"id"`
	Username    string `json:"username"`
	RoleID      *int64 `json:"role_id"`
	Root        bool   `json:"root"`
	Status      int    `json:"status"`
}

func (s Service) adminList(ctx context.Context) (any, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT id,username,role_id,is_root,status,display_name,phone,email FROM sys_admin ORDER BY id LIMIT 500")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []AdminRow{}
	for rows.Next() {
		var v AdminRow
		if e = rows.Scan(&v.ID, &v.Username, &v.RoleID, &v.Root, &v.Status, &v.DisplayName, &v.Phone, &v.Email); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) adminSave(ctx context.Context, raw []byte) (any, error) {
	var v struct {
		DisplayName string `json:"display_name"`
		Phone       string `json:"phone"`
		Email       string `json:"email"`
		ID          uint64 `json:"id"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		RoleID      uint64 `json:"role_id"`
		Status      int    `json:"status"`
	}
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	if !validAdminContact(v.DisplayName, v.Phone, v.Email) {
		return nil, rpcwire.Bad("invalid administrator contact information")
	}
	if v.RoleID == 0 || (v.Status != 0 && v.Status != 1) {
		return nil, rpcwire.Bad("invalid role or status")
	}
	var hash string
	var e error
	if v.ID == 0 || v.Password != "" {
		hash, e = auth.PasswordHash(v.Password)
		if e != nil {
			return nil, rpcwire.Bad(e.Error())
		}
	}
	if v.ID == 0 {
		if !usernamePattern.MatchString(v.Username) {
			return nil, rpcwire.Bad("invalid username")
		}
		res, e := s.DB.ExecContext(ctx, "INSERT INTO sys_admin(username,password_hash,role_id,status,display_name,phone,email) VALUES(?,?,?,?,?,?,?)", v.Username, hash, v.RoleID, v.Status, v.DisplayName, v.Phone, v.Email)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		return map[string]int64{"id": id}, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var root bool
	if e = tx.QueryRowContext(ctx, "SELECT is_root FROM sys_admin WHERE id=? FOR UPDATE", v.ID).Scan(&root); e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "admin not found")
	} else if e != nil {
		return nil, e
	}
	if root {
		return nil, status.Error(codes.PermissionDenied, "installation root account is protected")
	}
	if hash != "" {
		_, e = tx.ExecContext(ctx, "UPDATE sys_admin SET display_name=?,phone=?,email=?,role_id=?,status=?,password_hash=?,token_version=token_version+1,failed_count=0,locked_until=NULL WHERE id=?", v.DisplayName, v.Phone, v.Email, v.RoleID, v.Status, hash, v.ID)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE sys_admin SET display_name=?,phone=?,email=?,role_id=?,status=?,token_version=token_version+1 WHERE id=?", v.DisplayName, v.Phone, v.Email, v.RoleID, v.Status, v.ID)
	}
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]uint64{"id": v.ID}, nil
}

func validAdminContact(name, phone, email string) bool {
	if len(name) > 64 || len(phone) > 32 || len(email) > 254 {
		return false
	}
	if strings.ContainsAny(phone, "\r\n") {
		return false
	}
	if email != "" {
		a, e := mail.ParseAddress(email)
		if e != nil || a.Address != email {
			return false
		}
	}
	return true
}
