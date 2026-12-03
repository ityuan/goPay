# 支付开发与开放 API

当前 main 的支付执行、可信事实、Outbox、Worker、退款及通知链路以 [交易执行与恢复链路](payment-execution.md) 为准。本文保留开放 API、通道适配器和商户联调约束；真实商户支付与退款验收仍留待本地运行时。

## 第四阶段：安全重选与恢复（migration 004）
- 只有通道私有 RPC 明确返回 `codes.Aborted / reservation rejected before hold` 时，才将当前尝试标记为本地拒绝，并排除已拒绝通道创建下一尝试（最多 3 次）。超时、内部错误、RPC 不可达、SQL commit 结果不明、任何 DISPATCHING 之后状态均禁止换通道。
- 过期恢复新增 `exec.recover`：同时检查通道额度预占和执行快照。两者均不存在才证明未预占、未派发，可本地关闭且不发额度释放事件；两者均存在则按 phase 关单/查单；不一致视为数据不变量破坏，进入人工处理。
- migration 004 增加平台验签密钥有效期和每笔订单的可信密钥快照表；增加复式账务、退款、清算与对账表结构。尚未配置任何真实平台密钥，未接通真实沙箱。


## 平台验签密钥轮换
- 通道管理新增 `providerkey.save/list`，支持 Alipay/WeChat 公钥信任记录；key_id 不允许重用不同 PEM，轮换必须使用新 ID。有效期与启停状态均由管理员管理。
- 每次额度预占时，将该通道当前批准且尚未过期的公钥集合复制进 `channel_payment_trust_snapshot`；订单后续使用自己的快照验签，不会因通道编辑覆盖旧密钥。
- 微信按 `Wechatpay-Serial` 选择对应 key，并校验签名时间落在 key 有效期；支付宝响应/回调在已批准的快照公钥集合中做唯一匹配。
- 这只完成信任集合和订单快照的轮换机制，不会自动从微信下载公钥或平台证书，也不会自动更新/轮换商户 API 私钥；自动获取、密钥托管、吊销传播和告警仍待接入。

## 商户联调说明
- 支付宝增加可选的官方沙箱网关 `https://openapi.alipaydev.com/gateway.do`，只有显式沙箱测试字段才可选用。环境变量 `GOPAY_ALIPAY_SANDBOX_APP_ID`、`GOPAY_ALIPAY_SANDBOX_SELLER_ID`、`GOPAY_ALIPAY_SANDBOX_PRIVATE_KEY`、`GOPAY_ALIPAY_SANDBOX_PUBLIC_KEY`、`GOPAY_ALIPAY_SANDBOX_NOTIFY_URL` 配齐后运行 `go test ./pkg/payment/plugins/alipay -run TestAlipaySandboxLifecycle -v`。当前开发容器未提供真实沙箱凭证，因此本轮不会宣称已完成支付宝在线联调。
- 微信官方 Native APIv3 文档使用 `api.mch.weixin.qq.com` 并要求商户 API 证书签名、平台公钥/证书验签；官方文档没有给出可通用使用的 APIv3 Native 沙箱网关。本项目先用签名/回调/密文测试和双公钥轮换测试覆盖协议，再需由商户提供正式测试商户号、AppID、API 证书、APIv3 密钥和可进行小额真实交易的验收授权，才能做端到端验证。


## 退款开发接口
- `POST /open/v1/refunds`：使用原商户 HMAC 认证及 Idempotency-Key，按商户订单号和商户退款单号创建退款申请。
- `GET /open/v1/refunds/{merchant_refund_no}`：查询退款状态。
- 退款创建只允许原支付已可信成功的订单，累计 CREATED/PROCESSING/UNKNOWN/PROVIDER_SUCCESS/SUCCESS 金额不得超过原支付金额。
- Worker 使用同一个 provider refund number 重试；网络结果未知时先查询，不创建新退款号。只有可信上游 SUCCESS 后才向 ledger 过账，随后投递 payment.refunded 商户通知。

- 退款：`POST /open/v1/refunds` 与 `GET /open/v1/refunds/{merchant_refund_no}`，使用商户 HMAC 和幂等键；Worker 先创建、未知结果查原退款号，可信成功后才入账。


## 商户工作台只读 API（当前 main）

所有接口使用商户 API Key 的 HMAC-SHA256 鉴权；服务端从凭证解析 merchant_id，不接受客户端指定 merchant_id。GET 请求签名必须包含规范化 query，重复 query 参数会被拒绝。

- `GET /open/v1/overview`：商户订单、支付和退款汇总。
- `GET /open/v1/orders`：业务订单列表，支持状态、日期、limit 和游标。
- `GET /open/v1/payments`：支付订单列表，支持状态、日期、通道、limit 和游标。
- `GET /open/v1/refunds`：退款列表。
- `GET /open/v1/notifications`：商户通知投递状态列表。
- `GET /open/v1/balance`：商户 Ledger 账户余额。
- `GET /open/v1/journals`：仅查询当前商户的 Journal。
- `GET /open/v1/payouts`：当前商户出款批次状态。

这些 API 为商户工作台提供服务端数据，不包含浏览器商户账号/子账号登录系统；商户门户用户、子账号和 MFA 仍按项目总体清单单独开发。银行实际出款执行不在这些只读接口中。
