-- LOCAL DEVELOPMENT ONLY. Known weak credentials; never execute in production.
-- Run manually after all migrations. Not part of init.sql or the migration runner.
-- Creates admin only on a completely uninstalled, empty administrator database.
-- Existing administrators, passwords, sessions and MFA are never modified.
USE mpay_system;
START TRANSACTION;
SET @gopay_dev_installed = NULL;
SELECT installed INTO @gopay_dev_installed
  FROM sys_install WHERE id = 1 FOR UPDATE;

INSERT INTO sys_admin (username, password_hash, is_root, status)
SELECT 'admin',
       'argon2id-v1$UP7MBDGTiOew7uNQySe8Cg$9Uze8K8ugBcOWkpsa2ol0-QO5O3e0khbGDFZ7PCG7OY',
       1, 1
FROM DUAL
WHERE @gopay_dev_installed = 0
  AND NOT EXISTS (SELECT 1 FROM sys_admin);

SET @gopay_dev_admin_created = ROW_COUNT();
UPDATE sys_install SET installed = 1
WHERE id = 1 AND installed = 0 AND @gopay_dev_admin_created = 1;
COMMIT;

SELECT IF(@gopay_dev_admin_created = 1,
          'Local development administrator created',
          'Skipped: database already installed or administrator exists') AS result;
