USE mpay_trade;

-- Fence stale refund workers. A new claim replaces the token; only the
-- current lease holder may persist provider, retry, or terminal state.
SET @has_refund_lease_token := (
 SELECT COUNT(*) FROM information_schema.columns
 WHERE table_schema='mpay_trade' AND table_name='refund_order' AND column_name='lease_token'
);
SET @ddl := IF(@has_refund_lease_token=0,
 'ALTER TABLE refund_order ADD COLUMN lease_token VARCHAR(64) NOT NULL DEFAULT '''' AFTER attempts',
 'SELECT 1');
PREPARE migration_stmt FROM @ddl;
EXECUTE migration_stmt;
DEALLOCATE PREPARE migration_stmt;
