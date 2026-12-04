# GoPay 系统架构与当前实现基线

本文描述当前 main 的实际服务边界和执行链路。项目总体完成度以 `docs/PROJECT_STATUS.md` 为准；本文件不再使用历史 P0–P6 阶段状态覆盖最新实现。

## 1. 技术栈与服务边界

- Go 1.26、MySQL 8.0.46、Node 24、Vue 3 + Naive UI。
- HTTP API：admin-api、merchant/open API、payment-api。
- RPC：system-rpc、merchant-rpc、channel-rpc、trade-rpc、ledger-rpc。
- 后台任务：trade worker、refund worker、ledger SLA worker、ledger EOD worker、凭证存储监控器。
- 各 RPC/Worker 只写所属业务 Schema；跨服务通过内部 RPC 和稳定业务标识协作。
- 管理 API 通过 System RPC 验证管理员 JWT/会话，并在 Gateway 层执行 RBAC。Ledger 操作人和权限由可信 Gateway 注入，不能信任浏览器提交的 actor_id/permissions。
- 内部 RPC 使用独立 HMAC 密钥；交易执行 RPC、Worker RPC、Ledger RPC 使用独立密钥边界。

## 2. 双层额度与路由

- 平台层：channel_id + merchant_id=0；商户层：channel_id + merchant_id。
- 每层独立检查每日成功金额、待处理预占、频率窗口和交易时段。
- 成功金额按业务日统计；未知状态保留预占，不提前释放。
- 路由支持 FIXED、ROUND_ROBIN、WEIGHTED_RANDOM；通道组成员必须同时满足支付方式、通道启用状态和商户授权。
- 预占事务按固定顺序锁定物理通道、授权和额度记录，复查幂等 pay_no、路由成员、插件、配置版本和金额规则。
- 同一通道被多个通道组引用时仍共享同一通道额度，不允许通过换组绕过限制。
- `channel.stats` 返回按业务时区聚合的每日成功统计和独立的当前预占统计。

## 3. 支付执行、可信事实与恢复

- trade-rpc 的 Runtime 已将 Executor 连接到 route.select、独立 exec.reserve、exec.pay/query/callback/recover RPC。
- Worker 负责扫描持久化交易计划；支付执行按 CREATED → RESERVED → DISPATCHING → PAYING/UNKNOWN 等状态推进。
- 只有通道明确返回“预占前拒绝”才允许安全换通道；超时、内部错误、RPC 不可达、数据库提交结果未知或派发后的状态均不得盲目重新派发。
- 每笔支付使用原 pay_no 作为稳定幂等标识。DISPATCHING 持久化后上游创建只调用一次；结果未知时查询原支付。
- 通道插件负责平台验签、解密和规范化；trade RecordFact 再核对 pay_no、channel_id、金额、币种、上游流水号和支付时间。
- 支付事实、订单状态、异常记录和 quota.confirm/release Outbox 在同一 trade 事务中提交。
- 过期恢复同时核对通道额度预占和执行快照；两者均不存在才可证明未预占/未派发；不一致进入人工处理。
- payment.enabled 与插件生产启用标志默认关闭。真实支付闭环验收留待后续本地运行时。

## 4. 开放 API 与商户通知

- 商户 REST + JSON API 使用 HMAC-SHA256；签名覆盖 method、path、canonical query、timestamp、nonce、body SHA-256 和 Idempotency-Key。
- Merchant RPC 在同一事务中验证商户/凭证状态并写入 nonce 防重放记录。
- 业务订单、支付尝试、退款订单均使用幂等键及业务唯一约束。
- 支付和退款成功事实通过 Outbox 触发 Ledger 和商户通知；远程调用失败可安全重试。
- 商户通知使用当前有效 API 凭证签名，并经受限 HTTP 客户端投递。状态包含 PENDING、SUCCESS、EXHAUSTED；EXHAUSTED 可由具备 trade:notify:retry 权限的管理员按 request_key 和原因人工重试，Migration 018 保存审计。
- 收银台 token 由 HMAC 签名并绑定 merchant_id、order_no 和 expiry；收银台查询仍通过 Trade RPC 验证商户与订单归属。

