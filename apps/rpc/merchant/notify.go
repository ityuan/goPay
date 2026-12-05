package merchant

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/payment/notification"
	"github.com/ityuan/goPay/pkg/payment/openauth"
	"github.com/ityuan/goPay/pkg/payment/signer"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
)

func (s Service) signNotification(ctx context.Context, raw []byte) (any, error) {
	var r struct {
		MerchantID uint64 `json:"merchant_id"`
		EventID    string `json:"event_id"`
		URL        string `json:"url"`
		Body       []byte `json:"body"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	if r.MerchantID == 0 || r.EventID == "" || len(r.EventID) > 64 || len(r.Body) > 65536 {
		return nil, rpcwire.Bad("invalid notification")
	}
	if e := validateNotificationEvent(r.EventID, r.Body); e != nil {
		return nil, e
	}
	u, e := notification.Parse(r.URL)
	if e != nil {
		return nil, e
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	q, e := openauth.CanonicalQuery(u.RawQuery)
	if e != nil {
		return nil, e
	}
	var apiKey, cipher string
	if e = s.DB.QueryRowContext(ctx, "SELECT c.api_key,c.secret_cipher FROM merchant_api_credential c LEFT JOIN merchant_credential_policy p ON p.credential_id=c.id WHERE c.merchant_id=? AND c.status=1 AND (p.expires_at IS NULL OR p.expires_at>UTC_TIMESTAMP(6)) ORDER BY c.id DESC LIMIT 1", r.MerchantID).Scan(&apiKey, &cipher); e != nil {
		return nil, e
	}
	key, e := secret.Open(s.Key, cipher, []byte(apiKey))
	if e != nil {
		return nil, e
	}
	defer clear(key)
	nonce, e := auth.Random(24)
	if e != nil {
		return nil, e
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := signer.Sign(key, signer.Canonical("POST", path, q, ts, nonce, r.Body, r.EventID))
	return map[string]string{"api_key": apiKey, "timestamp": ts, "nonce": nonce, "signature": sig}, nil
}

func validateNotificationEvent(eventID string, body []byte) error {
	var payload struct {
		EventID   string `json:"event_id"`
		EventType string `json:"event_type"`
	}
	if eventID == "" || len(eventID) > 64 {
		return rpcwire.Bad("invalid notification event")
	}
	if e := json.Unmarshal(body, &payload); e != nil || payload.EventID != eventID {
		return rpcwire.Bad("invalid notification event")
	}
	switch payload.EventType {
	case "payment.succeeded", "payment.refunded":
		return nil
	default:
		return rpcwire.Bad("invalid notification event")
	}
}
