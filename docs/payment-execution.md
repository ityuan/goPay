# 交易执行与恢复链路（当前 main 实现）

本文描述当前 main 中已接入 trade RPC 和 Worker 的执行路径。它是代码实现说明，不代表真实支付商户联调或生产启用验收已经完成。

## 服务连接与运行入口

- `cmd/trade-rpc` 创建 `trade.Runtime`，连接 channel RPC、独立 execution RPC、system RPC、merchant RPC 和 ledger RPC。
- `NewRuntime` 将 `Executor.Select`、`SelectExcluding`、`Reserve`、`Pay` 绑定到真实 RPC 客户端。
- trade-rpc 同时启动独立 worker RPC；`cmd/worker` 周期调用 `worker.tick`。
- 管理 RPC 不暴露 quota reserve/confirm/release 或 exec.pay 等内部执行动作。
- channel-rpc 另行监听私有 execution RPC；只有持有独立 execution key 的 trade 服务可调用。

## 支付创建及执行

1. 商户开放 API 先完成 HMAC 身份认证，再创建业务订单和幂等记录。
2. Worker 根据持久化工作计划扫描 CREATED/RESERVED/DISPATCHING/PAYING/UNKNOWN 订单。
3. Executor 按商户支付方式选择路由；通道服务重新核对商户、支付方式、通道组、成员、插件、版本和额度规则。
4. 通过独立 execution RPC 调用 `exec.reserve`。通道服务在事务中锁定通道，复核授权/配置并预占平台与商户两层额度，同时保存执行快照及订单当时有效的平台验签公钥集合。
5. 只有收到明确的“预占前拒绝”才允许排除该通道并安全重选；超时、RPC 不可达、提交结果未知或任何派发后的错误都不允许盲目换通道。
6. Executor 持久化 RESERVED → DISPATCHING 后只调用一次上游创建接口。调用结果未知时进入 UNKNOWN，后续只查原订单，不重新创建支付。
7. 成功创建二维码/收银台凭据后保存 PAYING 状态及展示信息。

## 可信支付事实与状态恢复

- 上游回调由 payment-api 接收后转交 trade RPC；trade 根据当前支付尝试调用独立 execution RPC 的 `exec.callback`。
- 插件负责验签、解密和规范化；trade 的 `RecordFact` 再核对 pay_no、channel_id、amount、currency、上游流水号和支付时间。
- 可信事实、支付订单状态、迟到/重复成功异常记录以及 quota.confirm/release Outbox 在同一个 trade 数据库事务提交。
- Worker 对 DISPATCHING/PAYING/UNKNOWN 订单执行原单查单；到期订单调用 `exec.recover`，同时检查额度预占与执行快照。两者均不存在才可确认未预占、未派发；不一致会拒绝自动恢复。
- 额度确认/释放通过稳定 pay_no 幂等；只有可信成功事实可触发 Ledger 入账和商户成功通知。

## Outbox、Ledger 与通知

- Outbox 消费使用 `FOR UPDATE SKIP LOCKED`、持久化租约和指数退避。
- quota.confirm/release 先调用通道私有执行 RPC，按 pay_no 幂等处理。
- 支付成功事件再调用 Ledger 的 `ledger.post-payment`，使用支付号派生的幂等键防止重复 Journal。
- 商户通知写入 `merchant_notify_delivery`，Worker 使用商户 API 凭证签名，并通过受限 HTTP 客户端投递；通知记录支持查询。
- 达到自动重试上限的通知进入 EXHAUSTED。管理员可使用独立 `trade:notify:retry` 权限、request_key 和原因进行人工重试；Migration 018 记录不可变审计事件。重复 request_key 返回原结果。

## 退款执行

- 退款 Worker 通过租约 token 领取退款，调用独立 execution RPC 的 `exec.refund.create/query`。
- 网络结果未知时只查询原 refund_no，不创建新退款号。
- 可信上游退款成功先持久化 PROVIDER_SUCCESS，再以稳定幂等键调用 Ledger。
- Ledger 入账成功后，退款状态与商户退款通知记录在 trade 事务中完成。

## 安全开关与验收边界

- 已移除全局 `payment.enabled` 开关；支付创建、预占和派发由通道状态、商户授权、路由、额度及插件校验控制。转账仍由 `transfer.enabled` 控制。
- `payment.callback_base` 仅接受 HTTPS、无 userinfo/query/fragment 的受控基础 URL。
- 真实支付宝/微信商户配置、真实支付/退款闭环和银行出款执行仍按项目总体清单留待本地运行时验收。
- 单元测试、MySQL 集成测试和 CI 通过只证明代码路径及测试替身/测试商户环境的行为，不代表真实资金闭环验收。

## 支付有效期配置

`payment.expire_seconds` 是新订单的默认支付有效期和上限（60–86400 秒）。创建订单时实时读取配置：商户未传 `expire_seconds`（或传 0）时使用配置；商户传入有效的较短时长时使用较短值；传入较长时长时使用系统上限。负数、1–59 秒以及大于 86400 秒的请求仍被拒绝。

到期时间在订单首次创建时写入 `biz_order_request.expires_at`，收银台和支付执行都读取该时间。配置变更不会追溯改写已有订单。幂等哈希保留原请求参数；配置变化或配置服务暂不可用时，已有订单的同请求重试仍返回原订单及原到期时间。生产运行时配置不可用、缺失或不合法则拒绝新建订单，不静默回退到 900 秒。
