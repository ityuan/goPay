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

USE mpay_system;
INSERT IGNORE INTO sys_config(config_key,group_code,config_value) VALUES
 ('payment.callback_base','payment',JSON_QUOTE(''));
USE mpay_channel;
CREATE TABLE IF NOT EXISTS channel_payment_execution (
 pay_no VARCHAR(64) PRIMARY KEY,
 channel_id BIGINT UNSIGNED NOT NULL, merchant_id BIGINT UNSIGNED NOT NULL,
 amount BIGINT NOT NULL, currency CHAR(3) NOT NULL,
 channel_code VARCHAR(64) NOT NULL, plugin_code VARCHAR(64) NOT NULL,
 config_version BIGINT UNSIGNED NOT NULL, config_cipher TEXT NOT NULL,
 subject VARCHAR(128) NOT NULL, expires_at DATETIME(6) NOT NULL,
 callback_url VARCHAR(2048) NOT NULL,
 pay_started TINYINT NOT NULL DEFAULT 0,
 FOREIGN KEY(pay_no) REFERENCES channel_quota_reservation(pay_no)
);

USE mpay_trade;
CREATE TABLE IF NOT EXISTS trade_work_schedule (
 biz_no VARCHAR(64) PRIMARY KEY,
 next_at DATETIME(6) NOT NULL,
 KEY idx_due(next_at)
);
CREATE TABLE IF NOT EXISTS outbox_retry (
 event_id VARCHAR(64) PRIMARY KEY,
 next_at DATETIME(6) NOT NULL, attempts INT UNSIGNED NOT NULL DEFAULT 0,
 KEY idx_due(next_at)
);
CREATE TABLE IF NOT EXISTS merchant_notify_delivery (
 event_id VARCHAR(64) PRIMARY KEY,
 merchant_id BIGINT UNSIGNED NOT NULL,
 biz_no VARCHAR(64) NOT NULL,
 notify_url VARCHAR(2048) NOT NULL,
 payload JSON NOT NULL,
 state ENUM('PENDING','SUCCESS','EXHAUSTED') NOT NULL DEFAULT 'PENDING',
 attempts INT UNSIGNED NOT NULL DEFAULT 0,
 next_at DATETIME(6) NOT NULL,
 last_http_status INT NOT NULL DEFAULT 0,
 KEY idx_notify_due(state,next_at)
);
