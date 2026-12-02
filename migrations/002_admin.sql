-- Apply once to a fresh or already-initialized development database.
USE mpay_system;
CREATE TABLE IF NOT EXISTS sys_install (
 id TINYINT PRIMARY KEY CHECK(id=1), installed TINYINT NOT NULL DEFAULT 0
);
INSERT IGNORE INTO sys_install(id,installed) VALUES(1,0);
CREATE TABLE IF NOT EXISTS sys_role (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 name VARCHAR(64) NOT NULL UNIQUE, permissions JSON NOT NULL
);
CREATE TABLE IF NOT EXISTS sys_admin (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, username VARCHAR(64) NOT NULL UNIQUE,
 password_hash VARCHAR(255) NOT NULL, role_id BIGINT UNSIGNED NULL,
 is_root TINYINT NOT NULL DEFAULT 0, status TINYINT NOT NULL DEFAULT 1,
 token_version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 failed_count INT NOT NULL DEFAULT 0, locked_until DATETIME(6) NULL,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 FOREIGN KEY(role_id) REFERENCES sys_role(id)
);
CREATE TABLE IF NOT EXISTS sys_session (
 jti VARCHAR(64) PRIMARY KEY, admin_id BIGINT UNSIGNED NOT NULL,
 expires_at DATETIME NOT NULL, KEY idx_session_expiry(expires_at),
 FOREIGN KEY(admin_id) REFERENCES sys_admin(id)
);
INSERT IGNORE INTO sys_config(config_key,group_code,config_value) VALUES
 ('security.session_minutes','security',CAST('120' AS JSON));
USE mpay_merchant;
CREATE TABLE IF NOT EXISTS merchant_api_credential (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, merchant_id BIGINT UNSIGNED NOT NULL,
 api_key VARCHAR(80) NOT NULL UNIQUE, secret_cipher TEXT NOT NULL,
 status TINYINT NOT NULL DEFAULT 1,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 FOREIGN KEY(merchant_id) REFERENCES merchant(id)
);
