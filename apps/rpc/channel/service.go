package channel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
	"github.com/ityuan/goPay/apps/rpc/channel/internal/repository"
	"github.com/ityuan/goPay/pkg/payment/provider"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Service struct {
	DB            *sql.DB
	Key           []byte
	Merchant      rpcwire.Client
	System        rpcwire.Client
	testTransport http.RoundTripper
}

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)

type Method struct {
	IconCode  string `json:"icon_code"`
	SortOrder int    `json:"sort_order"`
	ID        uint64 `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    int    `json:"status"`
}
type Channel struct {
	MethodName string            `json:"method_name"`
	ID         uint64            `json:"id"`
	Code       string            `json:"code"`
	Name       string            `json:"name"`
	MethodID   uint64            `json:"method_id"`
	PluginCode string            `json:"plugin_code"`
	Status     int               `json:"status"`
	Limit      tradelimit.Config `json:"trade_limit"`
	Version    uint64            `json:"version"`
	Configured bool              `json:"configured"`
}
type ChannelSave struct {
	Channel
	Config map[string]string `json:"plugin_config,omitempty"`
}

func validStatus(v int) bool { return v == 0 || v == 1 }
func notFound(e error, what string) error {
	if errors.Is(e, sql.ErrNoRows) {
		return status.Error(codes.NotFound, what+" not found")
	}
	return e
}

func (s Service) Handle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "channel.dashboard":
		return s.dashboard(ctx, c.Body)
	case "health.ready":
		if e := s.DB.PingContext(ctx); e != nil {
			return nil, status.Error(codes.Unavailable, "database unavailable")
		}
		return map[string]string{"status": "READY"}, nil
	case "route.select":
		return s.selectRoute(ctx, c.Body)
	case "route.preview":
		return s.previewRoute(ctx, c.Body)
	case "channel.stats":
		return s.stats(ctx, c.Body)
	case "collection.list":
		return s.collectionList(ctx, c.Body)
	case "cashier.methods":
		return s.cashierMethods(ctx, c.Body)
	case "plugin.list":
		return plugins, nil
	case "channel.connection-test":
		return s.connectionTest(ctx, c.Body)
	case "channel.connection-preflight":
		return s.connectionPreflight(ctx, c.Body)
	case "method.list":
		return s.methods(ctx)
	case "method.save":
		return s.methodSave(ctx, c.Body)
	case "channel.names":
		return s.channelNames(ctx, c.Body)
	case "channel.get":
		var q struct {
			ID uint64 `json:"id"`
		}
		if e := rpcwire.Decode(c.Body, &q); e != nil {
			return nil, e
		}
		if q.ID == 0 {
			return nil, rpcwire.Bad("channel required")
		}
		items, e := s.channelRows(ctx, q.ID)
		if e != nil {
			return nil, e
		}
		if len(items) == 0 {
			return nil, status.Error(codes.NotFound, "channel not found")
		}
		return items[0], nil
	case "channel.list":
		return s.channels(ctx)
	case "channel.save":
		return s.channelSave(ctx, c.Body)
	case "group.list":
		return s.groups(ctx)
	case "group.save":
		return s.groupSave(ctx, c.Body)
	case "authorization.list":
		return s.authorizations(ctx, c.Body)
	case "authorization.allocate":
		return s.allocateChannels(ctx, c.Body)
	case "authorization.save":
		return s.authorizationSave(ctx, c.Body)
	case "paymentconfig.list":
		return s.paymentConfigs(ctx, c.Body)
	case "paymentconfig.save":
		return s.paymentConfigSave(ctx, c.Body)
	case "quota.get":
		return s.quota(ctx, c.Body)
	case "quota.reservations":
		return s.quotaReservations(ctx, c.Body)
	case "providerkey.list":
		return s.providerKeys(ctx, c.Body)
	case "providerkey.save":
		return s.providerKeySave(ctx, c.Body)
	// Internal trade integration remains gated; never registered in admin-api.
	case "quota.reserve", "quota.confirm", "quota.release":
		return nil, status.Error(codes.FailedPrecondition, "payment execution not enabled")
	default:
		return nil, status.Error(codes.Unimplemented, "unknown channel action")
	}
}

func (s Service) methods(ctx context.Context) (any, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT id,code,name,status,icon_code,sort_order FROM payment_method ORDER BY sort_order,id LIMIT 500")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Method{}
	for rows.Next() {
		var v Method
		if e = rows.Scan(&v.ID, &v.Code, &v.Name, &v.Status, &v.IconCode, &v.SortOrder); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) methodSave(ctx context.Context, raw []byte) (any, error) {
	var v Method
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	if v.IconCode == "" {
		v.IconCode = "payment"
	}
	if !validMethodMetadata(v.IconCode, v.SortOrder) {
		return nil, rpcwire.Bad("invalid payment method icon or sort order")
	}
	v.Name = strings.TrimSpace(v.Name)
	if v.Code == "cashier" || !codePattern.MatchString(v.Code) || v.Name == "" || len(v.Name) > 128 || !validStatus(v.Status) {
		return nil, rpcwire.Bad("invalid method")
	}
	if v.ID == 0 {
		r, e := s.DB.ExecContext(ctx, "INSERT INTO payment_method(code,name,status,icon_code,sort_order) VALUES(?,?,?,?,?)", v.Code, v.Name, v.Status, v.IconCode, v.SortOrder)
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
	if e = tx.QueryRowContext(ctx, "SELECT code FROM payment_method WHERE id=? FOR UPDATE", v.ID).Scan(&code); e != nil {
		return nil, notFound(e, "payment method")
	}
	if code != v.Code {
		return nil, rpcwire.Bad("method code is immutable")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE payment_method SET name=?,status=?,icon_code=?,sort_order=? WHERE id=?", v.Name, v.Status, v.IconCode, v.SortOrder, v.ID); e != nil {
		return nil, e
	}
	return map[string]uint64{"id": v.ID}, tx.Commit()
}

func (s Service) channels(ctx context.Context) (any, error) { return s.channelRows(ctx, 0) }
func (s Service) channelRows(ctx context.Context, id uint64) ([]Channel, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT c.id,c.channel_code,c.channel_name,c.payment_method_id,c.plugin_code,c.status,c.trade_limit,c.config_version,JSON_CONTAINS_PATH(c.plugin_config,'one','$.cipher'),COALESCE(m.name,'') FROM payment_channel c LEFT JOIN payment_method m ON m.id=c.payment_method_id WHERE (?=0 OR c.id=?) ORDER BY c.id DESC LIMIT 500", id, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		var v Channel
		var raw []byte
		if e = rows.Scan(&v.ID, &v.Code, &v.Name, &v.MethodID, &v.PluginCode, &v.Status, &raw, &v.Version, &v.Configured, &v.MethodName); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v.Limit); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) channelSave(ctx context.Context, raw []byte) (any, error) {
	var v ChannelSave
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	v.Name = strings.TrimSpace(v.Name)
	if !codePattern.MatchString(v.Code) || v.Name == "" || len(v.Name) > 128 || v.MethodID == 0 || !validStatus(v.Status) {
		return nil, rpcwire.Bad("invalid channel")
	}
	if e := v.Limit.Validate(); e != nil {
		return nil, rpcwire.Bad(e.Error())
	}
	plugin, ok := pluginByCode(v.PluginCode)
	if !ok {
		return nil, rpcwire.Bad("unknown compiled plugin")
	}
	var method string
	if e := s.DB.QueryRowContext(ctx, "SELECT code FROM payment_method WHERE id=?", v.MethodID).Scan(&method); e != nil {
		return nil, notFound(e, "payment method")
	}
	if plugin.Method != method {
		return nil, rpcwire.Bad("plugin and method mismatch")
	}
	// Admin may configure an inactive channel; no adapter may become active
	// until an implemented plugin exists.
	if v.Status == 1 && !plugin.Implemented {
		return nil, status.Error(codes.FailedPrecondition, "official adapter not implemented; channel must stay disabled")
	}
	config := "{}"
	if v.Config != nil {
		allowed := map[string]bool{}
		for _, field := range plugin.Fields {
			allowed[field.Key] = true
			if field.Required && strings.TrimSpace(v.Config[field.Key]) == "" {
				return nil, rpcwire.Bad("required plugin field missing: " + field.Key)
			}
		}
		for key := range v.Config {
			if !allowed[key] {
				return nil, rpcwire.Bad("unknown plugin parameter")
			}
		}
		b, e := json.Marshal(v.Config)
		if e != nil {
			return nil, e
		}
		cipher, e := secret.Seal(s.Key, b, []byte(v.Code+":"+v.PluginCode))
		if e != nil {
			return nil, e
		}
		enc, e := json.Marshal(map[string]string{"cipher": cipher})
		if e != nil {
			return nil, e
		}
		config = string(enc)
	}
	limit, e := json.Marshal(v.Limit)
	if e != nil {
		return nil, e
	}
	if v.ID == 0 {
		res, e := s.DB.ExecContext(ctx, "INSERT INTO payment_channel(channel_code,channel_name,payment_method_id,plugin_code,plugin_config,trade_limit,status) VALUES(?,?,?,?,?,?,?)", v.Code, v.Name, v.MethodID, v.PluginCode, config, string(limit), v.Status)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		return map[string]int64{"id": id}, e
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var code, oldPlugin string
	var mid, ver uint64
	var oldConfig string
	if e = tx.QueryRowContext(ctx, "SELECT channel_code,payment_method_id,plugin_code,config_version,plugin_config FROM payment_channel WHERE id=? FOR UPDATE", v.ID).Scan(&code, &mid, &oldPlugin, &ver, &oldConfig); e != nil {
		return nil, notFound(e, "channel")
	}
	if code != v.Code || mid != v.MethodID || oldPlugin != v.PluginCode {
		return nil, rpcwire.Bad("channel identity is immutable")
	}
	if ver != v.Version {
		return nil, status.Error(codes.Aborted, "channel changed; reload")
	}
	if v.Config == nil {
		config = oldConfig
	}
	if _, e = tx.ExecContext(ctx, "UPDATE payment_channel SET channel_name=?,plugin_config=?,trade_limit=?,status=?,config_version=config_version+1 WHERE id=?", v.Name, config, string(limit), v.Status, v.ID); e != nil {
		return nil, e
	}
	return map[string]uint64{"id": v.ID}, tx.Commit()
}

func (s Service) businessZone(ctx context.Context) (*time.Location, error) {
	var items []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if e := s.System.Call(ctx, "config.list", struct{}{}, &items); e != nil {
		return nil, e
	}
	for _, item := range items {
		if item.Key == "business.timezone" {
			var name string
			if e := json.Unmarshal(item.Value, &name); e != nil {
				return nil, e
			}
			return time.LoadLocation(name)
		}
	}
	return nil, errors.New("business timezone missing")
}

func (s Service) quota(ctx context.Context, raw []byte) (any, error) {
	var r struct {
		ChannelID  uint64 `json:"channel_id"`
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	if r.ChannelID == 0 {
		return nil, rpcwire.Bad("channel required")
	}
	zone, e := s.businessZone(ctx)
	if e != nil {
		return nil, e
	}
	return (repository.QuotaStore{DB: s.DB, Zone: zone}).Snapshot(ctx, r.ChannelID, r.MerchantID)
}

type ProviderKey struct {
	ChannelID    uint64     `json:"channel_id"`
	ProviderCode string     `json:"provider_code"`
	KeyID        string     `json:"key_id"`
	PublicKeyPEM string     `json:"public_key_pem"`
	ValidFrom    time.Time  `json:"valid_from"`
	ValidUntil   *time.Time `json:"valid_until,omitempty"`
	Status       int        `json:"status"`
}

func (s Service) providerKeySave(ctx context.Context, raw []byte) (any, error) {
	var v ProviderKey
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	if v.ChannelID == 0 || (v.ProviderCode != "wechat" && v.ProviderCode != "alipay") || !regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`).MatchString(v.KeyID) || !validStatus(v.Status) || v.ValidFrom.IsZero() || v.ValidUntil != nil && !v.ValidUntil.After(v.ValidFrom) {
		return nil, rpcwire.Bad("invalid provider trust key")
	}
	if _, e := provider.PublicPEM(v.PublicKeyPEM); e != nil {
		return nil, rpcwire.Bad("invalid provider public key")
	}
	expected := ""
	if v.ProviderCode == "wechat" {
		expected = "wechat_api"
	} else {
		expected = "alipay_api"
	}
	var plugin string
	if e := s.DB.QueryRowContext(ctx, "SELECT plugin_code FROM payment_channel WHERE id=?", v.ChannelID).Scan(&plugin); e != nil {
		return nil, notFound(e, "channel")
	}
	if plugin != expected {
		return nil, rpcwire.Bad("provider key does not match channel plugin")
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var old string
	e = tx.QueryRowContext(ctx, "SELECT public_key_pem FROM channel_provider_trust_key WHERE channel_id=? AND provider_code=? AND key_id=? FOR UPDATE", v.ChannelID, v.ProviderCode, v.KeyID).Scan(&old)
	if e == nil && old != v.PublicKeyPEM {
		return nil, status.Error(codes.AlreadyExists, "provider key ID is immutable; use a new ID for rotation")
	}
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO channel_provider_trust_key(channel_id,provider_code,key_id,public_key_pem,valid_from,valid_until,status)
 VALUES(?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE valid_from=VALUES(valid_from),valid_until=VALUES(valid_until),status=VALUES(status)`, v.ChannelID, v.ProviderCode, v.KeyID, v.PublicKeyPEM, v.ValidFrom.UTC(), v.ValidUntil, v.Status)
	if e != nil {
		return nil, e
	}
	return map[string]string{"status": "SAVED"}, tx.Commit()
}

func (s Service) providerKeys(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		ChannelID uint64 `json:"channel_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.ChannelID == 0 {
		return nil, rpcwire.Bad("channel required")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT channel_id,provider_code,key_id,public_key_pem,valid_from,valid_until,status FROM channel_provider_trust_key WHERE channel_id=? ORDER BY provider_code,key_id", q.ChannelID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []ProviderKey{}
	for rows.Next() {
		var v ProviderKey
		var until sql.NullTime
		if e = rows.Scan(&v.ChannelID, &v.ProviderCode, &v.KeyID, &v.PublicKeyPEM, &v.ValidFrom, &until, &v.Status); e != nil {
			return nil, e
		}
		if until.Valid {
			t := until.Time
			v.ValidUntil = &t
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func validMethodMetadata(icon string, sort int) bool {
	if sort < 0 || sort > 999 {
		return false
	}
	switch icon {
	case "payment", "alipay", "wechat", "bank":
		return true
	}
	return false
}
