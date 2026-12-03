USE mpay_trade;

-- Retain the last transient delivery error for operations, and quarantine
-- malformed/unsupported events so they cannot block the pending outbox queue.
CREATE TABLE IF NOT EXISTS outbox_retry_detail (
 event_id VARCHAR(64) NOT NULL PRIMARY KEY,
 last_error VARCHAR(512) NOT NULL,
 last_attempt_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(event_id) REFERENCES outbox_event(event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS outbox_dead_letter (
 event_id VARCHAR(64) NOT NULL PRIMARY KEY,
 event_type VARCHAR(64) NOT NULL,
 error_code VARCHAR(64) NOT NULL,
 error_message VARCHAR(512) NOT NULL,
 attempts INT UNSIGNED NOT NULL DEFAULT 0,
 failed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_outbox_dead_letter_failed(failed_at),
 FOREIGN KEY(event_id) REFERENCES outbox_event(event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
