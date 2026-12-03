-- Operational SLA alerting, evidence scan state and idempotent journal linkage.
USE mpay_ledger;

ALTER TABLE ledger_reconciliation_case_evidence
 ADD COLUMN scan_status ENUM('PENDING','CLEAN','INFECTED','ERROR') NOT NULL DEFAULT 'PENDING' AFTER uploaded_by,
 ADD COLUMN scanned_at DATETIME(6) NULL AFTER scan_status,
 ADD COLUMN retention_until DATETIME(6) NULL AFTER scanned_at;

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
 status ENUM('PENDING','DELIVERED','DEAD') NOT NULL DEFAULT 'PENDING',
 attempts INT UNSIGNED NOT NULL DEFAULT 0,
 available_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 delivered_at DATETIME(6) NULL,
 last_error VARCHAR(512) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_recon_alert_delivery(status,available_at,id),
 KEY idx_recon_alert_case(case_no,alert_level),
 CONSTRAINT fk_recon_alert_case FOREIGN KEY(case_no) REFERENCES ledger_reconciliation_case(case_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE ledger_adjustment_request
 DROP INDEX uk_adjustment_source_reversal,
 DROP COLUMN reversal_source_journal_no,
 ADD COLUMN reversal_source_journal_no VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN adjustment_type='JOURNAL_REVERSAL' AND status<>'CANCELLED' THEN source_journal_no ELSE NULL END) STORED,
 ADD UNIQUE KEY uk_adjustment_source_reversal(reversal_source_journal_no),
 ADD COLUMN posted_journal_no VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN journal_no<>'' THEN journal_no ELSE NULL END) STORED,
 ADD UNIQUE KEY uk_adjustment_posted_journal(posted_journal_no);
