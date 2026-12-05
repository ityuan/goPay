package channel

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"

	"github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Member struct {
	ChannelName string `json:"channel_name,omitempty"`
	ChannelID   uint64 `json:"channel_id"`
	Weight      int    `json:"weight"`
	SortOrder   int    `json:"sort_order"`
}
type Group struct {
	MethodName string   `json:"method_name"`
	Remark     string   `json:"remark"`
	ID         uint64   `json:"id"`
	Name       string   `json:"name"`
	MethodID   uint64   `json:"method_id"`
	Strategy   string   `json:"strategy"`
	FixedID    *uint64  `json:"fixed_channel_id"`
	Status     int      `json:"status"`
	Members    []Member `json:"members"`
}

func (s Service) groups(ctx context.Context) (any, error) {
	rows, e := s.DB.QueryContext(ctx, "SELECT g.id,g.name,g.payment_method_id,g.strategy,g.fixed_channel_id,g.status,g.remark,COALESCE(m.name,'') FROM channel_group g LEFT JOIN payment_method m ON m.id=g.payment_method_id ORDER BY g.id LIMIT 500")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var v Group
		if e = rows.Scan(&v.ID, &v.Name, &v.MethodID, &v.Strategy, &v.FixedID, &v.Status, &v.Remark, &v.MethodName); e != nil {
			return nil, e
		}
		v.Members = []Member{}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	for i := range out {
		rs, e := s.DB.QueryContext(ctx, "SELECT channel_id,weight,sort_order FROM channel_group_item WHERE group_id=? ORDER BY sort_order,channel_id", out[i].ID)
		if e != nil {
			return nil, e
		}
		for rs.Next() {
			var v Member
			if e = rs.Scan(&v.ChannelID, &v.Weight, &v.SortOrder); e != nil {
				rs.Close()
				return nil, e
			}
			out[i].Members = append(out[i].Members, v)
		}
		e = rs.Err()
		rs.Close()
		if e != nil {
			return nil, e
		}
	}
	return out, nil
}

func (s Service) groupSave(ctx context.Context, raw []byte) (any, error) {
	var v Group
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Remark = strings.TrimSpace(v.Remark)
	if len(v.Remark) > 512 || v.Name == "" || len(v.Name) > 128 || v.MethodID == 0 || !validStatus(v.Status) || len(v.Members) < 1 || len(v.Members) > 100 {
		return nil, rpcwire.Bad("invalid group")
	}
	if v.Strategy != "FIXED" && v.Strategy != "ROUND_ROBIN" && v.Strategy != "WEIGHTED_RANDOM" {
		return nil, rpcwire.Bad("invalid strategy")
	}
	seen := map[uint64]bool{}
	for _, m := range v.Members {
		if m.ChannelID == 0 || seen[m.ChannelID] || m.Weight < 1 || m.Weight > 1000000 {
			return nil, rpcwire.Bad("invalid or duplicate member")
		}
		seen[m.ChannelID] = true
	}
	if v.Strategy == "FIXED" {
		if v.FixedID == nil || !seen[*v.FixedID] {
			return nil, rpcwire.Bad("fixed member required")
		}
	} else {
		v.FixedID = nil
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	// Stable physical channel locking order shared with quota and authorization writes.
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		var mid uint64
		if e = tx.QueryRowContext(ctx, "SELECT payment_method_id FROM payment_channel WHERE id=? FOR UPDATE", id).Scan(&mid); e != nil {
			return nil, notFound(e, "channel")
		}
		if mid != v.MethodID {
			return nil, rpcwire.Bad("group member payment method mismatch")
		}
	}
	if v.ID == 0 {
		res, e := tx.ExecContext(ctx, "INSERT INTO channel_group(name,payment_method_id,strategy,fixed_channel_id,status,remark) VALUES(?,?,?,?,?,?)", v.Name, v.MethodID, v.Strategy, v.FixedID, v.Status, v.Remark)
		if e != nil {
			return nil, e
		}
		id, e := res.LastInsertId()
		if e != nil {
			return nil, e
		}
		v.ID = uint64(id)
	} else {
		var mid uint64
		if e = tx.QueryRowContext(ctx, "SELECT payment_method_id FROM channel_group WHERE id=? FOR UPDATE", v.ID).Scan(&mid); e != nil {
			return nil, notFound(e, "group")
		}
		if mid != v.MethodID {
			return nil, rpcwire.Bad("group payment method is immutable")
		}
		if _, e = tx.ExecContext(ctx, "UPDATE channel_group SET name=?,strategy=?,fixed_channel_id=?,status=?,remark=? WHERE id=?", v.Name, v.Strategy, v.FixedID, v.Status, v.Remark, v.ID); e != nil {
			return nil, e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM channel_group_item WHERE group_id=?", v.ID); e != nil {
			return nil, e
		}
	}
	for _, m := range v.Members {
		if _, e = tx.ExecContext(ctx, "INSERT INTO channel_group_item(group_id,channel_id,weight,sort_order) VALUES(?,?,?,?)", v.ID, m.ChannelID, m.Weight, m.SortOrder); e != nil {
			return nil, e
		}
	}
	return map[string]uint64{"id": v.ID}, tx.Commit()
}

