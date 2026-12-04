USE mpay_system;
CREATE TABLE IF NOT EXISTS sys_file_catalog (
 file_id VARCHAR(64) PRIMARY KEY,
 object_key VARCHAR(255) NOT NULL UNIQUE,
 filename VARCHAR(255) NOT NULL,
 mime_type VARCHAR(64) NOT NULL,
 byte_size BIGINT UNSIGNED NOT NULL,
 sha256 CHAR(64) NOT NULL,
 actor_id BIGINT UNSIGNED NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 KEY idx_file_created(created_at,file_id)
);
