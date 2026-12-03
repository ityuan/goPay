USE mpay_ledger;
ALTER TABLE ledger_journal
 ADD COLUMN channel_id BIGINT UNSIGNED NOT NULL DEFAULT 0 AFTER pay_no,
 ADD COLUMN provider_trade_no VARCHAR(128) NOT NULL DEFAULT '' AFTER channel_id;
ALTER TABLE ledger_refund
 ADD COLUMN fee_reversed BIGINT NOT NULL DEFAULT 0 AFTER amount;
