-- Operational SLA alerting, evidence scan state and idempotent journal linkage.
USE mpay_ledger;

SET @has_scan_status := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_case_evidence' AND column_name='scan_status');
SET @ddl := IF(@has_scan_status=0,
 "ALTER TABLE ledger_reconciliation_case_evidence ADD COLUMN scan_status ENUM('PENDING','CLEAN','INFECTED','ERROR') NOT NULL DEFAULT 'PENDING' AFTER uploaded_by",
 "SELECT 1");
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_scanned_at := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_case_evidence' AND column_name='scanned_at');
SET @ddl := IF(@has_scanned_at=0,
 "ALTER TABLE ledger_reconciliation_case_evidence ADD COLUMN scanned_at DATETIME(6) NULL AFTER scan_status",
 "SELECT 1");
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_retention_until := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_case_evidence' AND column_name='retention_until');
SET @ddl := IF(@has_retention_until=0,
 "ALTER TABLE ledger_reconciliation_case_evidence ADD COLUMN retention_until DATETIME(6) NULL AFTER scanned_at",
 "SELECT 1");
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

CREATE TABLE IF NOT EXISTS ledger_reconciliation_sla_policy (
 id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
 first_alert_minutes INT UNSIGNED NOT NULL DEFAULT 60,
 escalation_minutes INT UNSIGNED NOT NULL DEFAULT 1440,
 enabled TINYINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 CHECK(first_alert_minutes>0),
 CHECK(escalation_minutes>first_alert_minutes)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT INTO ledger_reconciliation_sla_policy(id,first_alert_minutes,escalation_minutes,enabled)
VALUES(1,60,1440,1) ON DUPLICATE KEY UPDATE id=VALUES(id);

CREATE TABLE IF NOT EXISTS ledger_reconciliation_alert_outbox (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 alert_key VARCHAR(160) NOT NULL UNIQUE,
 case_no VARCHAR(64) NOT NULL,
 alert_level ENUM('SLA_WARNING','SLA_ESCALATION') NOT NULL,
 payload JSON NOT NULL,
 status ENUM('PENDING','SENDING','DELIVERED','DEAD') NOT NULL DEFAULT 'PENDING',
 attempts INT UNSIGNED NOT NULL DEFAULT 0,
 available_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 delivered_at DATETIME(6) NULL,
 last_error VARCHAR(512) NOT NULL DEFAULT '',
 locked_until DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_recon_alert_delivery(status,available_at,id),
 KEY idx_recon_alert_case(case_no,alert_level),
 CONSTRAINT fk_recon_alert_case FOREIGN KEY(case_no) REFERENCES ledger_reconciliation_case(case_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

SET @has_posted_journal := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_adjustment_request' AND column_name='posted_journal_no');
SET @ddl := IF(@has_posted_journal=0,
 "ALTER TABLE ledger_adjustment_request DROP INDEX uk_adjustment_source_reversal, DROP COLUMN reversal_source_journal_no, ADD COLUMN reversal_source_journal_no VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN adjustment_type='JOURNAL_REVERSAL' AND status<>'CANCELLED' THEN source_journal_no ELSE NULL END) STORED, ADD UNIQUE KEY uk_adjustment_source_reversal(reversal_source_journal_no), ADD COLUMN posted_journal_no VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN journal_no<>'' THEN journal_no ELSE NULL END) STORED, ADD UNIQUE KEY uk_adjustment_posted_journal(posted_journal_no)",
 "SELECT 1");
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