## 5. 退款、Ledger、清算与对账

- 退款 Worker 使用租约 token；网络结果未知时查询原 refund_no，不创建新退款号。
- 只有可信上游退款成功才进入 PROVIDER_SUCCESS 并调用 Ledger。
- Ledger 使用 Journal/Entry 复式记账，借贷平衡、账户累计额更新和幂等记录在同一事务。
- 清算/对账只接受 GoPay 标准化 JSON/CSV；金额使用整数最小货币单位，按外部流水号、金额、币种和可选 pay_no 匹配。
- 不实现支付宝、微信或银行原始账单自动下载、解密、压缩包解析和专有字段适配。
- 对账结果为不可变事实快照；差异通过独立案件、调查、Maker-Checker 审批和凭证流程处理。
- 调账/冲正不允许改写原 Journal；经独立审批后在事务中生成新 Journal。
- 已有账户余额、Journal 列表/详情、账户活动、清算批次、对账差异、日终试算平衡和调账审计查询。
- 商户出款支持准备、确认和失败状态；实际银行转账执行留待本地运行时验收。
- 商户结算计划由 Worker 生成版本化快照；管理员可对快照作唯一 PREPARE/REJECT 决策。PREPARE 使用稳定幂等键调用既有出款准备事务，仅创建 PREPARED Ledger 余额预占；不调用银行、不写银行出款 Journal、不确认到账。PREPARING 状态通过相同 request_key 恢复。

## 6. 系统配置与密钥

- 业务配置保存在 System Schema；.env 仅承载基础设施连接和启动所需秘密。
- 支持受控配置更新：站点名称、支付过期时间、通知重试策略和 HTTPS callback base。
- payment.enabled、transfer.enabled 和业务时区保持只读保护，避免普通管理操作意外开启资金操作或改变额度业务日口径。
- 通道平台验签公钥支持 key_id、有效期、启停和每笔支付订单信任快照；商户 API 凭证支持新增和撤销。
- channel.connection-preflight 只在本地解密和校验已保存插件配置、当前信任公钥及 HTTPS callback base；不发起上游网络请求，不创建支付尝试。既有 connection-test 仍仅对已有派发尝试做签名只读查单。
- 生产 Secret Manager、KMS、密钥轮换和审计仍属于部署/安全验收任务。

## 7. Migration 与测试

- 当前 main 数据库迁移：002–029（28 个版本）；Migration 029 新增商户结算计划复核动作表，已通过 CI #83 的干净安装、重复执行和迁移器检查。历史迁移文件不可修改，结构变化必须新增 migration。
- 本地迁移：`bash deploy/dev/migrate.sh`；迁移器校验已应用文件 SHA-256，支持干净安装、旧库接管和部分 Schema fail-closed。
- CI 执行 Go build、Go race tests、MySQL migration runner 和 Vue build。
- CI 通过证明代码及自动化测试覆盖范围内的行为，不代表真实支付、真实清算或生产安全验收。Migration 029 需验证干净安装、重复执行和旧库升级。

## 8. 明确的运行与验收边界

1. 当前是开发/集成阶段，禁止生产收款。
2. 真实支付宝/微信支付、查单、回调、退款和资金闭环留待后续本地运行时。
3. 真实资金清算及银行出款执行留待后续本地运行时。
4. 标准账单只使用 GoPay 标准化格式，不开发第三方原始账单下载/解密/字段适配。
5. 生产 MySQL/Redis 高可用、异地 S3/KMS、告警接收端、渗透测试和灾备演练属于后续生产部署阶段。


## 9. 2026-12-04 CI #83 验收

- PR #12 的结算计划复核、幂等 PREPARED Ledger 预占、插件本地配置预检及 Migration 029 已合入 main（合并提交 `1988a1f9a4644c95c90d5339d18abf331392fb3e`）。
- CI #83 / Run `47269489783` 验证提交 `1b703b5d661363542e98b8361d982fb8807c93ae`；Go、migration-runner、web 三个 Job 全部 success。
- CI 自动化通过不等于真实银行出款、第三方上游网络连通、真实支付闭环或生产安全验收。
