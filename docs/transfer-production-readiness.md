# GoPay 四项功能代码审查与生产化验收准备

审查日期：2026-12-04  
审查分支：`work/transfer-execution-app-h5-jsapi`  
审查基线：`main`（`bda9203fd926eb5df281e90a2443b3604c902ec9`）  
审查版本：`748dd1cb59dab59d16eb20c81c2dc0616fb190dd`  
CI 验证：[#102](https://github.com/ityuan/goPay/actions/runs/47308490451)，代码提交 `ea1d61b78f3111ffbdbc0c31ad2a6b7e081c348f`，Go / Migration / Web 三个 Job 全部通过。

## 一、审查结论

**当前结论：已修复两个代码级 P1 并补齐恢复手册与本地沙箱验收计划；等待 CI 复验和真实渠道沙箱，不得开启生产转账。**

CI #102 证明当前代码可构建、现有自动化测试通过、迁移测试通过；它不等于资金链路已通过真实渠道验收。对四项功能的代码审查发现两个需要先修复的资金安全/可恢复性问题，以及若干生产化准备缺口。

本轮已在工作分支修复代码并增加测试，新增 UNKNOWN 恢复手册和本地服务商沙箱验收计划；未开启 `transfer.enabled`，未合并 main。

## 二、四项功能审查

### 25：转账资金执行

已有保护：
- 转账申请独立复核后才进入 Worker 执行；Worker 先调用 Ledger payout prepare，再 reserve 渠道快照，最后调用 provider create。
- provider create 结果不确定时转入 UNKNOWN，后续查询原转账号，不生成新转账号。
- 服务商成功缺少 provider reference 或 success timestamp 时不确认 Ledger 成功。
- Ledger confirm/fail 失败会保留可重试状态；Worker 使用数据库租约和版本/lease token 保护状态更新。
- 渠道 dispatch marker 通过条件更新限制一次派发。

**P1-1：执行开关会同时停止在途单查询和 Ledger 对账。**  
位置：`apps/rpc/trade/transfer_worker.go` 的 `workTransfer`。当前 `transfer.enabled=false` 时直接 return，所有状态（包括已派发的 EXECUTING、WAIT_USER_CONFIRM、UNKNOWN）都不再轮询。若在渠道故障时关闭开关，已扣减/预占的资金可能长期停留在 UNKNOWN，成功单也无法完成 Ledger confirm。应将开关语义收窄为“禁止新派发”，继续允许在途单查单、确认和失败释放；对 REVIEWED_WAITING_EXECUTOR 的新派发则停止或按策略安全释放预占。

**P1-2：派发标记与外部请求之间存在不可消除的崩溃窗口，但缺少运维恢复闭环。**  
位置：`apps/rpc/channel/transfer.go` 的 `createTransfer`。数据库先将 `dispatch_started=1`，再调用服务商。若进程在写标记后、请求真正发出前崩溃，后续只能查原单；如果服务商查单长期返回未找到，系统不会自动重新派发（这是防止重复出款的正确保守行为），但目前需要有可审计的人工核对/恢复工单、告警和解除策略，避免资金与任务永久悬挂。上线前需补运维流程及故障注入测试，不得通过手工重置 marker 直接重发。

### 45：商户退款与转账流程

已有保护：
- 商户接口从已认证会话取得 merchant_id，不接受浏览器提交的 merchant_id。
- 创建、登记、停用收款账户要求 transfers:write scope 并重新认证；读操作要求 transfers:read。
- 管理端复核路由要求 trade:transfer:review，并从认证身份注入 actor_id。
- 收款账户明文分开加密，列表只返回脱敏信息；申请绑定 beneficiary ID/version。
- 账户停用与申请创建使用相同 beneficiary 行锁；存在未终结转账时禁止停用。
- 申请人不能复核或驳回自己的请求；版本号和 request_key 提供并发/幂等保护。

剩余准备：
- 在真实部署前验证管理员角色矩阵、商户用户权限矩阵、MFA/重新认证失败、跨商户 IDOR、账户停用与 Worker 并发竞态。
- 定义 UNKNOWN、WAIT_USER_CONFIRM 和长时间 EXECUTING 的人工工单归属、升级时限及审计证据保留期限。

### 54：APP/H5/JSAPI

已有实现：
- 支付场景作为订单不可变数据保存；JSAPI 限微信且要求 payer_openid。
- 支付宝 APP/H5 分别生成 APP SDK 参数和 WAP 签名跳转；H5 return_url 要求 HTTPS。
- 微信 APP/JSAPI/H5 使用不同官方预下单接口；JSAPI 返回客户端签名参数；H5 对微信支付跳转 host 做固定校验。
- 微信平台响应签名校验支持平台公钥 ID 和有效期。
- CI 有适配器层测试覆盖签名参数、H5 host、return_url 和场景参数。

剩余准备：
- 尚无真实支付宝/微信商户沙箱端到端验收，也无真实 APP SDK、微信内置浏览器 JSAPI、H5 浏览器跳转的端侧自动化测试。
- 生产入口必须正确配置可信反向代理 CIDR，验证 client_ip 不会被任意 X-Forwarded-For 伪造。
- return_url 应配置商户域名白名单/归属校验及跳转安全策略。
- 验证 iOS/Android SDK 版本、微信 JSAPI 公众号/小程序 appid 与 OpenID 归属、签名时钟偏差、订单过期、用户取消及回调/查单竞态。

### S25：转账账户核验及执行适配

已有实现：
- 支付宝登录账号/用户 ID、微信 OpenID 做格式校验；账户与实名分开加密并以 merchant/ref/provider 作为 AAD。
- 账户版本绑定到转账申请，账户变更/停用不能悄悄影响已提交申请。
- 支付宝使用统一转账与转账查单接口；查询结果校验原商户单号及金额。
- 微信使用商家转账 API，支持用户确认 package_info 和多字段场景报备。
- provider 成功必须具备服务商单号和成功时间，缺失时保持 UNKNOWN。

**P1-3：微信转账查单未核对服务商返回金额。已修复，待 CI 复验。**  
位置：`pkg/payment/plugins/wechat/transfer.go` 的 `transferFact`。成功事实现在必须提供大于零且与本地金额完全相等的 `transfer_amount`，否则返回错误，Worker 保持 UNKNOWN，不会确认 Ledger。新增金额缺失、0 和金额错配三项负向测试。

**P2-1：微信转账金额只校验大于零，缺少商户/产品限额配置。**  
应在业务层及渠道层落实商户单笔、日累计、渠道/产品额度和 provider 当前能力上限；错误必须在预占资金前明确拒绝，并有边界测试。支付宝已做部分固定金额范围校验，但仍需以商户实际签约产品能力为准。

## 三、测试与 CI 可信范围

CI #102：
- Go：`go build ./...`、`go test -race ./...` 通过；包含 Worker、Channel transfer RPC 的 MySQL 集成测试。
- Migration：clean install、legacy adoption、partial-schema refusal 通过。
- Web：`npm ci`、`npm test`、`npm run build` 通过。

测试仍不覆盖：
- 真实支付宝/微信商户沙箱和真实到账；
- 渠道请求发出前后进程崩溃、网络分区、服务商查单延迟/长期 NOT_FOUND 的完整故障注入；
- 开关关闭时在途单继续查单/完成 Ledger 的行为（对应 P1-1）；
- 微信查单金额错配（对应 P1-3）；
- 浏览器级 Vue 组件交互、APP SDK、微信 JSAPI/H5 端侧集成。

Web 的六项 Node 测试主要覆盖转账表单纯逻辑与重复提交门闩，不应描述为完整 UI E2E 测试。

## 四、最终剩余问题清单

| 优先级 | 项目 | 完成标准 |
|---|---|---|
| P1 | 修复 transfer.enabled 对在途单的全局停摆 | 关闭新派发后，EXECUTING/WAIT_USER_CONFIRM/UNKNOWN 仍能查单并完成 Ledger 终态；补测试 |
| P1 | 微信转账查单核对金额 | 对成功事实校验 transfer_amount 与本地金额一致；缺失/不匹配均不得确认；补测试 |
| P1 | 派发标记崩溃窗口的人工恢复闭环 | 监控告警、工单、服务商后台核验、双人审批、审计记录；严禁直接重置 marker 后重发 |
| P1 | 真实渠道沙箱验收 | 支付宝/微信真实凭据，成功/失败/处理中/未知/重复请求/用户确认/查单均有证据 |
| P1 | 商户权限及账户竞态验收 | 跨商户隔离、角色矩阵、MFA、停用/申请并发通过 |
| P2 | 微信转账额度与商户限额 | 配置化限额、日累计、渠道额度和边界测试 |
| P2 | APP/H5/JSAPI 端侧验收 | 真机 SDK、微信内置浏览器、可信 client IP、域名白名单、回调查单竞态 |
| P2 | Vue 交互/E2E | 创建、复核、异常重试、收款账户登记/停用及用户确认提示浏览器级测试 |
| P2 | 运维就绪 | Worker 部署、健康检查、告警、密钥轮换、备份恢复、UNKNOWN 对账 runbook、审计保留策略 |
| P2 | 生产配置验收 | 默认关闭、证书/密钥权限、可信代理、TLS、网络隔离、限额、回滚开关及变更审批 |

## 五、合并决策

**当前建议：暂缓合并 main。**

原因：
1. 存在 P1-1、P1-3 两个可在代码层修复的风险，影响在途资金收敛与服务商成功事实校验。
2. P1-2 需要形成真实可执行的人工恢复和双人审批流程。
3. 尚未完成真实渠道沙箱与端侧验收；CI 绿灯不替代这些验收。

合并前最低门槛：
1. 完成 P1-1、P1-3 修复及测试，重新执行手动 CI，三个 Job 全绿。
2. 对 P1-2 出具可执行 runbook 和责任人/告警阈值。
3. 完成代码审查 PR，确认所有变更属于预期范围；合并后保持 `transfer.enabled=false`。
4. 真实渠道沙箱通过后，另行走生产变更审批；不得随代码合并自动打开转账开关。

## 六、分支状态

- `main`：`bda9203fd926eb5df281e90a2443b3604c902ec9`
- 工作分支：`748dd1cb59dab59d16eb20c81c2dc0616fb190dd`
- 相对 main：ahead 167 commits，behind 0 commits。
- 当前未创建本轮工作分支的开放 PR；GitHub API 显示 main 与工作分支均未启用 branch protection。
- 本轮未合并、未开启真实资金执行。


## 七、五阶段集中实施记录（2026-12-04）

### 阶段 1：代码修复
- 已修改 `apps/rpc/trade/transfer_worker.go`：`transfer.enabled=false` 时不再全局停止 Worker；仅不领取 `REVIEWED_WAITING_EXECUTOR` 新单，已派发的 `EXECUTING/WAIT_USER_CONFIRM/UNKNOWN` 继续查原单、完成 Ledger confirm/fail。
- 已修改 `pkg/payment/plugins/wechat/transfer.go`：微信 SUCCESS 事实必须提供 `transfer_amount` 且与本地金额完全一致，否则拒绝成功事实。
- 新增 Worker 开关 MySQL 集成测试，以及微信转账金额缺失/零/错配负向测试。

### 阶段 2：资金异常恢复机制
- 新增 `docs/runbooks/transfer-unknown-recovery.md`：止损、只读 SQL、服务商核验、处理矩阵、双人审批、关闭工单条件。
- 明确禁止手工 UPDATE 业务状态/余额、删除渠道快照、将 `dispatch_started` 重置为 0 后重发。当前没有安全人工强制成功/失败或重发接口，长期 NOT_FOUND 必须升级专项账务处置。

### 阶段 3：CI 复验
- 新增测试已纳入现有 `go test -race ./...`。当前仓库 CI 工作流仅支持 workflow_dispatch/repository_dispatch/workflow_call，遵循“不因每次 push 自动执行 CI”的既有约定。
- **CI #103 已于 2026-12-04 10:02 (UTC+8) 完成并通过**，触发方式为 workflow_dispatch，head SHA 为 `7a543eaa92eb4a5191b69d686d13cdbbbd840940`（与 PR #13 当前 head 一致）。Go（`go build ./...`、`go test -race ./...`）、Migration Runner（clean install / legacy adoption / partial-schema refusal）、Web（`npm test`、`npm run build`）三个 Job 全部 success。CI #102 为修复前基线，不作为本轮证据。

### 阶段 4：PR 与合并审查
- 创建 draft PR，目标 main；PR 用于 review 和 CI，不代表已批准合并。合并前继续保持 `transfer.enabled=false`。

### 阶段 5：本地真实渠道验收准备
- 新增 `docs/runbooks/local-provider-sandbox-acceptance.md`，覆盖隔离环境、凭据核对、服务启动、支付宝/微信 APP/H5/JSAPI、转账成功/失败/处理中/用户确认、重复请求、开关关闭及证据签字。
- 实际沙箱交易尚未执行：当前会话没有本地数据库/服务运行时，也未配置真实商户沙箱凭据与授权。不得把文档和 CI 测试写成真实商户验收通过。

### 当前提交与门槛
- P1-1/P1-3 代码与测试已提交；UNKNOWN 恢复和本地沙箱验收文档已提交。
- 当前剩余阻塞：PR head 的手动 CI 复验、真实商户沙箱凭据与本地执行、端侧验证。
- 不合并 main、不开启生产转账，直到 CI 与审查门槛满足；真实资金执行需另行审批。


### CI #103 验收记录（2026-12-04）
- Run： [GoPay CI #103](https://github.com/ityuan/goPay/actions/runs/47311816253)
- Event：`workflow_dispatch`；Branch：`work/transfer-execution-app-h5-jsapi`
- Head SHA：`7a543eaa92eb4a5191b69d686d13cdbbbd840940`
- Go：SUCCESS（build + race tests）
- Migration Runner：SUCCESS（clean installs / legacy adoption / partial-schema refusal）
- Web：SUCCESS（npm test + build）
- 结论：代码级 CI 门槛通过；仍需 PR review 和本地商户沙箱/端侧验收，不代表真实渠道资金闭环已验收。


## 八、PR #13 后续安全审查与 Ledger 一致性专项（2026-12-04）

- 新增 `docs/reviews/pr-13-security-and-funds-acceptance.md`，覆盖 PR 56 文件/182 commits 范围、微信 APP SDK 签名、微信转账全状态金额核验、Worker/ Ledger 状态路径、H5 域名白名单和可信 IP 风险。
- **微信 APP 支付签名专项核验**：对照官方 APP 调起支付签名规范确认，签名串为四行 `appId / timeStamp / nonceStr / prepayId`，当前代码符合规范；测试按官方 canonical string 验签。参考：https://pay.wechatpay.cn/doc/v3/partner/4012365868。
- 微信转账金额现在对所有服务商状态统一校验，不仅 SUCCESS；增加 FAIL 金额缺失/错配测试。
- Worker 新增 provider failure → Ledger release、WAIT_USER_CONFIRM → SUCCESS、UNKNOWN 暂时不可查 → 原单恢复成功测试；Ledger service 集成测试新增 payout FAILED / RELEASED hold 幂等测试。
- **CI #103 不是最新 head 的验证**：上述改动在 #103 后提交，必须重新手动执行 CI。
- 尚未完成本地支付宝/微信真实沙箱和 APP/H5/JSAPI 真机验收；当前会话没有本地服务运行时或商户沙箱凭据。
- 安全剩余项：H5 return_url 需要商户域名白名单；Open API H5 payer_client_ip 由商户服务端可信提取；商户/渠道转账限额需配置化；UNKNOWN 需接入告警工单系统。
- **合并决策：继续暂缓**，保持 PR Draft、`transfer.enabled=false`。


### CI #105 复验记录（2026-12-04）

- [CI #105](https://github.com/ityuan/goPay/actions/runs/47315767918)，workflow_dispatch，验证提交 `5ffac05c78056f04bd2a9136be841476601b84fa`，结论 **success**，Go / migration-runner / web 三个 Job 均通过。
- Go build、`go test -race ./...` 均通过；日志确认 Trade、Channel、Ledger、Alipay、WeChat 包测试成功。CI #104 的微信 APP 签名换行符回归失败已通过复验。Web 的 npm ci/test/build 及 MySQL clean install/legacy adoption/partial-schema refusal 均成功。
- 本次仅确认 CI 验证范围；日志为包级结果，不等同逐个用例或真实渠道资金对账的独立验收。真实商户沙箱、APP/H5/JSAPI 真机、真实 Ledger 对账尚未执行。H5 商户域名白名单、商户及渠道限额、UNKNOWN 告警工单仍待完善。
- PR #13 保持 Draft、未合并；本次仅追加验收文档，不改变业务代码或生产开关。真实支付闭环及银行出款仍按既定本地验收安排执行。
