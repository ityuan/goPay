USE mpay_trade;
CREATE TABLE IF NOT EXISTS trade_transfer_request (
 transfer_no VARCHAR(64) PRIMARY KEY,
 merchant_id BIGINT UNSIGNED NOT NULL,
 merchant_transfer_no VARCHAR(128) NOT NULL,
 request_hash BINARY(32) NOT NULL,
 beneficiary_ref VARCHAR(128) NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 requester VARCHAR(128) NOT NULL,
 state ENUM('REQUESTED','REVIEWED_WAITING_EXECUTOR','REJECTED','CANCELLED') NOT NULL DEFAULT 'REQUESTED',
 version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_merchant_transfer(merchant_id,merchant_transfer_no),
 KEY idx_transfer_state(state,created_at),
 CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS trade_transfer_event (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 transfer_no VARCHAR(64) NOT NULL,
 request_key VARCHAR(128) NOT NULL,
 actor_id VARCHAR(128) NOT NULL,
 action VARCHAR(32) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 resulting_state VARCHAR(32) NOT NULL,
 resulting_version BIGINT UNSIGNED NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_transfer_action(transfer_no,request_key),
 FOREIGN KEY(transfer_no) REFERENCES trade_transfer_request(transfer_no)
);
