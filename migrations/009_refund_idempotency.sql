-- Reserve merchant refund idempotency keys and merchant refund numbers
-- independently from the refund row so concurrent requests serialize before
-- checking the original payment's remaining refundable amount.
USE mpay_trade;
CREATE TABLE IF NOT EXISTS refund_idempotency (
 merchant_id BIGINT UNSIGNED NOT NULL,
 idempotency_key VARCHAR(128) NOT NULL,
 merchant_refund_no VARCHAR(128) NOT NULL,
 request_hash BINARY(32) NOT NULL,
 refund_no VARCHAR(64) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(merchant_id,idempotency_key),
 UNIQUE KEY uk_refund_idem_merchant_no(merchant_id,merchant_refund_no),
 UNIQUE KEY uk_refund_idem_refund_no(refund_no)
);
INSERT IGNORE INTO refund_idempotency(merchant_id,idempotency_key,merchant_refund_no,request_hash,refund_no)
 SELECT merchant_id,idempotency_key,merchant_refund_no,request_hash,refund_no
 FROM refund_order;
