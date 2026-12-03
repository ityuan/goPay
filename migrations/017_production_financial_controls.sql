-- Production accounting controls, trial-balance snapshots and adjustment audit exports.
USE mpay_ledger;

CREATE TABLE IF NOT EXISTS ledger_adjustment_control_policy (
 id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
 high_value_threshold BIGINT UNSIGNED NOT NULL DEFAULT 100000000,
 high_value_permission VARCHAR(96) NOT NULL DEFAULT 'ledger.adjustment.approve.high_value',
 enabled TINYINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 CHECK(high_value_threshold>0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT INTO ledger_adjustment_control_policy(id) VALUES(1) ON DUPLICATE KEY UPDATE id=VALUES(id);

CREATE TABLE IF NOT EXISTS ledger_adjustment_account_policy (
 account_type ENUM('ASSET','LIABILITY','EQUITY','REVENUE','EXPENSE') NOT NULL PRIMARY KEY,
 required_permission VARCHAR(96) NOT NULL DEFAULT '',
 enabled TINYINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO ledger_adjustment_account_policy(account_type,required_permission) VALUES
 ('ASSET',''),('LIABILITY',''),('EQUITY','ledger.adjustment.account.equity'),
 ('REVENUE','ledger.adjustment.account.revenue'),('EXPENSE','ledger.adjustment.account.expense');

CREATE TABLE IF NOT EXISTS ledger_accounting_period (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 period_key CHAR(7) NOT NULL UNIQUE,
 start_date DATE NOT NULL,
 end_date DATE NOT NULL,
 status ENUM('OPEN','CLOSED') NOT NULL DEFAULT 'OPEN',
 closed_by VARCHAR(128) NOT NULL DEFAULT '',
 closed_at DATETIME(6) NULL,
 reopened_by VARCHAR(128) NOT NULL DEFAULT '',
 reopened_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CHECK(start_date<=end_date),
 KEY idx_accounting_period_dates(status,start_date,end_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO ledger_accounting_period(period_key,start_date,end_date,status)
VALUES(DATE_FORMAT(CURDATE(),'%Y-%m'),DATE_FORMAT(CURDATE(),'%Y-%m-01'),LAST_DAY(CURDATE()),'OPEN');

SET @has_accounting_date := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_adjustment_request' AND column_name='accounting_date');
SET @ddl := IF(@has_accounting_date=0,
 "ALTER TABLE ledger_adjustment_request ADD COLUMN accounting_date DATE NULL AFTER posted_at",
 "SELECT 1");
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

CREATE TABLE IF NOT EXISTS ledger_accounting_period_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 period_key CHAR(7) NOT NULL,
 action ENUM('CLOSED','REOPENED') NOT NULL,
 actor_id VARCHAR(128) NOT NULL,
 reason VARCHAR(1024) NOT NULL,
 request_key VARCHAR(128) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_accounting_period_event(period_key,request_key),
 KEY idx_accounting_period_event_history(period_key,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_trial_balance_snapshot (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 snapshot_date DATE NOT NULL,
 currency CHAR(3) NOT NULL,

 status ENUM('RUNNING','COMPLETED','FAILED') NOT NULL DEFAULT 'RUNNING',
 account_count INT UNSIGNED NOT NULL DEFAULT 0,
 debit_total DECIMAL(30,0) NOT NULL DEFAULT 0,
 credit_total DECIMAL(30,0) NOT NULL DEFAULT 0,
 created_by VARCHAR(128) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 completed_at DATETIME(6) NULL,
 UNIQUE KEY uk_trial_balance_day_currency(snapshot_date,currency),
 KEY idx_trial_balance_date(snapshot_date,status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_trial_balance_snapshot_line (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 snapshot_id BIGINT UNSIGNED NOT NULL,
 account_id BIGINT UNSIGNED NOT NULL,
 account_key VARCHAR(160) NOT NULL,
 account_type VARCHAR(16) NOT NULL,
 currency CHAR(3) NOT NULL,
 debit_total BIGINT NOT NULL,
 credit_total BIGINT NOT NULL,
 net_debit BIGINT NOT NULL,
 net_credit BIGINT NOT NULL,
 UNIQUE KEY uk_trial_balance_snapshot_account(snapshot_id,account_id),
 KEY idx_trial_balance_account(account_id,snapshot_id),
 CONSTRAINT fk_trial_balance_snapshot FOREIGN KEY(snapshot_id) REFERENCES ledger_trial_balance_snapshot(id),
 CONSTRAINT fk_trial_balance_account FOREIGN KEY(account_id) REFERENCES ledger_account(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ledger_financial_control_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 event_type VARCHAR(48) NOT NULL,
 actor_id VARCHAR(128) NOT NULL,
 request_key VARCHAR(128) NOT NULL,
 details JSON NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_financial_control_request(event_type,request_key),
 KEY idx_financial_control_history(event_type,created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
