package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/ityuan/goPay/pkg/bootstrap"
)

var (
	deliveredCount   atomic.Uint64
	failedCount      atomic.Uint64
	scanFailureCount atomic.Uint64
)

func signature(secret string, body []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func scan(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `UPDATE ledger_reconciliation_alert_outbox SET status='DEAD',last_error='case resolved or version changed before delivery' WHERE status='PENDING' AND EXISTS(SELECT 1 FROM ledger_reconciliation_case c WHERE c.case_no=ledger_reconciliation_alert_outbox.case_no AND (c.status='RESOLVED' OR c.version<>CAST(JSON_UNQUOTE(JSON_EXTRACT(ledger_reconciliation_alert_outbox.payload,'$.version')) AS UNSIGNED)))`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE ledger_reconciliation_alert_outbox SET status='PENDING',locked_until=NULL WHERE status='SENDING' AND locked_until<UTC_TIMESTAMP(6)`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO ledger_reconciliation_alert_outbox(alert_key,case_no,alert_level,payload)
 SELECT CONCAT(c.case_no,':',c.version,':SLA_WARNING'),c.case_no,'SLA_WARNING',
 JSON_OBJECT('type','reconciliation.sla.warning','case_no',c.case_no,'status',c.status,'assignee_id',c.assignee_id,'age_minutes',TIMESTAMPDIFF(MINUTE,c.updated_at,UTC_TIMESTAMP(6)),'version',c.version)
 FROM ledger_reconciliation_case c JOIN ledger_reconciliation_sla_policy p ON p.id=1 AND p.enabled=1
 WHERE c.status<>'RESOLVED' AND c.updated_at<UTC_TIMESTAMP(6)-INTERVAL p.first_alert_minutes MINUTE`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT IGNORE INTO ledger_reconciliation_alert_outbox(alert_key,case_no,alert_level,payload)
 SELECT CONCAT(c.case_no,':',c.version,':SLA_ESCALATION'),c.case_no,'SLA_ESCALATION',
 JSON_OBJECT('type','reconciliation.sla.escalation','case_no',c.case_no,'status',c.status,'assignee_id',c.assignee_id,'age_minutes',TIMESTAMPDIFF(MINUTE,c.updated_at,UTC_TIMESTAMP(6)),'version',c.version)
 FROM ledger_reconciliation_case c JOIN ledger_reconciliation_sla_policy p ON p.id=1 AND p.enabled=1
 WHERE c.status<>'RESOLVED' AND c.updated_at<UTC_TIMESTAMP(6)-INTERVAL p.escalation_minutes MINUTE`)
	return err
}

func deliver(ctx context.Context, db *sql.DB, client *http.Client, url, secret string) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id uint64
	var key string
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT id,alert_key,payload FROM ledger_reconciliation_alert_outbox
 WHERE status='PENDING' AND available_at<=UTC_TIMESTAMP(6) ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &key, &payload)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE ledger_reconciliation_alert_outbox SET status='SENDING',locked_until=UTC_TIMESTAMP(6)+INTERVAL 1 MINUTE,attempts=attempts+1 WHERE id=? AND status='PENDING'", id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	if secret != "" {
		req.Header.Set("X-GoPay-Signature", "sha256="+signature(secret, payload))
	}
	resp, err := client.Do(req)
	if err == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			err = fmt.Errorf("alert webhook returned HTTP %d", resp.StatusCode)
		}
	}
	if err == nil {
		_, err = db.ExecContext(ctx, "UPDATE ledger_reconciliation_alert_outbox SET status='DELIVERED',delivered_at=UTC_TIMESTAMP(6),last_error='' WHERE id=? AND status='SENDING'", id)
		if err == nil {
			deliveredCount.Add(1)
		}
		return err
	}
	failedCount.Add(1)
	msg := err.Error()
	if len(msg) > 512 {
		msg = msg[:512]
	}
	_, updateErr := db.ExecContext(ctx, `UPDATE ledger_reconciliation_alert_outbox SET
 status=IF(attempts>=10,'DEAD','PENDING'),locked_until=NULL,
 available_at=UTC_TIMESTAMP(6)+INTERVAL LEAST(3600,POW(2,LEAST(attempts,10))) SECOND,
 last_error=? WHERE id=? AND status='SENDING'`, msg, id)
	if updateErr != nil {
		return updateErr
	}
	return nil
}

func metricsHandler(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		rows, err := db.QueryContext(ctx, "SELECT status,COUNT(*) FROM ledger_reconciliation_alert_outbox GROUP BY status")
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		if err != nil {
			http.Error(w, "# database query failed\n", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		_, _ = fmt.Fprintln(w, "gopay_sla_alerts_delivered_total", deliveredCount.Load())
		_, _ = fmt.Fprintln(w, "gopay_sla_alerts_failed_total", failedCount.Load())
		_, _ = fmt.Fprintln(w, "gopay_sla_scan_failures_total", scanFailureCount.Load())
		for rows.Next() {
			var state string
			var n int64
			if rows.Scan(&state, &n) == nil {
				_, _ = fmt.Fprintf(w, "gopay_sla_outbox_rows{status=%q} %d\n", state, n)
			}
		}
	})
	return mux
}

func main() {
	interval := time.Duration(60) * time.Second
	if v := os.Getenv("GOPAY_SLA_POLL_SECONDS"); v != "" {
		if n, e := strconv.Atoi(v); e == nil && n >= 10 && n <= 3600 {
			interval = time.Duration(n) * time.Second
		}
	}
	db, err := bootstrap.DB("mpay_ledger")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	metricsAddr := os.Getenv("GOPAY_METRICS_ADDR")
	if metricsAddr == "" {
		metricsAddr = "127.0.0.1:9091"
	}
	metricsServer := &http.Server{Addr: metricsAddr, Handler: metricsHandler(db), ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if e := metricsServer.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Printf("metrics server failed: %v", e)
		}
	}()
	webhook := os.Getenv("GOPAY_ALERT_WEBHOOK_URL")
	secret := os.Getenv("GOPAY_ALERT_WEBHOOK_SECRET")
	client := &http.Client{Timeout: 8 * time.Second}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		if err = scan(ctx, db); err != nil {
			scanFailureCount.Add(1)
			log.Printf("SLA scan failed: %v", err)
		}
		if webhook != "" {
			for i := 0; i < 100; i++ {
				if err = deliver(ctx, db, client, webhook, secret); err != nil {
					log.Printf("alert delivery failed: %v", err)
					break
				}
			}
		}
		cancel()
		<-tick.C
	}
}