type Authorization struct {
	ChannelName string            `json:"channel_name,omitempty"`
	MerchantID  uint64            `json:"merchant_id"`
	ChannelID   uint64            `json:"channel_id"`
	Status      int               `json:"status"`
	Limit       tradelimit.Config `json:"trade_limit"`
	Version     uint64            `json:"version"`
}

func (s Service) merchantExists(ctx context.Context, id uint64) error {
	if id == 0 {
		return rpcwire.Bad("merchant required")
	}
	var m map[string]int
	return s.Merchant.Call(ctx, "merchant.exists", map[string]uint64{"id": id}, &m)
}

func (s Service) authorizations(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT merchant_id,channel_id,status,trade_limit,config_version FROM merchant_payment_channel WHERE merchant_id=? ORDER BY channel_id LIMIT 500", q.MerchantID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Authorization{}
	for rows.Next() {
		var v Authorization
		var b []byte
		if e = rows.Scan(&v.MerchantID, &v.ChannelID, &v.Status, &b, &v.Version); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &v.Limit); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) authorizationSave(ctx context.Context, raw []byte) (any, error) {
	var v Authorization
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	if v.ChannelID == 0 || !validStatus(v.Status) {
		return nil, rpcwire.Bad("invalid authorization")
	}
	if e := v.Limit.Validate(); e != nil {
		return nil, rpcwire.Bad(e.Error())
	}
	if e := s.merchantExists(ctx, v.MerchantID); e != nil {
		return nil, e
	}
	b, e := json.Marshal(v.Limit)
	if e != nil {
		return nil, e
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var id uint64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM payment_channel WHERE id=? FOR UPDATE", v.ChannelID).Scan(&id); e != nil {
		return nil, notFound(e, "channel")
	}
	var version uint64
	e = tx.QueryRowContext(ctx, "SELECT config_version FROM merchant_payment_channel WHERE merchant_id=? AND channel_id=? FOR UPDATE", v.MerchantID, v.ChannelID).Scan(&version)
	if e == sql.ErrNoRows {
		if v.Version != 0 {
			return nil, status.Error(codes.Aborted, "authorization changed")
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO merchant_payment_channel(merchant_id,channel_id,trade_limit,status) VALUES(?,?,?,?)", v.MerchantID, v.ChannelID, string(b), v.Status)
	} else if e == nil {
		if version != v.Version {
			return nil, status.Error(codes.Aborted, "authorization changed; reload")
		}
		_, e = tx.ExecContext(ctx, "UPDATE merchant_payment_channel SET trade_limit=?,status=?,config_version=config_version+1 WHERE merchant_id=? AND channel_id=?", string(b), v.Status, v.MerchantID, v.ChannelID)
	}
	if e != nil {
		return nil, e
	}
	return map[string]bool{"ok": true}, tx.Commit()
}

type PaymentConfig struct {
	MethodName string `json:"method_name"`
	GroupName  string `json:"group_name"`
	MerchantID uint64 `json:"merchant_id"`
	MethodID   uint64 `json:"method_id"`
	GroupID    uint64 `json:"group_id"`
	FeeBP      int    `json:"fee_bp"`
	Status     int    `json:"status"`
}

func (s Service) paymentConfigs(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT c.merchant_id,c.payment_method_id,c.channel_group_id,c.fee_bp,c.status,COALESCE(m.name,''),COALESCE(g.name,'') FROM merchant_payment_config c LEFT JOIN payment_method m ON m.id=c.payment_method_id LEFT JOIN channel_group g ON g.id=c.channel_group_id WHERE c.merchant_id=? ORDER BY c.payment_method_id LIMIT 500", q.MerchantID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PaymentConfig{}
	for rows.Next() {
		var v PaymentConfig
		if e = rows.Scan(&v.MerchantID, &v.MethodID, &v.GroupID, &v.FeeBP, &v.Status, &v.MethodName, &v.GroupName); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s Service) paymentConfigSave(ctx context.Context, raw []byte) (any, error) {
	var v PaymentConfig
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	if v.MethodID == 0 || v.GroupID == 0 || v.FeeBP < 0 || v.FeeBP > 10000 || !validStatus(v.Status) {
		return nil, rpcwire.Bad("invalid merchant payment config")
	}
	if e := s.merchantExists(ctx, v.MerchantID); e != nil {
		return nil, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var mid uint64
	if e = tx.QueryRowContext(ctx, "SELECT payment_method_id FROM channel_group WHERE id=? FOR UPDATE", v.GroupID).Scan(&mid); e != nil {
		return nil, notFound(e, "group")
	}
	if mid != v.MethodID {
		return nil, rpcwire.Bad("group and method mismatch")
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO merchant_payment_config(merchant_id,payment_method_id,channel_group_id,fee_bp,status) VALUES(?,?,?,?,?) ON DUPLICATE KEY UPDATE channel_group_id=?,fee_bp=?,status=?", v.MerchantID, v.MethodID, v.GroupID, v.FeeBP, v.Status, v.GroupID, v.FeeBP, v.Status)
	if e != nil {
		return nil, e
	}
	return map[string]bool{"ok": true}, tx.Commit()
}
