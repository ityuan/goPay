package channel

import (
	"context"
	"encoding/json"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) cashierMethods(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		MerchantID uint64 `json:"merchant_id"`
		Amount     int64  `json:"amount"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.MerchantID == 0 || q.Amount <= 0 {
		return nil, rpcwire.Bad("invalid cashier methods query")
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT pm.code,pm.name,mc.channel_group_id FROM merchant_payment_config mc JOIN payment_method pm ON pm.id=mc.payment_method_id WHERE mc.merchant_id=? AND mc.status=1 AND pm.status=1 AND pm.code IN ('alipay','wechat') ORDER BY pm.code", q.MerchantID)
	if e != nil {
		return nil, e
	}
	type item struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Scene   string `json:"scene"`
		GroupID uint64 `json:"-"`
	}
	all := []item{}
	for rows.Next() {
		var v item
		if e = rows.Scan(&v.Code, &v.Name, &v.GroupID); e != nil {
			rows.Close()
			return nil, e
		}
		all = append(all, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []item{}
	for _, v := range all {
		body, e := json.Marshal(map[string]any{"merchant_id": q.MerchantID, "payment_method": v.Code, "amount": q.Amount, "group_id": v.GroupID})
		if e != nil {
			return nil, e
		}
		result, e := s.previewRoute(ctx, body)
		if status.Code(e) == codes.FailedPrecondition {
			continue
		}
		if e != nil {
			return nil, e
		}
		data, ok := result.(map[string]any)
		if !ok {
			continue
		}
		eligible, ok := data["eligible"].([]map[string]any)
		if !ok || len(eligible) == 0 {
			continue
		}
		scenes := []string{"NATIVE", "APP", "H5"}
		if v.Code == "wechat" {
			scenes = append(scenes, "JSAPI")
		}
		for _, scene := range scenes {
			out = append(out, item{Code: v.Code, Name: v.Name, Scene: scene})
		}
	}
	return out, nil
}
