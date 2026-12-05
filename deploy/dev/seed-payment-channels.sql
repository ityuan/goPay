-- Development channel drafts for the compiled official payment plugins.
-- Run seed-payment-methods.sql first. Configure credentials through Admin.
-- Repeated runs preserve existing configuration, limits, names and status.
USE mpay_channel;
START TRANSACTION;
INSERT INTO payment_channel
  (channel_code, channel_name, payment_method_id, plugin_code,
   plugin_config, trade_limit, status)
SELECT 'alipay_default', '支付宝官方默认通道', id, 'alipay_api',
       JSON_OBJECT(), JSON_OBJECT(), 0
FROM payment_method WHERE code = 'alipay'
ON DUPLICATE KEY UPDATE channel_code = payment_channel.channel_code;

INSERT INTO payment_channel
  (channel_code, channel_name, payment_method_id, plugin_code,
   plugin_config, trade_limit, status)
SELECT 'wechat_default', '微信支付官方默认通道', id, 'wechat_api',
       JSON_OBJECT(), JSON_OBJECT(), 0
FROM payment_method WHERE code = 'wechat'
ON DUPLICATE KEY UPDATE channel_code = payment_channel.channel_code;
COMMIT;

SELECT c.id, c.channel_code, c.channel_name, m.code AS payment_method,
       c.plugin_code, c.status,
       JSON_CONTAINS_PATH(c.plugin_config, 'one', '$.cipher') AS configured
FROM payment_channel c
JOIN payment_method m ON m.id = c.payment_method_id
WHERE c.channel_code IN ('alipay_default', 'wechat_default')
ORDER BY c.channel_code;
