-- Payment admission is controlled by channel, merchant authorization and limits.
-- Remove the obsolete global payment switch; preserve transfer.enabled.
USE mpay_system;
DELETE FROM sys_config WHERE config_key = 'payment.enabled';
