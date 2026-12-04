USE mpay_ledger;
CREATE TABLE IF NOT EXISTS ledger_payout_hold_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 batch_no VARCHAR(64) NOT NULL,
 event_type ENUM('RESERVED','CONSUMED','RELEASED') NOT NULL,
 amount BIGINT NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_hold_event(batch_no,event_type),
 FOREIGN KEY(batch_no) REFERENCES ledger_merchant_payout_batch(batch_no),
 CHECK(amount>0)
);
