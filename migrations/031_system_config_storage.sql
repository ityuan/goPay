-- Remove unused malware scanning metadata and initialize the current storage configuration.
-- No legacy scan-state compatibility. Existing migration checksums remain unchanged.
USE mpay_ledger;
SET @has_scan_status := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_case_evidence' AND column_name='scan_status');
SET @ddl := IF(@has_scan_status=1,'ALTER TABLE ledger_reconciliation_case_evidence DROP COLUMN scan_status','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;
SET @has_scanned_at := (SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='mpay_ledger' AND table_name='ledger_reconciliation_case_evidence' AND column_name='scanned_at');
SET @ddl := IF(@has_scanned_at=1,'ALTER TABLE ledger_reconciliation_case_evidence DROP COLUMN scanned_at','SELECT 1');
PREPARE migration_stmt FROM @ddl; EXECUTE migration_stmt; DEALLOCATE PREPARE migration_stmt;

USE mpay_system;
INSERT IGNORE INTO sys_config(config_key,group_code,config_value) VALUES
('storage.settings','storage',CAST('{"enabled":false,"primary":{"endpoint":"http://127.0.0.1:9000","bucket":"gopay-evidence","region":"us-east-1","access_key":"","secret_key":"","encryption":"AES256","kms_key_id":""},"backup":{"endpoint":"http://127.0.0.1:9000","bucket":"gopay-evidence-backup","region":"us-east-1","access_key":"","secret_key":"","encryption":"AES256","kms_key_id":""},"inherit_credentials":true,"retention_days":2555,"monitor_interval_seconds":300}' AS JSON));
