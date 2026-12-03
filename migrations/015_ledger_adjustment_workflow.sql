-- Draft schema for independently controlled Ledger adjustments and reversals.
-- This migration intentionally does not expose posting RPCs or mutate balances.
USE mpay_ledger;

CREATE TABLE IF NOT EXISTS ledger_adjustment_request (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 adjustment_no VARCHAR(64) NOT NULL UNIQUE,
 request_key VARCHAR(128) NOT NULL UNIQUE,
 adjustment_type ENUM('MANUAL_ADJUSTMENT','JOURNAL_REVERSAL') NOT NULL,
 source_journal_no VARCHAR(64) NOT NULL DEFAULT '',
 case_no VARCHAR(64) NOT NULL DEFAULT '',
 currency CHAR(3) NOT NULL,
 total_amount BIGINT UNSIGNED NOT NULL,
 reason VARCHAR(1024) NOT NULL,
 status ENUM('DRAFT','PENDING_APPROVAL','APPROVED','REJECTED','POSTED','CANCELLED') NOT NULL DEFAULT 'DRAFT',
 maker_id VARCHAR(128) NOT NULL,
 checker_id VARCHAR(128) NOT NULL DEFAULT '',
 journal_no VARCHAR(64) NOT NULL DEFAULT '',
 version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 approved_at DATETIME(6) NULL,
 posted_at DATETIME(6) NULL,
 reversal_source_journal_no VARCHAR(64) GENERATED ALWAYS AS (CASE WHEN adjustment_type='JOURNAL_REVERSAL' THEN source_journal_no ELSE NULL END) STORED,
 UNIQUE KEY uk_adjustment_source_reversal(reversal_source_journal_no),
 KEY idx_adjustment_approval_queue(status,created_at),
 KEY idx_adjustment_case(case_no,status),
 CHECK(total_amount>0),
 CHECK(adjustment_type='MANUAL_ADJUSTMENT' OR source_journal_no<>'')
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_adjustment_line (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 adjustment_no VARCHAR(64) NOT NULL,
 line_no SMALLINT UNSIGNED NOT NULL,
 account_id BIGINT UNSIGNED NOT NULL,
 direction ENUM('DEBIT','CREDIT') NOT NULL,
 amount BIGINT UNSIGNED NOT NULL,
 currency CHAR(3) NOT NULL,
 memo VARCHAR(255) NOT NULL DEFAULT '',
 UNIQUE KEY uk_adjustment_line(adjustment_no,line_no),
 KEY idx_adjustment_line_account(account_id,adjustment_no),
 CONSTRAINT fk_adjustment_line_request FOREIGN KEY(adjustment_no) REFERENCES ledger_adjustment_request(adjustment_no),
 CONSTRAINT fk_adjustment_line_account FOREIGN KEY(account_id) REFERENCES ledger_account(id),
 CHECK(amount>0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_adjustment_approval (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 adjustment_no VARCHAR(64) NOT NULL,
 request_version BIGINT UNSIGNED NOT NULL,
 submitted_by VARCHAR(128) NOT NULL,
 decided_by VARCHAR(128) NOT NULL DEFAULT '',
 decision ENUM('PENDING','APPROVED','REJECTED') NOT NULL DEFAULT 'PENDING',
 submission_note VARCHAR(1024) NOT NULL DEFAULT '',
 decision_note VARCHAR(1024) NOT NULL DEFAULT '',
 submitted_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 decided_at DATETIME(6) NULL,
 UNIQUE KEY uk_adjustment_approval_version(adjustment_no,request_version),
 KEY idx_adjustment_approval_pending(decision,submitted_at),
 CONSTRAINT fk_adjustment_approval_request FOREIGN KEY(adjustment_no) REFERENCES ledger_adjustment_request(adjustment_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_adjustment_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 adjustment_no VARCHAR(64) NOT NULL,
 action VARCHAR(32) NOT NULL,
 from_status VARCHAR(24) NOT NULL DEFAULT '',
 to_status VARCHAR(24) NOT NULL DEFAULT '',
 actor_id VARCHAR(128) NOT NULL,
 reason VARCHAR(1024) NOT NULL DEFAULT '',
 request_key VARCHAR(128) NOT NULL,
 request_version BIGINT UNSIGNED NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_adjustment_event_request(adjustment_no,request_key),
 KEY idx_adjustment_event_history(adjustment_no,id),
 CONSTRAINT fk_adjustment_event_request FOREIGN KEY(adjustment_no) REFERENCES ledger_adjustment_request(adjustment_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
