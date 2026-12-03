# Ledger RPC、退款、清算与对账

## 边界与启动

- 独立数据库：`mpay_ledger`
- 独立 RPC：`127.0.0.1:9105`
- 启动：`go run ./cmd/ledger-rpc`
- 私有密钥：`secrets/ledger.key`，由 trade-rpc 使用
- 运行 migration 004–016 后再启动。

所有金额均为 CNY 整数分。Ledger RPC 不接受浏览器或商户直接调用，只允许内网服务通过 RPC HMAC 密钥访问。

## 会计科目与分录

账户按币种和业务主体自动建立；Journal 头直接保存 merchant_id，不能依赖可能不存在的商户应付款分录反查主体。当前科目：

- `channel:receivable:{channel_id}:CNY`：通道应收款，资产
- `merchant:payable:{merchant_id}:CNY`：商户应付款，负债
- `platform:fee-revenue:CNY`：平台手续费收入
- `platform:bank-cash:CNY`：平台银行存款

支付成功金额为 gross，手续费按 `floor(amount * fee_bp / 10000)` 计算：

| 事件 | 借方 | 贷方 |
|---|---|---|
| 支付成功 | 通道应收 gross | 商户应付 net + 手续费收入 fee |
| 退款成功 | 商户应付 netRefund + 手续费收入冲回 feeRefund | 通道应收 refund |
| 通道结算 | 银行存款 | 通道应收款 |
| 商户出款确认 | 商户应付款 | 银行存款 |

每笔 Journal 必须满足借贷总额相等，账户累计借贷总额与 Journal/Entry 在同一 MySQL 事务中更新。支付、退款、结算和出款均有稳定幂等键。

## 内部 RPC actions

- `ledger.post-payment`：只由已验证的交易 Outbox 调用。
- `ledger.post-refund`：只由退款 Worker 在上游退款成功后调用。
- `ledger.balance`：查询科目借贷累计和借减贷余额。
- `ledger.journal.list`：按业务单或支付单查询分录头。
- `ledger.settlement.import`：导入结构化支付/退款明细，按通道、外部交易号、可选 pay_no、金额和币种匹配。
- `ledger.settlement.import-csv`：导入 GoPay 标准 CSV，支持 PAYMENT/REFUND 两类行；金额必须是整数分。
- `ledger.settlement.post`：仅允许所有明细行均匹配的批次过账；正净额借记银行、贷记通道应收，负净额借记通道应收、贷记银行，零净额只关闭批次。
- `ledger.reconcile.run/list/items`：按渠道和账单日期核对支付、退款；同时补出账单中遗漏的内部交易，并提供差异明细查询。PAYOUT 类型可用于银行出款引用核对。
- `ledger.merchant-payout.prepare`：锁定商户可用应付款，避免重复准备超额出款。
- `ledger.merchant-payout.confirm`：收到银行付款确认后，借记商户应付款、贷记银行存款。
- `ledger.merchant-payout.fail`：取消未支付的出款准备，释放可用余额。
- `ledger.merchant-payout.list`：查询出款批次。

## 退款 API

商户使用原生开放 API HMAC 鉴权：

- `POST /open/v1/refunds`
- `GET /open/v1/refunds/{merchant_refund_no}`

退款只能针对可信支付成功的原订单；同一原支付的处理中、未知和成功退款金额合计不得超过已支付金额。Worker 对相同退款号重试，网络结果未知时查询原退款号，不生成新退款号。只有上游 SUCCESS 事实被确认后，才执行 Ledger 退款分录及商户通知。

## 退款 Worker 可靠性

- Worker 使用 `FOR UPDATE SKIP LOCKED` 原子领取到期退款，并在事务内写入 90 秒租约及随机 `lease_token`。
- 所有提供方状态、Ledger 重试和终态写入都必须携带当前租约 token；旧 Worker 即使在长暂停后恢复，也不能覆盖新 Worker 已推进的退款状态。
- 提供方创建退款使用稳定的内部 `refund_no`；网络结果未知时只查询原退款号，不创建新的退款号。
- 上游确认成功后先持久化 `PROVIDER_SUCCESS`，再调用 Ledger。Ledger 成功但 RPC 响应丢失时，使用稳定退款幂等键重复投递，Ledger 返回原过账结果。
- 退款状态变为 `SUCCESS`、商户通知 Outbox/Delivery 写入和租约释放在同一交易数据库事务中完成。
- 重试使用 30 秒起步指数退避，最长 1 小时；Worker 取消或进程重启时，使用独立短超时上下文持久化重试状态，租约到期后仍可恢复。
- migration 012 为退款单增加 `lease_token`，不改动已有退款业务数据。

