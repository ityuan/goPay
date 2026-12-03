USE mpay_merchant;
CREATE TABLE IF NOT EXISTS merchant_portal_user (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 merchant_id BIGINT UNSIGNED NOT NULL,
 username VARCHAR(64) NOT NULL,
 password_hash VARCHAR(255) NOT NULL,
 role ENUM('OWNER','READER') NOT NULL,
 status TINYINT NOT NULL DEFAULT 1,
 failed_count INT NOT NULL DEFAULT 0,
 locked_until DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY uk_portal_user(merchant_id,username),
 FOREIGN KEY(merchant_id) REFERENCES merchant(id)
);
CREATE TABLE IF NOT EXISTS merchant_portal_session (
 token_hash BINARY(32) PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 KEY idx_portal_session(user_id,expires_at),
 FOREIGN KEY(user_id) REFERENCES merchant_portal_user(id)
);
CREATE TABLE IF NOT EXISTS merchant_credential_policy (
 credential_id BIGINT UNSIGNED PRIMARY KEY,
 name VARCHAR(64) NOT NULL,
 expires_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(credential_id) REFERENCES merchant_api_credential(id)
);
