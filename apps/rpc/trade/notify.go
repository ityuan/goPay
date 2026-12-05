package trade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/ityuan/goPay/pkg/payment/notification"
)

func (rt *Runtime) workNotify(ctx context.Context) error {
	cfg, e := rt.configs(ctx)
	if e != nil {
		return e
	}
	var delays []int
	if e = json.Unmarshal(cfg["notify.retry_seconds"], &delays); e != nil || len(delays) == 0 || len(delays) > 12 {
		return errors.New("invalid notification retry schedule")
	}
	for _, d := range delays {
		if d < 1 || d > 86400 {
			return errors.New("invalid notification retry interval")
		}
	}
	tx, e := rt.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var id, dest string
	var mid uint64
	var raw []byte
	var attempts int
	e = tx.QueryRowContext(ctx, "SELECT event_id,merchant_id,notify_url,payload,attempts FROM merchant_notify_delivery WHERE state='PENDING' AND next_at<=UTC_TIMESTAMP(6) ORDER BY next_at,event_id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&id, &mid, &dest, &raw, &attempts)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	var signed struct {
		APIKey    string `json:"api_key"`
		Timestamp string `json:"timestamp"`
		Nonce     string `json:"nonce"`
		Signature string `json:"signature"`
	}
	var code int
	var ok bool
	started := time.Now()
	resultCode := "SIGN_FAILED"
	call, cancel := context.WithTimeout(ctx, 12*time.Second)
	if e = rt.Merchant.Call(call, "notify.sign", map[string]any{"merchant_id": mid, "event_id": id, "url": dest, "body": raw}, &signed); e == nil {
		h := http.Header{}
		h.Set("X-Api-Key", signed.APIKey)
		h.Set("X-Timestamp", signed.Timestamp)
		h.Set("X-Nonce", signed.Nonce)
		h.Set("X-Signature", signed.Signature)
		h.Set("X-Event-Id", id)
		h.Set("Idempotency-Key", id)
		code, ok, e = notification.Send(call, dest, h, raw)
		resultCode = "ACK_REJECTED"
		if e != nil {
			resultCode = "TRANSPORT_FAILED"
		} else if ok {
			resultCode = "ACK_SUCCESS"
		}
	}
	cancel()
	state := "PENDING"
	delay := 0
	if ok {
		state = "SUCCESS"
	} else if attempts >= len(delays) {
		state = "EXHAUSTED"
	} else {
		delay = delays[attempts]
	}
	if _, x := tx.ExecContext(ctx, "UPDATE merchant_notify_delivery SET state=?,attempts=attempts+1,next_at=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)),last_http_status=? WHERE event_id=?", state, delay, code, id); x != nil {
		return x
	}
	host := ""
	if u, x := notification.Parse(dest); x == nil {
		host = u.Hostname()
		if len(host) > 255 {
			host = ""
		}
	}
	if _, x := tx.ExecContext(ctx, "INSERT INTO merchant_notify_attempt(event_id,attempt_no,destination_host,body_sha256,body_size,http_status,result_code,resulting_state,duration_ms) VALUES(?,?,?,?,?,?,?,?,?)", id, attempts+1, host, auditHash(raw), len(raw), code, resultCode, state, time.Since(started).Milliseconds()); x != nil {
		return x
	}
	if x := tx.Commit(); x != nil {
		return x
	}
	return e
}