## 可靠 Outbox 消费

- 交易事实与 `outbox_event` 在同一 MySQL 事务提交，避免业务状态已变化但事件未落库。
- Worker 先通过 `FOR UPDATE SKIP LOCKED` 获取事件，并提交 90 秒租约；之后才调用 Ledger RPC 和通道执行 RPC，避免长时间持有 outbox 行锁。
- 远程调用均使用稳定业务标识幂等；Worker 在外部副作用成功后才原子写入 `published_at`、创建商户通知并清理重试状态。
- 临时失败按 30 秒起步指数退避，最长 1 小时；`outbox_retry_detail` 保存最近错误及尝试时间。
- 不支持的事件类型、字段不合法或缺失关联业务订单的事件进入 `outbox_dead_letter`，不再阻塞后续事件。
- 内部 Worker RPC 提供 `worker.outbox.dead-letter.list` 和 `worker.outbox.dead-letter.requeue`，修复事件数据后可重新入队。已发布事件不能重新入队。
- 进程在租约期间崩溃时，事件在租约到期后重新消费；如果远程成功但本地最终提交失败，依靠 Ledger/通道端幂等键安全重试。

## 清算与对账约束

- JSON 导入支持 PAYMENT/REFUND 明细；CSV 导入使用 GoPay 标准格式，表头固定为 `transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency`。金额必须是整数分，单位为分；退款行使用 provider_refund_no，支付行使用 provider_trade_no，pay_no 可选并用于二次校验。
- 当前 CSV 是提供方无关的规范格式，不是支付宝/微信原始账单格式。官方账单下载、压缩包解密、平台字段映射及商户/通道配置适配仍需单独开发和真实账单样本验收。
- 批次保存规范化内容 SHA-256；相同批次号和相同内容可安全重放，不同内容复用批次号返回冲突。同一通道、币种和账单日期只能有一个批次。
- 批次分别累计支付额、退款额和净额。只有每一行都匹配时才允许结算过账；重复外部引用会标记为 DUPLICATE，不会被当成有效匹配。
- 负净额表示退款导致通道应收出现贷方余额，结算分录借记通道应收、贷记银行；正净额则借记银行、贷记通道应收；零净额无需生成现金分录。
- 日对账按渠道、账单日期、支付/退款外部引用、金额和币种匹配。除检查账单中的多余/错误行外，还会枚举内部 Ledger 当日支付和退款分录，自动生成账单遗漏项。重用 run_no 时校验内容哈希；`ledger.reconcile.items` 返回差异明细。
- 差异案件通过独立案件工作流处理；账务更正必须经过独立调账/冲正申请，不允许直接改写原始 Journal。商户出款目前支持准备和银行确认入账，但不直接调用银行转账 API。

## 生产前置条件

- 完成财务科目审核及手续费、部分退款、退款舍入规则确认。
- 对接真实通道账单和银行账单下载，验证净额、手续费、分润及退款回退。
- 银行出款 API、双人复核、商户结算周期和提现风控尚未接入。
- 补齐账务更正/冲正、日终试算平衡、余额快照、审计导出、数据归档和灾备演练。
- 当前支付开关及插件生产启用标志继续关闭；本模块不能作为已验收的生产总账使用。


## Migration 版本管理

开发环境使用 `deploy/dev/migrate.sh`。脚本会创建 `mpay_system.schema_migrations`，按文件名顺序执行 migration，并记录 SHA-256 校验值。已应用 migration 若内容发生变化会拒绝继续执行，应新增 migration 而不是修改历史文件。旧版一次性脚本创建的完整数据库会在检查关键表和字段后自动登记 002–007；检测到部分迁移的旧库会停止执行，要求先备份并人工修复。`migrations/init.sql` 仅负责可重复执行的基础结构。


退款幂等：migration 009 新增 `refund_idempotency` 并回填已有退款幂等记录；migration 010 新增 `refund_idempotency_lock`，按幂等键、商户退款单号和原商户订单号建立业务键锁，并按固定顺序加锁，只串行化存在冲突可能的退款请求。退款幂等记录与退款单在同一事务内写入；重复请求返回原退款结果，参数不一致或退款单号冲突返回业务冲突。migration 011 新增 Outbox 最近错误记录及死信表。


退款 Worker 租约及重试：migration 012 增加 `refund_order.lease_token`，每次领取生成新的 token；所有后续状态写入均校验 token，避免过期 Worker 覆盖新 Worker 的状态。失败重试按尝试次数指数退避，30 秒起步、最长 1 小时。

账单可靠性：migration 013 增加批次/对账请求内容指纹、支付/退款明细类型、净额汇总和差异明细字段，并为通道账单查询增加索引。migration 013 可重复执行。

