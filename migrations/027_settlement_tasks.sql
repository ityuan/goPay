USE mpay_ledger;
CREATE TABLE IF NOT EXISTS ledger_settlement_task (
 batch_no VARCHAR(64) PRIMARY KEY,
 actor_id VARCHAR(128) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 due_at DATETIME(6) NOT NULL,
 state ENUM('QUEUED','RUNNING','RETRY','SETTLED','REVIEW_REQUIRED') NOT NULL DEFAULT 'QUEUED',
 attempts INT UNSIGNED NOT NULL DEFAULT 0,
 next_at DATETIME(6) NOT NULL,
 lease_token VARCHAR(64) NOT NULL DEFAULT '',
 lease_until DATETIME(6) NULL,
 last_result VARCHAR(64) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 KEY idx_task_due(state,next_at),
 FOREIGN KEY(batch_no) REFERENCES ledger_settlement_batch(batch_no)
);
CREATE TABLE IF NOT EXISTS ledger_merchant_settlement_plan (
 merchant_id BIGINT UNSIGNED NOT NULL,
 policy_version BIGINT UNSIGNED NOT NULL,
 due_at DATETIME(6) NOT NULL,
 cycle_days INT UNSIGNED NOT NULL,
 minimum_minor BIGINT NOT NULL,
 payable_minor BIGINT NOT NULL,
 reserved_minor BIGINT NOT NULL,
 suggested_minor BIGINT NOT NULL,
 state ENUM('BELOW_MINIMUM','REVIEW_REQUIRED') NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(merchant_id,policy_version,due_at),
 KEY idx_plan_due(due_at),
 CHECK(cycle_days BETWEEN 1 AND 90)
);
