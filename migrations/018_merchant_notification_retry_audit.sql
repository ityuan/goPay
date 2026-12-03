-- Auditable manual retry for exhausted merchant notification deliveries.
USE mpay_trade;

CREATE TABLE IF NOT EXISTS merchant_notify_retry_audit (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 event_id VARCHAR(64) NOT NULL,
 actor_id VARCHAR(128) NOT NULL,
 request_key VARCHAR(128) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_notify_retry_request(event_id,request_key),
 KEY idx_notify_retry_history(event_id,created_at),
 CONSTRAINT fk_notify_retry_delivery FOREIGN KEY(event_id) REFERENCES merchant_notify_delivery(event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
