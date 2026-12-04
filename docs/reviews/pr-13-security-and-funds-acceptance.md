# PR #13 完整代码审查、安全检查与资金一致性验收

审查日期：2026-12-04  
PR：[#13](https://github.com/ityuan/goPay/pull/13)  
分支：`work/transfer-execution-app-h5-jsapi` → `main`

## 1. 审查范围与当前证据

PR #13 汇总的范围为 56 个文件，约 2,803 行新增、105 行删除，包含 182 个提交（以本报告生成时 GitHub PR 元数据为准）。覆盖 Trade、Channel、Ledger、支付宝/微信适配器、APP/H5/JSAPI、商户门户、管理端、迁移和 Web UI。

- CI #103（2026-12-04）曾对当时 head `7a543eaa92eb4a5191b69d686d13cdbbbd840940` 的 Go / Migration Runner / Web 三个 Job 全部通过。
- 本次专项审查后又新增了微信金额边界、Worker 状态机和 Ledger 释放测试，并核对 APP 签名与官方规范一致；因此 CI #103 **不是当前最新 head 的验证**，必须重新手动运行 CI。
- PR 目前保持 Draft，未合并；当前没有提交的外部 review。
- 不使用真实生产凭据，不开启真实转账。

## 2. 本轮发现并修复

### 微信 APP 客户端签名（核验后确认原实现符合规范）

文件：`pkg/payment/plugins/wechat/mobile.go`、`pkg/payment/plugins/wechat/mobile_test.go`

审查过程中曾怀疑 APP 签名字段顺序；核对微信官方 APP 调起支付签名规范后确认，V3 APP 签名串应为四行：`appId\ntimeStamp\nnonceStr\nprepayId\n`，每行以换行符结束。当前代码保持该正确实现，测试按官方四行签名串独立验签。SDK 参数仍包含 partnerid 和固定 package=`Sign=WXPay`，但二者不进入该签名串。官方依据：[APP 调起支付签名规范](https://pay.wechatpay.cn/doc/v3/partner/4012365868)。

### P1：微信转账非成功状态金额未校验（已修复，待新 CI）

文件：`pkg/payment/plugins/wechat/transfer.go`

Worker 对 FAIL/CANCELLED 会释放 Ledger hold。此前金额只在 SUCCESS 分支核对，失败事实即使金额缺失/错配仍可能触发释放。现在在解析服务商单号后、状态分支前，统一要求 `transfer_amount > 0` 且严格等于本地金额；缺失/错配的任何状态都拒绝。新增 FAIL 金额缺失和错配负向测试。

### P1：转账状态机与 Ledger 恢复覆盖（测试已补，待新 CI）

新增 Worker MySQL 集成场景：
- provider SUCCESS → Ledger confirm → 本地 SUCCESS；
- provider FAIL → Ledger fail/release → 本地 FAILED；
- WAIT_USER_CONFIRM 持久化 package_info，后续查询 SUCCESS 并确认 Ledger；
- UNKNOWN 查询临时不可用后，继续查询原 transfer_no，最终成功并确认 Ledger；
- transfer.enabled=false 时阻止新派发，同时继续处理在途单。

Ledger 集成测试新增：
- 第二笔 PREPARED payout 在 provider failure 后转 FAILED；
- RELEASED hold event 只写入一次；
- 重放同一失败原因幂等成功，改变失败原因拒绝；
- RELEASED hold 的 FrozenMinor 为 0。
- 增加终态互斥断言：PAID 不可再 fail/release，FAILED 不可再 confirm/consume。

## 3. Ledger 资金一致性核对

当前实现的资金路径：

1. `ledger.merchant-payout.prepare`：按 merchant payable account 行锁读取余额，扣除所有 PREPARED payout reservation，避免超额预占；batch_no + idempotency_key 固定。
2. `appendHold(RESERVED)`：与 payout batch 在同一 Ledger 数据库事务提交。
3. 服务商 SUCCESS：`confirmPayout` 在事务中写入 merchant payable DEBIT / platform bank cash CREDIT journal，将 payout 状态改为 PAID，并追加 CONSUMED hold event。
4. 服务商 FAIL/CANCELLED：`failPayout` 在事务中将 PREPARED 改为 FAILED，并追加 RELEASED hold event；不会写成功付款 journal。
5. Worker 先调用 Ledger，再持久化 Trade 状态。若跨服务调用后 Trade 写入失败，重试仍使用原 batch_no 和原服务商单号，Ledger 幂等处理。

一致性边界：
- Trade、Channel、Ledger 是独立服务/数据库，不是一个跨库 ACID 事务；采用幂等命令、服务商查原单和 UNKNOWN 重试收敛。
- Channel `dispatch_started` 是一次性派发栅栏；UNKNOWN 不得重置后重发。
- 已有 Ledger service 集成测试覆盖 prepare、confirm、confirm replay、冲突 bank reference；本轮增加 fail/release/replay。Worker 新增 success/fail/wait-confirm/unknown-recovery 状态路径测试。
- 尚未执行真实渠道与真实账务数据的端到端联调，故这里只能判定代码级状态机和 Ledger 事务逻辑有测试覆盖，不能宣称资金闭环真实验收完成。

## 4. 仍需处理的安全与生产问题

### P1：真实商户沙箱及端侧验收未执行

支付宝、微信支付凭据/证书、测试商户权限、微信 OpenID/JSAPI 公众号绑定、APP SDK 真机环境尚未配置到本次运行环境。不能仅凭 mock HTTP 和 CI 测试认定 APP/H5/JSAPI 可在商户真实环境完成交易。

验收至少覆盖：
- 支付宝 APP SDK、H5 WAP；
- 微信 APP OpenSDK、微信内 JSAPI、微信 H5；
- 支付成功、用户取消、处理中、超时、重复请求、回调/查单竞态；
- 服务端查单/通知才是支付终态依据，不信任客户端成功回调。

### P2：H5 return_url 缺少商户域名白名单

`orders.go` 当前只要求 return_url 为 HTTPS 且无 userinfo/fragment；支付宝 H5 和微信 H5 会将其用作返回/应用 URL。应绑定到商户已验证域名白名单，阻止任意 HTTPS 域名被用于支付后跳转或微信 H5 app_url。新增商户域名配置、所有权验证和拒绝测试后再上线。

### P2：Open API H5 payer_client_ip 依赖商户服务端提供

`/open/v1/payments` 的 H5 `payer_client_ip` 是商户签名请求体字段；它不是平台自动从用户 TCP 连接推导的 IP。商户必须在自己的服务端按可信代理链提取最终用户 IP 后签名提交。收银台路径由平台 `TrustedProxies` 显式 CIDR 配置提取，默认不信任转发头。生产部署须限制可信代理 CIDR、阻止绕过 ingress 直连，并验证代理清洗/追加 X-Forwarded-For 的规则。

### P2：渠道和产品限额需配置化

当前 Alipay 有适配器级金额边界，WeChat 仅有正数/CNY 及服务商接口校验；还需落实商户单笔/日累计、产品签约限额、渠道余额/额度及风险阈值，确保在 Ledger prepare 前拒绝超限。

### P2：UNKNOWN 运营告警与双人恢复

已提供 runbook，但 Worker 目前主要记录 retry category，不等于已接入告警平台。需将 UNKNOWN 持续时间、查询失败次数、Ledger confirm/fail 失败、dispatch_started 长时间悬挂接入监控与工单系统；保留双人审批和审计证据。

## 5. 不能在当前会话完成的实测

当前会话可以检查 GitHub 源码、迁移、CI 结果和自动化测试；不能访问用户本地 MySQL/服务进程，也没有支付宝/微信商户沙箱凭据、API 私钥、APIv3 key、平台证书或真机 SDK 测试环境。因此本报告不伪称完成本地商户沙箱交易。

本地验收按 `docs/runbooks/local-provider-sandbox-acceptance.md` 执行。凭据只放本地 secret/config，不要粘贴到聊天或提交仓库。没有测试商户转账产品权限时，不得以生产商户替代。

## 6. 当前合并结论

**暂不合并 PR #13。**

理由：
1. 本轮新增代码/测试提交尚未通过新 CI；CI #103 对应旧 head。
2. 真实支付宝/微信沙箱和 APP/H5/JSAPI 端侧验收未完成。
3. H5 return_url 商户域名白名单、限额、UNKNOWN 告警仍需生产化完善。

合并前必须：
- 对最新 PR head 手动执行 CI，Go、Migration Runner、Web 全绿；
- 完成 P2 H5 域名白名单和生产代理配置，或由安全负责人书面接受明确风险；
- 真实沙箱支付场景和转账终态逐项签字；
- 财务核对 Ledger PREPARED/PAID/FAILED、RESERVED/CONSUMED/RELEASED 与服务商流水；
- 保持 `transfer.enabled=false` 直到单独的生产变更审批。


## CI #104 结果及后续修复（2026-12-04 10:20）

- CI #104：Go build 通过；Migration Runner 通过；Web test/build 通过；Go race tests 失败。
- 唯一失败用例：`pkg/payment/plugins/wechat` 的 `TestMobilePrecreateReturnsSignedJSAPIAndAPPParameters/APP`，报 `crypto/rsa: verification error`（`mobile_test.go:58`）。
- 根因：APP 签名串代码误写成 Go 字符串 `"\\\\n"`，实际签名输入是反斜杠+n 字符，而非换行符；测试按正确换行符验签，故失败。
- 已修复 `pkg/payment/plugins/wechat/mobile.go`，将四个分隔符改为实际换行转义 `"\\n"`，提交：`005b279168a2702b68de88d01a21e03c14832b2d`。
- **仍需重新执行 CI（建议 CI #105）**，确认 race tests 和三个 Job 全绿；不能将 CI #104 标记为通过。


### CI #105 复验记录（2026-12-04）

- [CI #105](https://github.com/ityuan/goPay/actions/runs/47315767918)，workflow_dispatch，验证提交 `5ffac05c78056f04bd2a9136be841476601b84fa`，结论 **success**，Go / migration-runner / web 三个 Job 均通过。
- Go build、`go test -race ./...` 均通过；日志确认 Trade、Channel、Ledger、Alipay、WeChat 包测试成功。CI #104 的微信 APP 签名换行符回归失败已通过复验。Web 的 npm ci/test/build 及 MySQL clean install/legacy adoption/partial-schema refusal 均成功。
- 本次仅确认 CI 验证范围；日志为包级结果，不等同逐个用例或真实渠道资金对账的独立验收。真实商户沙箱、APP/H5/JSAPI 真机、真实 Ledger 对账尚未执行。H5 商户域名白名单、商户及渠道限额、UNKNOWN 告警工单仍待完善。
- PR #13 保持 Draft、未合并；本次仅追加验收文档，不改变业务代码或生产开关。真实支付闭环及银行出款仍按既定本地验收安排执行。
