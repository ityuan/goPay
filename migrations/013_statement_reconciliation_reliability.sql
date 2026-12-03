-- Idempotent statement ingestion and complete payment/refund reconciliation.
USE mpay_ledger;

SET @has_batch_request_hash := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_batch' AND column_name='request_hash'
);
SET @ddl := IF(@has_batch_request_hash=0,
 'ALTER TABLE ledger_settlement_batch ADD COLUMN request_hash BINARY(32) NULL AFTER state',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_batch_total_lines := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_batch' AND column_name='total_lines'
);
SET @ddl := IF(@has_batch_total_lines=0,
 'ALTER TABLE ledger_settlement_batch ADD COLUMN total_lines INT UNSIGNED NOT NULL DEFAULT 0 AFTER matched_amount',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_batch_matched_lines := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_batch' AND column_name='matched_lines'
);
SET @ddl := IF(@has_batch_matched_lines=0,
 'ALTER TABLE ledger_settlement_batch ADD COLUMN matched_lines INT UNSIGNED NOT NULL DEFAULT 0 AFTER total_lines',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_batch_payment_amount := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_batch' AND column_name='payment_amount'
);
SET @ddl := IF(@has_batch_payment_amount=0,
 'ALTER TABLE ledger_settlement_batch ADD COLUMN payment_amount BIGINT NOT NULL DEFAULT 0 AFTER total_lines',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_batch_refund_amount := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_batch' AND column_name='refund_amount'
);
SET @ddl := IF(@has_batch_refund_amount=0,
 'ALTER TABLE ledger_settlement_batch ADD COLUMN refund_amount BIGINT NOT NULL DEFAULT 0 AFTER payment_amount',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_line_type := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND column_name='transaction_type'
);
SET @ddl := IF(@has_line_type=0,
 'ALTER TABLE ledger_settlement_line ADD COLUMN transaction_type ENUM(''PAYMENT'',''REFUND'') NOT NULL DEFAULT ''PAYMENT'' AFTER batch_no',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_line_refund_no := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND column_name='provider_refund_no'
);
SET @ddl := IF(@has_line_refund_no=0,
 'ALTER TABLE ledger_settlement_line ADD COLUMN provider_refund_no VARCHAR(128) NOT NULL DEFAULT '''' AFTER provider_trade_no',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_line_no := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND column_name='line_no'
);
SET @ddl := IF(@has_line_no=0,
 'ALTER TABLE ledger_settlement_line ADD COLUMN line_no INT UNSIGNED NOT NULL DEFAULT 0 AFTER transaction_type',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

-- Add the replacement batch_no-leading index before dropping the old
-- unique key: MySQL may be using the old key to support the batch foreign key.
SET @has_statement_external_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND index_name='idx_settlement_external_ref'
);
SET @ddl := IF(@has_statement_external_idx=0,
 'ALTER TABLE ledger_settlement_line ADD KEY idx_settlement_external_ref(batch_no,transaction_type,provider_trade_no,provider_refund_no)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_old_statement_trade_key := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND index_name='uk_statement_trade'
);
SET @ddl := IF(@has_old_statement_trade_key>0,
 'ALTER TABLE ledger_settlement_line DROP INDEX uk_statement_trade',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_statement_line_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_settlement_line' AND index_name='idx_settlement_line_no'
);
SET @ddl := IF(@has_statement_line_idx=0,
 'ALTER TABLE ledger_settlement_line ADD KEY idx_settlement_line_no(batch_no,line_no)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_run_channel_id := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_run' AND column_name='channel_id'
);
SET @ddl := IF(@has_run_channel_id=0,
 'ALTER TABLE ledger_reconciliation_run ADD COLUMN channel_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER source',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_run_request_hash := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_run' AND column_name='request_hash'
);
SET @ddl := IF(@has_run_request_hash=0,
 'ALTER TABLE ledger_reconciliation_run ADD COLUMN request_hash BINARY(32) NULL AFTER state',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_item_event_type := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_item' AND column_name='event_type'
);
SET @ddl := IF(@has_item_event_type=0,
 'ALTER TABLE ledger_reconciliation_item ADD COLUMN event_type VARCHAR(32) NOT NULL DEFAULT ''PAYMENT'' AFTER external_ref',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_item_currency := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_item' AND column_name='currency'
);
SET @ddl := IF(@has_item_currency=0,
 'ALTER TABLE ledger_reconciliation_item ADD COLUMN currency CHAR(3) NOT NULL DEFAULT ''CNY'' AFTER actual_amount',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_journal_statement_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND index_name='idx_journal_channel_event_date'
);
SET @ddl := IF(@has_journal_statement_idx=0,
 'ALTER TABLE ledger_journal ADD KEY idx_journal_channel_event_date(channel_id,event_type,occurred_at)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_journal_provider_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND index_name='idx_journal_provider_event_channel'
);
SET @ddl := IF(@has_journal_provider_idx=0,
 'ALTER TABLE ledger_journal ADD KEY idx_journal_provider_event_channel(provider_trade_no,event_type,channel_id)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_refund_provider_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_refund' AND index_name='idx_ledger_refund_provider_channel'
);
SET @ddl := IF(@has_refund_provider_idx=0,
 'ALTER TABLE ledger_refund ADD KEY idx_ledger_refund_provider_channel(provider_refund_no,channel_id,status)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
