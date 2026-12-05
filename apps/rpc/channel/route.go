package channel

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"

	"github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
	"github.com/ityuan/goPay/apps/rpc/channel/routing"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) selectRoute(ctx context.Context, raw []byte) (any, error) {
	return s.evaluateRoute(ctx, raw, false)
}

func (s Service) previewRoute(ctx context.Context, raw []byte) (any, error) {
	return s.evaluateRoute(ctx, raw, true)
}

func (s Service) evaluateRoute(ctx context.Context, raw []byte, preview bool) (any, error) {
	var r struct {
		MerchantID uint64   `json:"merchant_id"`
		Method     string   `json:"payment_method"`
		Amount     int64    `json:"amount"`
		Exclude    []uint64 `json:"exclude"`
		GroupID    uint64   `json:"group_id,omitempty"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	if (!preview && r.GroupID != 0) || (preview && r.GroupID == 0) || r.MerchantID == 0 || !codePattern.MatchString(r.Method) || r.Amount <= 0 || len(r.Exclude) > 100 {
		return nil, rpcwire.Bad("invalid route request")
	}
	var merchant map[string]int
	if e := s.Merchant.Call(ctx, "merchant.exists", map[string]uint64{"id": r.MerchantID}, &merchant); e != nil {
		return nil, e
	}
	if merchant["status"] != 1 {
		return nil, status.Error(codes.FailedPrecondition, "merchant disabled")
	}
	zone, e := s.businessZone(ctx)
	if e != nil {
		return nil, e
	}
	opts := &sql.TxOptions{Isolation: sql.LevelReadCommitted}
	if preview {
		opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	tx, e := s.DB.BeginTx(ctx, opts)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var gid, methodID uint64
	var fee int
	no := status.Error(codes.FailedPrecondition, "no eligible channel")
	e = tx.QueryRowContext(ctx, "SELECT mc.channel_group_id,mc.payment_method_id,mc.fee_bp FROM merchant_payment_config mc JOIN payment_method pm ON pm.id=mc.payment_method_id WHERE mc.merchant_id=? AND pm.code=? AND pm.status=1 AND mc.status=1", r.MerchantID, r.Method).Scan(&gid, &methodID, &fee)
	if e == sql.ErrNoRows {
		return nil, no
	}
	if e != nil {
		return nil, e
	}
	if preview && gid != r.GroupID {
		return nil, status.Error(codes.FailedPrecondition, "merchant is not configured for this group")
	}
	var strategy string
	var fixed sql.NullInt64
	groupSQL := "SELECT strategy,fixed_channel_id FROM channel_group WHERE id=? AND payment_method_id=? AND status=1"
	if !preview {
		groupSQL += " FOR UPDATE"
	}
	e = tx.QueryRowContext(ctx, groupSQL, gid, methodID).Scan(&strategy, &fixed)
	if e == sql.ErrNoRows {
		return nil, no
	}
	if e != nil {
		return nil, e
	}
	var nowTime sql.NullTime
	if e = tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&nowTime); e != nil {
		return nil, e
	}
	now := nowTime.Time.In(zone)
	day := now.Format("2006-01-02")
	rows, e := tx.QueryContext(ctx, `SELECT c.id,i.weight,i.sort_order,c.config_version,c.plugin_code,c.trade_limit,a.trade_limit,
 COALESCE(pd.success_amount,0),COALESCE(pp.pending_amount,0),COALESCE(md.success_amount,0),COALESCE(mp.pending_amount,0)
 FROM channel_group_item i JOIN payment_channel c ON c.id=i.channel_id
 JOIN merchant_payment_channel a ON a.channel_id=c.id AND a.merchant_id=? AND a.status=1
 LEFT JOIN channel_daily_quota pd ON pd.channel_id=c.id AND pd.merchant_id=0 AND pd.stat_date=?
 LEFT JOIN channel_pending_quota pp ON pp.channel_id=c.id AND pp.merchant_id=0
 LEFT JOIN channel_daily_quota md ON md.channel_id=c.id AND md.merchant_id=a.merchant_id AND md.stat_date=?
 LEFT JOIN channel_pending_quota mp ON mp.channel_id=c.id AND mp.merchant_id=a.merchant_id
 WHERE i.group_id=? AND c.status=1 AND c.payment_method_id=? AND JSON_CONTAINS_PATH(c.plugin_config,'one','$.cipher')`, r.MerchantID, day, day, gid, methodID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	excluded := map[uint64]bool{}
	for _, id := range r.Exclude {
		excluded[id] = true
	}
	type candidate struct {
		c      routing.Candidate
		p, m   tradelimit.Config
		pu, mu tradelimit.Usage
	}
	list := []candidate{}
	for rows.Next() {
		var x candidate
		var p, m []byte
		if e = rows.Scan(&x.c.ChannelID, &x.c.Weight, &x.c.SortOrder, &x.c.ConfigVersion, &x.c.PluginCode, &p, &m, &x.pu.SuccessAmount, &x.pu.PendingAmount, &x.mu.SuccessAmount, &x.mu.PendingAmount); e != nil {
			return nil, e
		}
		if excluded[x.c.ChannelID] {
			continue
		}
		plugin, ok := pluginByCode(x.c.PluginCode)
		if !ok || !plugin.Implemented {
			continue
		}
		if e = json.Unmarshal(p, &x.p); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(m, &x.m); e != nil {
			return nil, e
		}
		x.c.FeeBP = fee
		list = append(list, x)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	candidates := []routing.Candidate{}
	rejected := []map[string]any{}
	for _, x := range list {
		for _, scope := range []struct {
			m uint64
			c tradelimit.Config
			u *tradelimit.Usage
		}{{0, x.p, &x.pu}, {r.MerchantID, x.m, &x.mu}} {
			rule, e := scope.c.ActiveRule(now)
			if e != nil {
				return nil, e
			}
			if rule.Enabled {
				q := "SELECT COUNT(*) FROM channel_quota_reservation WHERE channel_id=? AND reserved_at>DATE_SUB(?, INTERVAL ? MINUTE) AND reserved_at<=?"
				args := []any{x.c.ChannelID, nowTime.Time, rule.WindowMinutes, nowTime.Time}
				if scope.m != 0 {
					q += " AND merchant_id=?"
					args = append(args, scope.m)
				}
				if e = tx.QueryRowContext(ctx, q, args...).Scan(&scope.u.WindowCount); e != nil {
					return nil, e
				}
			}
		}
		if check := tradelimit.CheckBoth(x.p, x.m, x.pu, x.mu, r.Amount, now); check == nil {
			candidates = append(candidates, x.c)
		} else if preview {
			rejected = append(rejected, map[string]any{"channel_id": x.c.ChannelID, "reason": check.Error()})
		}
	}
	if preview {
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].SortOrder != candidates[j].SortOrder {
				return candidates[i].SortOrder < candidates[j].SortOrder
			}
			return candidates[i].ChannelID < candidates[j].ChannelID
		})
		var total int64
		for _, c := range candidates {
			total += int64(c.Weight)
		}
		eligible := []map[string]any{}
		for _, c := range candidates {
			if strategy == "FIXED" && c.ChannelID != uint64(fixed.Int64) {
				rejected = append(rejected, map[string]any{"channel_id": c.ChannelID, "reason": "not fixed channel"})
				continue
			}
			var probability *float64
			if strategy == "WEIGHTED_RANDOM" && total > 0 {
				p := float64(c.Weight) / float64(total)
				probability = &p
			}
			eligible = append(eligible, map[string]any{"channel_id": c.ChannelID, "weight": c.Weight, "sort_order": c.SortOrder, "probability": probability})
		}
		return map[string]any{"group_id": gid, "strategy": strategy, "evaluated_at": now, "eligible": eligible, "rejected": rejected}, nil
	}
	var last uint64
	if strategy == "ROUND_ROBIN" {
		if _, e = tx.ExecContext(ctx, "INSERT IGNORE INTO channel_route_cursor(group_id,last_channel_id) VALUES(?,0)", gid); e != nil {
			return nil, e
		}
		if e = tx.QueryRowContext(ctx, "SELECT last_channel_id FROM channel_route_cursor WHERE group_id=? FOR UPDATE", gid).Scan(&last); e != nil {
			return nil, e
		}
	}
	c, e := routing.Ordered(strategy, uint64(fixed.Int64), last, candidates)
	if e == routing.ErrNoChannel {
		return nil, no
	}
	if e != nil {
		return nil, e
	}
	if strategy == "ROUND_ROBIN" {
		if _, e = tx.ExecContext(ctx, "UPDATE channel_route_cursor SET last_channel_id=? WHERE group_id=?", c.ChannelID, gid); e != nil {
			return nil, e
		}
	}
	return c, tx.Commit()
}
