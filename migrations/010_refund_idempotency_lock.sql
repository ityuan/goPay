-- Business-key locks serialize only conflicting refund requests. The
-- composite primary key has no secondary unique indexes, so concurrent
-- inserts cannot form the previous idempotency-table lock cycle.
USE mpay_trade;
CREATE TABLE IF NOT EXISTS refund_idempotency_lock (
 merchant_id BIGINT UNSIGNED NOT NULL,
 lock_key VARCHAR(260) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(merchant_id,lock_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
