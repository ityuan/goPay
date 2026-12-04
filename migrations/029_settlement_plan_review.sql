USE mpay_ledger;

-- A single immutable operator decision per policy snapshot. PREPARING is
-- recoverable: retries reuse the same payout batch and idempotency key.
CREATE TABLE IF NOT EXISTS ledger_merchant_settlement_plan_action (
 merchant_id BIGINT UNSIGNED NOT NULL,
 policy_version BIGINT UNSIGNED NOT NULL,
 due_at DATETIME(6) NOT NULL,
 decision ENUM('PREPARE','REJECT') NOT NULL,
 request_key VARCHAR(128) NOT NULL,
 actor_id VARCHAR(128) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 batch_no VARCHAR(64) NULL,
 idempotency_key VARCHAR(128) NULL,
 amount_minor BIGINT NOT NULL,
 state ENUM('PREPARING','PREPARED','REJECTED','REVIEW_REQUIRED') NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 PRIMARY KEY(merchant_id,policy_version,due_at),
 UNIQUE KEY uk_settlement_plan_action_request(request_key),
 UNIQUE KEY uk_settlement_plan_action_batch(batch_no),
 UNIQUE KEY uk_settlement_plan_action_idempotency(idempotency_key),
 KEY idx_settlement_plan_action_state(state,updated_at),
 CONSTRAINT fk_settlement_plan_action_snapshot
  FOREIGN KEY(merchant_id,policy_version,due_at)
  REFERENCES ledger_merchant_settlement_plan(merchant_id,policy_version,due_at),
 CHECK(amount_minor>=0)
);
