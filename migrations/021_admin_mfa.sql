USE mpay_system;
CREATE TABLE IF NOT EXISTS sys_admin_mfa (
 admin_id BIGINT UNSIGNED PRIMARY KEY,
 secret_cipher VARCHAR(256) NOT NULL,
 enabled TINYINT NOT NULL DEFAULT 0,
 pending_until DATETIME(6) NOT NULL,
 pending_version BIGINT UNSIGNED NOT NULL,
 last_step BIGINT NOT NULL DEFAULT -1,
 FOREIGN KEY(admin_id) REFERENCES sys_admin(id)
);
CREATE TABLE IF NOT EXISTS sys_admin_mfa_recovery (
 admin_id BIGINT UNSIGNED NOT NULL,
 code_hash BINARY(32) NOT NULL,
 used_at DATETIME(6) NULL,
 PRIMARY KEY(admin_id,code_hash),
 FOREIGN KEY(admin_id) REFERENCES sys_admin(id)
);
