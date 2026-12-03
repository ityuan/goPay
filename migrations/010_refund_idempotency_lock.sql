-- A single merchant-scoped mutex serializes refund idempotency checks and
-- reservations. This avoids deadlocks caused by acquiring the idempotency
-- table's primary and secondary unique-index locks in different orders.
USE mpay_trade;
CREATE TABLE IF NOT EXISTS refund_idempotency_lock (
 merchant_id BIGINT UNSIGNED NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 PRIMARY KEY(merchant_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
