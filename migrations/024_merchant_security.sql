USE mpay_merchant;
CREATE TABLE IF NOT EXISTS merchant_portal_mfa (
 user_id BIGINT UNSIGNED PRIMARY KEY,
 secret_cipher VARCHAR(256) NOT NULL,
 enabled TINYINT NOT NULL DEFAULT 0,
 pending_until DATETIME(6) NOT NULL,
 pending_session BINARY(32) NOT NULL,
 last_step BIGINT NOT NULL DEFAULT -1,
 FOREIGN KEY(user_id) REFERENCES merchant_portal_user(id)
);
CREATE TABLE IF NOT EXISTS merchant_portal_recovery (
 user_id BIGINT UNSIGNED NOT NULL,
 code_hash BINARY(32) NOT NULL,
 used_at DATETIME(6) NULL,
 PRIMARY KEY(user_id,code_hash),
 FOREIGN KEY(user_id) REFERENCES merchant_portal_user(id)
);
CREATE TABLE IF NOT EXISTS merchant_portal_scope (
 user_id BIGINT UNSIGNED PRIMARY KEY,
 scopes JSON NOT NULL,
 FOREIGN KEY(user_id) REFERENCES merchant_portal_user(id)
);
CREATE TABLE IF NOT EXISTS merchant_credential_network (
 credential_id BIGINT UNSIGNED PRIMARY KEY,
 prefixes JSON NOT NULL,
 FOREIGN KEY(credential_id) REFERENCES merchant_api_credential(id)
);
