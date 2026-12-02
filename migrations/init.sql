-- Initial development schema, MySQL 8.0.46. Do not run as a production migration.
CREATE DATABASE IF NOT EXISTS mpay_system CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS mpay_merchant CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS mpay_channel CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS mpay_trade CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS mpay_ledger CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE mpay_system;
CREATE TABLE IF NOT EXISTS sys_config (
 config_key VARCHAR(128) PRIMARY KEY, group_code VARCHAR(64) NOT NULL,
 config_value JSON NOT NULL, version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3)
);
INSERT IGNORE INTO sys_config(config_key,group_code,config_value) VALUES
 ('site.name','base',JSON_QUOTE('GoPay')),
 ('business.timezone','base',JSON_QUOTE('Asia/Shanghai')),
 ('payment.enabled','payment',CAST('false' AS JSON)),
 ('payment.expire_seconds','payment',CAST('900' AS JSON)),
 ('transfer.enabled','payment',CAST('false' AS JSON)),
 ('notify.retry_seconds','notify',JSON_ARRAY(10,30,60,300,1800,7200));
USE mpay_merchant;
CREATE TABLE IF NOT EXISTS merchant (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, merchant_code VARCHAR(64) NOT NULL UNIQUE,
 name VARCHAR(128) NOT NULL, status TINYINT NOT NULL DEFAULT 0,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
);
USE mpay_channel;
CREATE TABLE IF NOT EXISTS payment_method (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, code VARCHAR(64) NOT NULL UNIQUE,
 name VARCHAR(128) NOT NULL, status TINYINT NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS payment_plugin (
 code VARCHAR(64) PRIMARY KEY, name VARCHAR(128) NOT NULL, version VARCHAR(32) NOT NULL,
 capabilities JSON NOT NULL, config_schema JSON NOT NULL
);
CREATE TABLE IF NOT EXISTS payment_channel (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, channel_code VARCHAR(64) NOT NULL UNIQUE,
 channel_name VARCHAR(128) NOT NULL, payment_method_id BIGINT UNSIGNED NOT NULL,
 plugin_code VARCHAR(64) NOT NULL, plugin_config JSON NOT NULL,
 trade_limit JSON NOT NULL, status TINYINT NOT NULL DEFAULT 0,
 config_version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
);
CREATE TABLE IF NOT EXISTS merchant_payment_channel (
 merchant_id BIGINT UNSIGNED NOT NULL, channel_id BIGINT UNSIGNED NOT NULL,
 trade_limit JSON NOT NULL, status TINYINT NOT NULL DEFAULT 0,
 config_version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 PRIMARY KEY(merchant_id,channel_id)
);
CREATE TABLE IF NOT EXISTS channel_group (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, name VARCHAR(128) NOT NULL,
 payment_method_id BIGINT UNSIGNED NOT NULL,
 strategy ENUM('FIXED','ROUND_ROBIN','WEIGHTED_RANDOM') NOT NULL,
 fixed_channel_id BIGINT UNSIGNED NULL, status TINYINT NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS channel_group_item (
 group_id BIGINT UNSIGNED NOT NULL, channel_id BIGINT UNSIGNED NOT NULL,
 weight INT UNSIGNED NOT NULL DEFAULT 1, sort_order INT NOT NULL DEFAULT 0,
 PRIMARY KEY(group_id,channel_id), CHECK(weight>0)
);
CREATE TABLE IF NOT EXISTS merchant_payment_config (
 merchant_id BIGINT UNSIGNED NOT NULL, payment_method_id BIGINT UNSIGNED NOT NULL,
 channel_group_id BIGINT UNSIGNED NOT NULL, fee_bp INT UNSIGNED NOT NULL,
 status TINYINT NOT NULL DEFAULT 0,
 PRIMARY KEY(merchant_id,payment_method_id), CHECK(fee_bp<=10000)
);
CREATE TABLE IF NOT EXISTS channel_daily_quota (
 channel_id BIGINT UNSIGNED NOT NULL, merchant_id BIGINT UNSIGNED NOT NULL,
 stat_date DATE NOT NULL, success_amount BIGINT NOT NULL DEFAULT 0,
 success_count BIGINT NOT NULL DEFAULT 0, order_count BIGINT NOT NULL DEFAULT 0,
 PRIMARY KEY(channel_id,merchant_id,stat_date),
 CHECK(success_amount>=0 AND success_count>=0 AND order_count>=0)
);
CREATE TABLE IF NOT EXISTS channel_pending_quota (
 channel_id BIGINT UNSIGNED NOT NULL, merchant_id BIGINT UNSIGNED NOT NULL,
 pending_amount BIGINT NOT NULL DEFAULT 0, pending_count BIGINT NOT NULL DEFAULT 0,
 PRIMARY KEY(channel_id,merchant_id), CHECK(pending_amount>=0 AND pending_count>=0)
);
CREATE TABLE IF NOT EXISTS channel_quota_reservation (
 pay_no VARCHAR(64) PRIMARY KEY, merchant_id BIGINT UNSIGNED NOT NULL,
 channel_id BIGINT UNSIGNED NOT NULL, amount BIGINT NOT NULL,
 stat_date DATE NOT NULL, status ENUM('RESERVED','CONFIRMED','RELEASED') NOT NULL,
 reserved_at DATETIME(6) NOT NULL, paid_at DATETIME(6) NULL,
 confirmed_at DATETIME(6) NULL, released_at DATETIME(6) NULL,
 KEY idx_platform_window(channel_id,reserved_at),
 KEY idx_merchant_window(channel_id,merchant_id,reserved_at),
 CHECK(amount>0 AND merchant_id>0)
);
USE mpay_trade;
CREATE TABLE IF NOT EXISTS biz_order (
 biz_no VARCHAR(64) PRIMARY KEY, merchant_id BIGINT UNSIGNED NOT NULL,
 merchant_order_no VARCHAR(128) NOT NULL, amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL DEFAULT 'CNY', status VARCHAR(24) NOT NULL DEFAULT 'CREATED',
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 UNIQUE KEY uk_merchant_order(merchant_id,merchant_order_no), CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS pay_order (
 pay_no VARCHAR(64) PRIMARY KEY, biz_no VARCHAR(64) NOT NULL, attempt_no INT UNSIGNED NOT NULL,
 merchant_id BIGINT UNSIGNED NOT NULL, channel_id BIGINT UNSIGNED NOT NULL,
 amount BIGINT NOT NULL, currency CHAR(3) NOT NULL, fee_bp INT UNSIGNED NOT NULL,
 config_version BIGINT UNSIGNED NOT NULL, status VARCHAR(24) NOT NULL DEFAULT 'CREATED',
 channel_trade_no VARCHAR(128) NULL, created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 UNIQUE KEY uk_attempt(biz_no,attempt_no), UNIQUE KEY uk_upstream_trade(channel_id,channel_trade_no),
 CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS outbox_event (
 event_id VARCHAR(64) PRIMARY KEY, event_type VARCHAR(64) NOT NULL, payload JSON NOT NULL,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3), published_at DATETIME(3) NULL
);