## 对账差异案件（Migration 014 与 Ledger RPC 已实现）

当前 `ledger.reconcile.run/list/items` 负责生成不可变的对账结果快照。下一阶段在其上建立独立的差异案件流程，不修改原始对账明细或 Journal。设计见 `docs/reconciliation-exception-workflow.md`。

- Migration 014 创建差异案件、追加式审计事件、maker-checker 审批及凭证元数据表；CI 验证干净安装、重复执行及迁移器重跑。
- 案件以 `run_no + reconciliation_item_id` 唯一关联来源差异；重复创建应返回同一案件。
- 案件处理状态与原始对账状态分离；人工调查、审批和解决不能直接修改账户余额或原始分录。
- 凭证表仅保存对象存储引用和 SHA-256 等元数据，文件内容不直接存入 Ledger 数据库。
- 已实现案件创建/查询/认领/备注/审批/驳回/解决/重开、凭证元数据登记及审计查询 RPC，并通过 MySQL 集成测试覆盖并发审批、版本冲突、maker-checker、重复请求和来源快照不变性。\n- `actor_id` 与 `permissions` 仅允许由已完成后台用户认证的可信网关注入；不得透传浏览器或商户请求体。HMAC 仅验证服务间调用身份。
\n\nCI #55（workflow_dispatch）已通过：Go build、Go race tests、Migration Runner、Vue build。\n\n## 对账差异运营与调账设计\n\n案件 RPC 由 Admin Gateway 经 System authorize 后按 ledger:reconcile:* 权限调用；Gateway 覆盖请求中的 actor_id/permissions，来源为已验证管理员身份。案件列表/详情/调查/审批/事件/凭证及实时积压指标已接入后台页面。凭证文件当前使用 admin-api 私有文件系统适配器（开发模式），上传受 50 MiB 限制，下载重新校验 SHA-256；生产需迁移到共享 S3/MinIO。\n\nMigration 015 建立独立调账/冲正申请、借贷行、审批和审计模型。它只是数据模型阶段，不存在可执行过账 RPC；禁止直接修改原 Journal/Entry 或账户累计额。完整规则见 docs/ledger-adjustment-workflow.md。\n
## 差异案件、SLA 与凭证

- 管理后台经 System authorize 后按 ledger:reconcile:* 权限调用案件 RPC，actor_id/permissions 由可信网关注入。
- 凭证通过 Admin API 上传，必须先经 ClamAV INSTREAM 扫描为 CLEAN，再同步写入主/备 S3；Ledger 记录 SHA-256、大小、对象 key 和扫描状态。
- S3 bucket 开启版本控制及当前/非当前版本生命周期；下载按元数据校验 SHA-256，主存储异常或内容不符时回退备份对象。
- ledger-sla-worker 按最近一次案件活动时间执行 60 分钟预警和 24 小时升级，使用持久化 outbox、租约、幂等键、HMAC Webhook 和指数退避。
- 案件运营报表提供日新增、解决、待审批、超时及平均解决时长。

## Ledger 调账与全额冲正

- 人工调账支持 DRAFT 创建/修改、借贷平衡校验、提交审批、独立 Checker 批准/驳回、取消和过账。
- 全额冲正自动复制源 Journal 的 Entry 并反转每行借贷方向；源 Journal 必须仍为 POSTED。
- Ledger 在单个 MySQL 事务内锁申请、源 Journal、按 account_id 升序锁账户，写入 Journal/Entry、更新累计额、标记源 Journal REVERSED、写入申请状态及审计事件。
- 幂等键和唯一约束保证同一申请最多产生一笔 Journal，同一源 Journal 最多一笔未取消的冲正申请。
- 并发测试覆盖双请求重复过账、Journal 平衡、账户累计额、全额冲正镜像和重复冲正拒绝。

当前仍需会计科目与关账规则评审、真实生产 S3/KMS、备份恢复演练、病毒库监控和高并发故障注入后，才能考虑生产启用。


## 日终财务控制

- Migration 017 引入金额阈值审批、科目级权限、月度会计期间、日终试算平衡快照和调账审计导出。
- 过账要求当前日期存在 OPEN 会计期间；关账前须处理所有 APPROVED 未过账调账。
- cmd/ledger-eod 按币种生成日终快照；cmd/evidence-storage-monitor 验证 S3 主备写读、KMS 授权及 ClamAV 数据库新鲜度。
- 两个 worker 均提供 loopback 默认的 Prometheus 指标端点；生产应通过私网采集。
- 生产配置、权限映射和灾备演练要求见 docs/production-controls.md。
