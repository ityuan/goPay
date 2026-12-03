USE mpay_merchant;
CREATE TABLE IF NOT EXISTS merchant_api_nonce (
 credential_id BIGINT UNSIGNED NOT NULL,
 nonce_hash BINARY(32) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 PRIMARY KEY(credential_id,nonce_hash), KEY idx_expiry(expires_at)
);
USE mpay_channel;
CREATE TABLE IF NOT EXISTS channel_route_cursor (
 group_id BIGINT UNSIGNED PRIMARY KEY,
 last_channel_id BIGINT UNSIGNED NOT NULL
);
USE mpay_trade;
CREATE TABLE IF NOT EXISTS biz_order_request (
 biz_no VARCHAR(64) PRIMARY KEY,
 merchant_id BIGINT UNSIGNED NOT NULL,
 merchant_order_no VARCHAR(128) NOT NULL,
 request_hash BINARY(32) NOT NULL,
 payment_method VARCHAR(64) NOT NULL,
 subject VARCHAR(128) NOT NULL,
 notify_url VARCHAR(2048) NOT NULL,
 return_url VARCHAR(2048) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 UNIQUE KEY uk_merchant_request(merchant_id,merchant_order_no),
 FOREIGN KEY(biz_no) REFERENCES biz_order(biz_no)
);
CREATE TABLE IF NOT EXISTS open_idempotency (
 merchant_id BIGINT UNSIGNED NOT NULL,
 idem_key VARBINARY(128) NOT NULL,
 request_hash BINARY(32) NOT NULL,
 biz_no VARCHAR(64) NOT NULL,
 PRIMARY KEY(merchant_id,idem_key),
 FOREIGN KEY(biz_no) REFERENCES biz_order(biz_no)
);
CREATE TABLE IF NOT EXISTS pay_attempt_runtime (
 pay_no VARCHAR(64) PRIMARY KEY,
 plugin_code VARCHAR(64) NOT NULL,
 presentation_type VARCHAR(32) NOT NULL DEFAULT '',
 presentation TEXT,
 paid_at DATETIME(6) NULL,
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 FOREIGN KEY(pay_no) REFERENCES pay_order(pay_no)
);
CREATE TABLE IF NOT EXISTS trade_exception (
 event_key VARCHAR(128) PRIMARY KEY,
 pay_no VARCHAR(64) NOT NULL,
 reason VARCHAR(64) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
);
