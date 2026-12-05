package channel

import (
	"context"
	"database/sql"
	"net/url"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) connectionTest(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		ChannelID uint64 `json:"channel_id"`
		PayNo     string `json:"pay_no"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.ChannelID == 0 || !execNo.MatchString(q.PayNo) {
		return nil, rpcwire.Bad("saved channel and existing payment attempt required")
	}
	var version, attemptVersion uint64
	var plugin string
	if e := s.DB.QueryRowContext(ctx, "SELECT config_version,plugin_code FROM payment_channel WHERE id=?", q.ChannelID).Scan(&version, &plugin); e != nil {
		return nil, notFound(e, "channel")
	}
	if e := s.DB.QueryRowContext(ctx, "SELECT config_version FROM channel_payment_execution WHERE pay_no=? AND channel_id=? AND pay_started=1", q.PayNo, q.ChannelID).Scan(&attemptVersion); e == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "no previously dispatched attempt on this channel")
	} else if e != nil {
		return nil, e
	}
	if version != attemptVersion {
		return nil, status.Error(codes.FailedPrecondition, "attempt configuration version differs from current channel")
	}
	v, e := s.loadExecution(ctx, q.PayNo)
	if e != nil {
		return nil, e
	}
	if v.Plugin != plugin || v.ChannelID != q.ChannelID {
		return nil, status.Error(codes.FailedPrecondition, "snapshot mismatch")
	}
	a, e := s.adapter(v)
	if e != nil {
		return map[string]any{"outcome": "CONFIG_INVALID", "channel_id": q.ChannelID, "config_version": version}, nil
	}
	started := time.Now()
	call, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	result, e := a.QueryOrder(call, v.Order)
	out := map[string]any{"outcome": "UNCONFIRMED", "channel_id": q.ChannelID, "config_version": version, "duration_ms": time.Since(started).Milliseconds(), "checked_at": time.Now().UTC(), "scope": "SAVED_EXECUTION_SNAPSHOT"}
	if e == nil {
		out["outcome"] = "VERIFIED_RESPONSE"
		out["provider_status"] = result.Status
	}
	return out, nil
}

func validCallbackBase(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && len(raw) <= 1800
}

func connectionExecutionReady(pluginImplemented, paymentEnabled, channelEnabled, callbackConfigured bool) bool {
	return pluginImplemented && paymentEnabled && channelEnabled && callbackConfigured
}

// connectionPreflight validates the saved encrypted configuration locally.
// It deliberately performs no HTTP request and never creates a payment attempt.
func (s Service) connectionPreflight(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		ChannelID uint64 `json:"channel_id"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if q.ChannelID == 0 {
		return nil, rpcwire.Bad("channel required")
	}
	var channelCode, plugin, method, cipher string
	var version uint64
	var channelStatus int
	e := s.DB.QueryRowContext(ctx, `SELECT c.channel_code,c.plugin_code,c.config_version,pm.code,c.status,
 COALESCE(JSON_UNQUOTE(JSON_EXTRACT(c.plugin_config,'$.cipher')),'')
 FROM payment_channel c JOIN payment_method pm ON pm.id=c.payment_method_id WHERE c.id=?`, q.ChannelID).Scan(&channelCode, &plugin, &version, &method, &channelStatus, &cipher)
	if e != nil {
		return nil, notFound(e, "channel")
	}
	p, ok := pluginByCode(plugin)
	if !ok {
		return map[string]any{"outcome": "PLUGIN_UNKNOWN", "config_valid": false, "network_request_performed": false, "scope": "LOCAL_CONFIGURATION_ONLY", "channel_id": q.ChannelID}, nil
	}
	paymentEnabled, callbackBase, e := s.paymentSettings(ctx)
	if e != nil {
		return nil, e
	}
	callbackOK := validCallbackBase(callbackBase)
	trustKeys := map[string]trustKeySnapshot{}
	providerCode := "wechat"
	if plugin == "alipay_api" {
		providerCode = "alipay"
	}
	rows, e := s.DB.QueryContext(ctx, `SELECT key_id,public_key_pem,valid_from,valid_until
 FROM channel_provider_trust_key WHERE channel_id=? AND provider_code=? AND status=1
 AND valid_from<=UTC_TIMESTAMP(6) AND (valid_until IS NULL OR valid_until>UTC_TIMESTAMP(6))`, q.ChannelID, providerCode)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var id, pemValue string
		var k trustKeySnapshot
		if e = rows.Scan(&id, &pemValue, &k.ValidFrom, &k.ValidUntil); e != nil {
			rows.Close()
			return nil, e
		}
		k.PEM = pemValue
		trustKeys[id] = k
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return nil, e
	}
	rows.Close()
	snapshot := executionSnapshot{ChannelID: q.ChannelID, Code: channelCode, Plugin: plugin, Cipher: cipher, Callback: callbackBase + "/callback/v1/preflight", TrustKeys: trustKeys}
	_, adapterErr := s.adapter(snapshot)
	configValid := adapterErr == nil && cipher != "" && version > 0 && method == p.Method
	ready := connectionExecutionReady(p.Implemented, paymentEnabled, channelStatus == 1, callbackOK)
	reasons := []string{}
	if !configValid {
		reasons = append(reasons, "PLUGIN_CONFIGURATION_INVALID")
	}
	if !p.Implemented {
		reasons = append(reasons, "PLUGIN_EXECUTION_NOT_IMPLEMENTED")
	}
	if !paymentEnabled {
		reasons = append(reasons, "PAYMENT_FEATURE_DISABLED")
	}
	if channelStatus != 1 {
		reasons = append(reasons, "CHANNEL_DISABLED")
	}
	if !callbackOK {
		reasons = append(reasons, "HTTPS_CALLBACK_BASE_MISSING_OR_INVALID")
	}
	outcome := "CONFIG_VALIDATED"
	if !configValid {
		outcome = "CONFIG_INVALID"
	} else if !ready {
		outcome = "CONFIG_VALIDATED_EXECUTION_DISABLED"
	}
	return map[string]any{
		"outcome": outcome, "config_valid": configValid, "can_execute": configValid && ready,
		"channel_id": q.ChannelID, "channel_code": channelCode, "plugin_code": plugin, "payment_method": method,
		"config_version": version, "channel_enabled": channelStatus == 1, "plugin_implemented": p.Implemented,
		"payment_enabled": paymentEnabled, "callback_configured": callbackOK, "provider_trust_key_count": len(trustKeys),
		"network_request_performed": false, "payment_attempt_created": false, "gate_reasons": reasons,
		"checked_at": time.Now().UTC(), "scope": "LOCAL_CONFIGURATION_ONLY",
	}, nil
}
