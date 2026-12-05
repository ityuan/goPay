package payment

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

func (g Gateway) callback(w http.ResponseWriter, r *http.Request) {
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
	if e != nil {
		write(w, 400, nil, "invalid callback")
		return
	}
	h := http.Header{}
	for _, k := range []string{"Content-Type", "Wechatpay-Serial", "Wechatpay-Timestamp", "Wechatpay-Nonce", "Wechatpay-Signature"} {
		if v := r.Header.Values(k); len(v) > 0 {
			h[k] = v
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var out map[string]string
	if e = g.Trade.Call(ctx, "provider.callback", map[string]any{"pay_no": strings.TrimPrefix(r.URL.Path, "/callback/v1/"), "headers": h, "body": body}, &out); e != nil {
		write(w, 400, nil, "callback not accepted")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if out["plugin"] == "alipay_api" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("success"))
		return
	}
	if out["plugin"] == "wechat_api" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	write(w, 400, nil, "callback not accepted")
}
