package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/trade"
)

type CashierClaims struct {
	MerchantID uint64 `json:"merchant_id"`
	OrderNo    string `json:"order_no"`
	Expiry     int64  `json:"exp"`
}

var b64 = base64.RawURLEncoding

func mac(key []byte, body string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("gopay-cashier-v1." + body))
	return h.Sum(nil)
}

func IssueCashier(key []byte, mid uint64, no string, expiry time.Time) (string, error) {
	if len(key) != 32 || mid == 0 || no == "" || len(no) > 64 {
		return "", errors.New("invalid cashier claim")
	}
	raw, e := json.Marshal(CashierClaims{MerchantID: mid, OrderNo: no, Expiry: expiry.Unix()})
	if e != nil {
		return "", e
	}
	b := b64.EncodeToString(raw)
	return b + "." + b64.EncodeToString(mac(key, b)), nil
}

func VerifyCashier(key []byte, token string, now time.Time) (CashierClaims, error) {
	var c CashierClaims
	deny := errors.New("invalid cashier token")
	if len(key) != 32 || len(token) > 1024 {
		return c, deny
	}
	b, s, ok := strings.Cut(token, ".")
	if !ok {
		return c, deny
	}
	sig, e := b64.DecodeString(s)
	if e != nil || !hmac.Equal(sig, mac(key, b)) {
		return c, deny
	}
	raw, e := b64.DecodeString(b)
	if e != nil || json.Unmarshal(raw, &c) != nil || c.MerchantID == 0 || c.OrderNo == "" || len(c.OrderNo) > 64 || c.Expiry <= now.Unix() {
		return CashierClaims{}, deny
	}
	return c, nil
}

func (g Gateway) cashier(w http.ResponseWriter, r *http.Request) {
	tok, ok := strings.CutPrefix(header(r, "Authorization"), "Cashier ")
	if !ok {
		write(w, 401, nil, "invalid cashier token")
		return
	}
	c, e := VerifyCashier(g.CashierKey, tok, time.Now())
	if e != nil {
		write(w, 401, nil, "cashier link expired")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var v trade.PaymentView
	if e = g.Trade.Call(ctx, "open.query", map[string]any{"merchant_id": c.MerchantID, "order_no": c.OrderNo}, &v); e != nil {
		fail(w, e)
		return
	}
	write(w, 200, v, "success")
}
