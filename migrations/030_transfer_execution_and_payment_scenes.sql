-- Transfer beneficiary protection, provider execution snapshots and mobile payment scenes.
USE mpay_trade;

CREATE TABLE IF NOT EXISTS trade_transfer_beneficiary (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 merchant_id BIGINT UNSIGNED NOT NULL,
 request_hash BINARY(32) NOT NULL,
 beneficiary_ref VARCHAR(128) NOT NULL,
 channel_id BIGINT UNSIGNED NOT NULL,
 provider_code ENUM('alipay','wechat') NOT NULL,
 account_type VARCHAR(32) NOT NULL,
 account_mask VARCHAR(128) NOT NULL,
 account_cipher TEXT NOT NULL,
 account_name_mask VARCHAR(64) NOT NULL DEFAULT '',
 account_name_cipher TEXT NOT NULL DEFAULT '',
 status ENUM('ACTIVE','REVOKED') NOT NULL DEFAULT 'ACTIVE',
 verification_status ENUM('UNVERIFIED','PENDING','VERIFIED') NOT NULL DEFAULT 'UNVERIFIED',
 version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_transfer_beneficiary_ref(merchant_id,beneficiary_ref),
 KEY idx_transfer_beneficiary_channel(channel_id,status),
 CHECK(merchant_id>0 AND channel_id>0)
);

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='beneficiary_id');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN beneficiary_id BIGINT UNSIGNED NULL AFTER beneficiary_ref','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='beneficiary_version');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN beneficiary_version BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER beneficiary_id','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='channel_id');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN channel_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER beneficiary_version','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='account_type');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN account_type VARCHAR(32) NOT NULL DEFAULT '''' AFTER provider_code','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='account_mask');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN account_mask VARCHAR(128) NOT NULL DEFAULT '''' AFTER account_type','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='account_name_mask');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN account_name_mask VARCHAR(64) NOT NULL DEFAULT '''' AFTER account_mask','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='provider_code');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN provider_code VARCHAR(16) NOT NULL DEFAULT '''' AFTER channel_id','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='payout_batch_no');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN payout_batch_no VARCHAR(64) NULL AFTER provider_code','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='provider_ref');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN provider_ref VARCHAR(128) NOT NULL DEFAULT '''' AFTER payout_batch_no','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='provider_state');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN provider_state VARCHAR(32) NOT NULL DEFAULT '''' AFTER provider_ref','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='provider_package');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN provider_package TEXT NULL AFTER provider_state','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='verification_status');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN verification_status ENUM(''UNVERIFIED'',''PENDING'',''VERIFIED'') NOT NULL DEFAULT ''UNVERIFIED'' AFTER provider_package','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='last_error');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN last_error VARCHAR(500) NOT NULL DEFAULT '''' AFTER verification_status','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='next_at');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN next_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) AFTER last_error','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='attempts');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN attempts INT UNSIGNED NOT NULL DEFAULT 0 AFTER next_at','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND column_name='lease_token');
SET @ddl := IF(@has_col=0,'ALTER TABLE trade_transfer_request ADD COLUMN lease_token VARCHAR(64) NOT NULL DEFAULT '''' AFTER attempts','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

ALTER TABLE trade_transfer_request
 MODIFY state ENUM('REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','UNKNOWN','SUCCESS','FAILED','REJECTED','CANCELLED') NOT NULL DEFAULT 'REQUESTED';
SET @has_idx := (SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_trade' AND table_name='trade_transfer_request' AND index_name='idx_transfer_worker');
SET @ddl := IF(@has_idx=0,'ALTER TABLE trade_transfer_request ADD KEY idx_transfer_worker(state,next_at,transfer_no)','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

SET @has_fk := (SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema='mpay_trade' AND table_name='trade_transfer_request' AND constraint_name='fk_transfer_beneficiary');
SET @ddl := IF(@has_fk=0,'ALTER TABLE trade_transfer_request ADD CONSTRAINT fk_transfer_beneficiary FOREIGN KEY(beneficiary_id) REFERENCES trade_transfer_beneficiary(id)','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

-- Mobile payment presentation data is part of the immutable business-order request.
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='biz_order_request' AND column_name='payment_scene');
SET @ddl := IF(@has_col=0,'ALTER TABLE biz_order_request ADD COLUMN payment_scene ENUM(''NATIVE'',''APP'',''H5'',''JSAPI'') NOT NULL DEFAULT ''NATIVE'' AFTER payment_method','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='biz_order_request' AND column_name='payer_openid');
SET @ddl := IF(@has_col=0,'ALTER TABLE biz_order_request ADD COLUMN payer_openid VARCHAR(128) NOT NULL DEFAULT '''' AFTER payment_scene','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_trade' AND table_name='biz_order_request' AND column_name='client_ip');
SET @ddl := IF(@has_col=0,'ALTER TABLE biz_order_request ADD COLUMN client_ip VARCHAR(45) NOT NULL DEFAULT '''' AFTER payer_openid','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

USE mpay_channel;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_channel' AND table_name='channel_payment_execution' AND column_name='payment_scene');
SET @ddl := IF(@has_col=0,'ALTER TABLE channel_payment_execution ADD COLUMN payment_scene VARCHAR(16) NOT NULL DEFAULT ''NATIVE'' AFTER subject','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_channel' AND table_name='channel_payment_execution' AND column_name='payer_openid');
SET @ddl := IF(@has_col=0,'ALTER TABLE channel_payment_execution ADD COLUMN payer_openid VARCHAR(128) NOT NULL DEFAULT '''' AFTER payment_scene','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_channel' AND table_name='channel_payment_execution' AND column_name='client_ip');
SET @ddl := IF(@has_col=0,'ALTER TABLE channel_payment_execution ADD COLUMN client_ip VARCHAR(45) NOT NULL DEFAULT '''' AFTER payer_openid','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_col := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_channel' AND table_name='channel_payment_execution' AND column_name='return_url');
SET @ddl := IF(@has_col=0,'ALTER TABLE channel_payment_execution ADD COLUMN return_url VARCHAR(2048) NOT NULL DEFAULT '''' AFTER client_ip','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

CREATE TABLE IF NOT EXISTS channel_transfer_execution (
 transfer_no VARCHAR(64) PRIMARY KEY,
 request_hash BINARY(32) NOT NULL,
 channel_id BIGINT UNSIGNED NOT NULL,
 merchant_id BIGINT UNSIGNED NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 plugin_code VARCHAR(64) NOT NULL,
 config_version BIGINT UNSIGNED NOT NULL,
 config_cipher TEXT NOT NULL,
 beneficiary_cipher TEXT NOT NULL,
 account_type VARCHAR(32) NOT NULL,
 reason VARCHAR(256) NOT NULL,
 callback_url VARCHAR(2048) NOT NULL DEFAULT '',
 dispatch_started TINYINT NOT NULL DEFAULT 0,
 provider_ref VARCHAR(128) NOT NULL DEFAULT '',
 provider_state VARCHAR(32) NOT NULL DEFAULT '',
 provider_package TEXT NULL,
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 CHECK(amount>0 AND merchant_id>0 AND channel_id>0)
);

USE mpay_channel;

USE mpay_system;
INSERT IGNORE INTO sys_config(config_key,group_code,config_value) VALUES ('transfer.enabled','payment',CAST('false' AS JSON));
