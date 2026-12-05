-- Read-only dashboard aggregation indexes. Resumable; no financial records are rewritten.
SET @has_index=(SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_trade' AND table_name='pay_attempt_runtime' AND index_name='idx_dashboard_paid');
SET @ddl=IF(@has_index=0,'ALTER TABLE mpay_trade.pay_attempt_runtime ADD INDEX idx_dashboard_paid(paid_at,pay_no)','SELECT 1');
PREPARE stmt FROM @ddl; EXECUTE stmt; DEALLOCATE PREPARE stmt;
SET @has_index=(SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_trade' AND table_name='pay_order' AND index_name='idx_dashboard_attempts');
SET @ddl=IF(@has_index=0,'ALTER TABLE mpay_trade.pay_order ADD INDEX idx_dashboard_attempts(created_at,channel_id,merchant_id,status)','SELECT 1');
PREPARE stmt FROM @ddl; EXECUTE stmt; DEALLOCATE PREPARE stmt;
SET @has_index=(SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_trade' AND table_name='biz_order' AND index_name='idx_dashboard_created');
SET @ddl=IF(@has_index=0,'ALTER TABLE mpay_trade.biz_order ADD INDEX idx_dashboard_created(created_at,merchant_id,status)','SELECT 1');
PREPARE stmt FROM @ddl; EXECUTE stmt; DEALLOCATE PREPARE stmt;
SET @has_index=(SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_trade' AND table_name='refund_order' AND index_name='idx_dashboard_refunded');
SET @ddl=IF(@has_index=0,'ALTER TABLE mpay_trade.refund_order ADD INDEX idx_dashboard_refunded(status,success_at,merchant_id,channel_id)','SELECT 1');
PREPARE stmt FROM @ddl; EXECUTE stmt; DEALLOCATE PREPARE stmt;
SET @has_index=(SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema='mpay_ledger' AND table_name='ledger_journal' AND index_name='idx_dashboard_events');
SET @ddl=IF(@has_index=0,'ALTER TABLE mpay_ledger.ledger_journal ADD INDEX idx_dashboard_events(event_type,occurred_at,merchant_id,channel_id)','SELECT 1');
PREPARE stmt FROM @ddl; EXECUTE stmt; DEALLOCATE PREPARE stmt;
