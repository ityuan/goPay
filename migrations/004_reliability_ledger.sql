-- Reliability, safe pre-dispatch reroute and double-entry ledger foundation.
USE mpay_trade;
ALTER TABLE pay_attempt_runtime
 ADD COLUMN reservation_rejected TINYINT NOT NULL DEFAULT 0,
 ADD COLUMN reservation_reject_code VARCHAR(64) NOT NULL DEFAULT '';
USE mpay_channel;
CREATE TABLE IF NOT EXISTS channel_provider_trust_key (
 channel_id BIGINT UNSIGNED NOT NULL,
 provider_code VARCHAR(32) NOT NULL,
 key_id VARCHAR(128) NOT NULL,
 public_key_pem TEXT NOT NULL,
 valid_from DATETIME(6) NOT NULL,
 valid_until DATETIME(6) NULL,
 status TINYINT NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(channel_id,provider_code,key_id),
 KEY idx_provider_trust_active(channel_id,provider_code,status,valid_from,valid_until)
);
CREATE TABLE IF NOT EXISTS channel_payment_trust_snapshot (
 pay_no VARCHAR(64) NOT NULL,
 provider_code VARCHAR(32) NOT NULL,
 key_id VARCHAR(128) NOT NULL,
 public_key_pem TEXT NOT NULL,
 valid_from DATETIME(6) NOT NULL,
 valid_until DATETIME(6) NULL,
 PRIMARY KEY(pay_no,provider_code,key_id),
 FOREIGN KEY(pay_no) REFERENCES channel_payment_execution(pay_no)
);
USE mpay_ledger;
CREATE TABLE IF NOT EXISTS ledger_account (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 account_key VARCHAR(160) NOT NULL UNIQUE,
 account_type ENUM('ASSET','LIABILITY','EQUITY','REVENUE','EXPENSE') NOT NULL,
 currency CHAR(3) NOT NULL,
 merchant_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 channel_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 debit_total BIGINT NOT NULL DEFAULT 0,
 credit_total BIGINT NOT NULL DEFAULT 0,
 status TINYINT NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CHECK(debit_total>=0 AND credit_total>=0)
);
CREATE TABLE IF NOT EXISTS ledger_journal (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 journal_no VARCHAR(64) NOT NULL UNIQUE,
 idempotency_key VARCHAR(128) NOT NULL UNIQUE,
 event_type VARCHAR(48) NOT NULL,
 biz_no VARCHAR(64) NOT NULL,
 pay_no VARCHAR(64) NOT NULL DEFAULT '',
 currency CHAR(3) NOT NULL,
 amount BIGINT NOT NULL,
 fee_amount BIGINT NOT NULL DEFAULT 0,
 state ENUM('POSTED','REVERSED') NOT NULL DEFAULT 'POSTED',
 occurred_at DATETIME(6) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_journal_biz(biz_no,created_at),
 KEY idx_journal_pay(pay_no,created_at),
 CHECK(amount>0 AND fee_amount>=0 AND fee_amount<=amount)
);
CREATE TABLE IF NOT EXISTS ledger_entry (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 journal_id BIGINT UNSIGNED NOT NULL,
 account_id BIGINT UNSIGNED NOT NULL,
 direction ENUM('DEBIT','CREDIT') NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_entry_account(account_id,created_at),
 FOREIGN KEY(journal_id) REFERENCES ledger_journal(id),
 FOREIGN KEY(account_id) REFERENCES ledger_account(id),
 CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS ledger_refund (
 refund_no VARCHAR(64) PRIMARY KEY,
 idempotency_key VARCHAR(128) NOT NULL UNIQUE,
 pay_no VARCHAR(64) NOT NULL,
 biz_no VARCHAR(64) NOT NULL,
 merchant_id BIGINT UNSIGNED NOT NULL,
 channel_id BIGINT UNSIGNED NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 status ENUM('CREATED','PROCESSING','SUCCESS','FAILED','UNKNOWN') NOT NULL,
 provider_refund_no VARCHAR(128) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 KEY idx_refund_pay(pay_no,status),
 CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS ledger_settlement_batch (
 batch_no VARCHAR(64) PRIMARY KEY,
 channel_id BIGINT UNSIGNED NOT NULL,
 currency CHAR(3) NOT NULL,
 statement_date DATE NOT NULL,
 total_amount BIGINT NOT NULL,
 matched_amount BIGINT NOT NULL DEFAULT 0,
 state ENUM('IMPORTED','MATCHED','MISMATCH','SETTLED') NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_settlement_day(channel_id,currency,statement_date)
);
CREATE TABLE IF NOT EXISTS ledger_settlement_line (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 batch_no VARCHAR(64) NOT NULL,
 provider_trade_no VARCHAR(128) NOT NULL,
 pay_no VARCHAR(64) NOT NULL DEFAULT '',
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 state ENUM('MATCHED','MISSING','AMOUNT_MISMATCH','DUPLICATE') NOT NULL,
 raw_hash BINARY(32) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_statement_trade(batch_no,provider_trade_no),
 FOREIGN KEY(batch_no) REFERENCES ledger_settlement_batch(batch_no)
);
CREATE TABLE IF NOT EXISTS ledger_reconciliation_run (
 run_no VARCHAR(64) PRIMARY KEY,
 source VARCHAR(32) NOT NULL,
 statement_date DATE NOT NULL,
 total_lines INT UNSIGNED NOT NULL,
 matched_lines INT UNSIGNED NOT NULL,
 mismatch_lines INT UNSIGNED NOT NULL,
 state ENUM('COMPLETED','MISMATCH') NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
);
CREATE TABLE IF NOT EXISTS ledger_reconciliation_item (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 run_no VARCHAR(64) NOT NULL,
 external_ref VARCHAR(128) NOT NULL,
 pay_no VARCHAR(64) NOT NULL DEFAULT '',
 expected_amount BIGINT NOT NULL,
 actual_amount BIGINT NOT NULL,
 state ENUM('MATCHED','MISSING','AMOUNT_MISMATCH','DUPLICATE') NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_recon_run(run_no,state),
 FOREIGN KEY(run_no) REFERENCES ledger_reconciliation_run(run_no)
);
