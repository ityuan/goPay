USE mpay_ledger;
CREATE TABLE IF NOT EXISTS ledger_merchant_payout_batch (
 batch_no VARCHAR(64) PRIMARY KEY,
 idempotency_key VARCHAR(128) NOT NULL,
 merchant_id BIGINT UNSIGNED NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 state ENUM('PREPARED','PAID','FAILED') NOT NULL DEFAULT 'PREPARED',
 bank_reference VARCHAR(128) NOT NULL DEFAULT '',
 last_error VARCHAR(256) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 paid_at DATETIME(6) NULL,
 UNIQUE KEY uk_merchant_payout_idem(merchant_id,idempotency_key),
 UNIQUE KEY uk_merchant_payout_bank_ref(bank_reference),
 KEY idx_merchant_payout_state(merchant_id,state),
 CHECK(amount>0)
);
