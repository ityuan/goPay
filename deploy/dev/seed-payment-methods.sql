-- Run after migrations against the intended development database.
-- Matches the compiled plugin Method codes in apps/rpc/channel/plugins.go.
-- Existing names and enabled/disabled states are preserved on repeat runs.
-- Payment scenes (NATIVE/APP/H5/JSAPI) are not payment method codes.
USE mpay_channel;
START TRANSACTION;
INSERT INTO payment_method (code, name, status)
VALUES ('alipay', '支付宝', 1), ('wechat', '微信支付', 1)
ON DUPLICATE KEY UPDATE code = payment_method.code;
COMMIT;

SELECT id, code, name, status
FROM payment_method
WHERE code IN ('alipay', 'wechat')
ORDER BY code;
