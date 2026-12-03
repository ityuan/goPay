-- Store the merchant identity on the journal header. A payment whose fee is
-- 100% has no merchant payable entry, so identity must not be inferred from
-- an optional ledger_entry row.
USE mpay_ledger;

-- Make the DDL safe to resume if the migration process is interrupted.
SET @has_merchant_id := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND column_name='merchant_id'
);
SET @ddl := IF(@has_merchant_id=0,
 'ALTER TABLE ledger_journal ADD COLUMN merchant_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER pay_no',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl;
EXECUTE migration_stmt;
DEALLOCATE PREPARE migration_stmt;

SET @has_merchant_index := (
 SELECT COUNT(*) FROM information_schema.statistics
 WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND index_name='idx_ledger_journal_merchant_pay'
);
SET @ddl := IF(@has_merchant_index=0,
 'ALTER TABLE ledger_journal ADD KEY idx_ledger_journal_merchant_pay(merchant_id,pay_no,event_type)',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl;
EXECUTE migration_stmt;
DEALLOCATE PREPARE migration_stmt;

-- Backfill historical payment/refund journals from the authoritative trade
-- attempt record, including payments whose merchant payable was exactly zero.
UPDATE ledger_journal j
JOIN mpay_trade.pay_order p ON p.pay_no=j.pay_no
SET j.merchant_id=p.merchant_id
WHERE j.merchant_id=0 AND j.pay_no<>'';

-- Best-effort backfill for historical journals that contain a merchant
-- liability entry. Journals without one remain 0 and are not guessed.
UPDATE ledger_journal j
JOIN (
 SELECT le.journal_id,MIN(a.merchant_id) AS merchant_id
 FROM ledger_entry le
 JOIN ledger_account a ON a.id=le.account_id
 WHERE a.account_type='LIABILITY' AND a.merchant_id>0
 GROUP BY le.journal_id
 HAVING COUNT(DISTINCT a.merchant_id)=1
) legacy ON legacy.journal_id=j.id
SET j.merchant_id=legacy.merchant_id
WHERE j.merchant_id=0;

-- NULL means that no bank transfer reference has been assigned yet. A
-- UNIQUE index permits multiple NULL values while still preventing reuse of
-- an actual bank reference.
ALTER TABLE ledger_merchant_payout_batch
 MODIFY bank_reference VARCHAR(128) NULL DEFAULT NULL;
UPDATE ledger_merchant_payout_batch SET bank_reference=NULL WHERE bank_reference='';
