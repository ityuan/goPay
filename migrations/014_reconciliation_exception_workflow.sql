-- Reconciliation exception cases, immutable audit events and maker-checker approvals.
USE mpay_ledger;

SET @has_recon_item_run_id_idx := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_item'
   AND index_name='uk_recon_item_run_id'
);
SET @ddl := IF(@has_recon_item_run_id_idx=0,
 'ALTER TABLE ledger_reconciliation_item ADD UNIQUE KEY uk_recon_item_run_id(run_no,id)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

CREATE TABLE IF NOT EXISTS ledger_reconciliation_case (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 case_no VARCHAR(64) NOT NULL UNIQUE,
 run_no VARCHAR(64) NOT NULL,
 reconciliation_item_id BIGINT UNSIGNED NOT NULL,
 channel_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 statement_date DATE NOT NULL,
 event_type VARCHAR(32) NOT NULL,
 external_ref VARCHAR(128) NOT NULL,
 pay_no VARCHAR(64) NOT NULL DEFAULT '',
 expected_amount BIGINT NOT NULL,
 actual_amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 source_state VARCHAR(32) NOT NULL,
 status VARCHAR(24) NOT NULL DEFAULT 'OPEN',
 assignee_id VARCHAR(128) NOT NULL DEFAULT '',
 resolution_type VARCHAR(48) NOT NULL DEFAULT '',
 resolution_note VARCHAR(1024) NOT NULL DEFAULT '',
 version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 resolved_at DATETIME(6) NULL,
 UNIQUE KEY uk_recon_case_source(run_no,reconciliation_item_id),
 KEY idx_recon_case_queue(status,channel_id,statement_date,created_at),
 KEY idx_recon_case_assignee(assignee_id,status,updated_at),
 CONSTRAINT fk_recon_case_item FOREIGN KEY(run_no,reconciliation_item_id) REFERENCES ledger_reconciliation_item(run_no,id),
 CHECK(expected_amount>=0 AND actual_amount>=0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_reconciliation_case_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 case_no VARCHAR(64) NOT NULL,
 action VARCHAR(48) NOT NULL,
 from_status VARCHAR(24) NOT NULL DEFAULT '',
 to_status VARCHAR(24) NOT NULL DEFAULT '',
 actor_id VARCHAR(128) NOT NULL,
 reason VARCHAR(1024) NOT NULL DEFAULT '',
 request_key VARCHAR(128) NOT NULL,
 case_version BIGINT UNSIGNED NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_recon_case_event_request(case_no,request_key),
 KEY idx_recon_case_event_history(case_no,id),
 CONSTRAINT fk_recon_case_event_case FOREIGN KEY(case_no) REFERENCES ledger_reconciliation_case(case_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_reconciliation_case_approval (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 case_no VARCHAR(64) NOT NULL,
 case_version BIGINT UNSIGNED NOT NULL,
 submitted_by VARCHAR(128) NOT NULL,
 decided_by VARCHAR(128) NOT NULL DEFAULT '',
 decision VARCHAR(16) NOT NULL DEFAULT 'PENDING',
 submission_note VARCHAR(1024) NOT NULL DEFAULT '',
 decision_note VARCHAR(1024) NOT NULL DEFAULT '',
 submitted_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 decided_at DATETIME(6) NULL,
 UNIQUE KEY uk_recon_case_approval_version(case_no,case_version),
 KEY idx_recon_case_approval_queue(decision,submitted_at),
 CONSTRAINT fk_recon_case_approval_case FOREIGN KEY(case_no) REFERENCES ledger_reconciliation_case(case_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_reconciliation_case_evidence (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 case_no VARCHAR(64) NOT NULL,
 object_key VARCHAR(512) NOT NULL,
 original_filename VARCHAR(255) NOT NULL,
 mime_type VARCHAR(128) NOT NULL,
 byte_size BIGINT UNSIGNED NOT NULL,
 sha256 BINARY(32) NOT NULL,
 uploaded_by VARCHAR(128) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_recon_case_evidence_hash(case_no,sha256),
 KEY idx_recon_case_evidence_created(case_no,created_at),
 CONSTRAINT fk_recon_case_evidence_case FOREIGN KEY(case_no) REFERENCES ledger_reconciliation_case(case_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
