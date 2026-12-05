# GoPay 支付与转账本地商户沙箱验收计划

日期：2026-12-04  
目的：在本地隔离环境使用真实支付宝/微信**沙箱或测试商户**验证支付与转账协议闭环。不得使用生产商户、真实客户资金或生产密钥。

## 1. 安全前置条件

- 使用独立本地 MySQL 数据库和独立商户/渠道配置；禁止连接生产数据库。
- 使用支付宝开放平台沙箱应用，或经批准的微信支付测试商户/商家转账测试环境。若服务商不提供转账沙箱，必须取得书面测试方案和人工确认，不能用真实收款人做试验。
- 生产 `transfer.enabled` 保持 false；仅在隔离的本地测试数据库中，由操作人与审批人共同确认后短时开启。
- 测试账户、收款人、金额、渠道场景和服务商产品权限均应使用测试数据；每轮仅执行一笔可追踪小额测试。
- 不把私钥、APIv3 key、平台公钥私钥、商户密码、MFA secret、OpenID 或完整账户写入仓库、工单或聊天。
- 所有测试结束后关闭本地执行开关、吊销/轮换临时凭据并核对测试流水。

## 2. 凭据与配置核对

### 支付宝
- 沙箱 app_id、seller_id、应用私钥、支付宝公钥/证书链；
- 沙箱网关地址、异步通知 HTTPS 地址；
- 转账产品签约/权限、转账产品支持的收款账号类型、限额和场景参数；
- 回调验签、查单接口和服务商流水字段。

### 微信支付
- 测试 mchid、appid、商户 API 私钥、商户证书序列号；
- APIv3 key、平台公钥 ID/公钥及有效期；
- 支付通知 HTTPS 地址、H5 应用名称、可信 client IP/代理 CIDR；
- 商家转账产品权限、转账场景 ID、完整场景报备字段、收款 OpenID 与用户确认能力。

### 应用环境
- 全局 `payment.enabled` 已移除；`transfer.enabled` 默认 false；支付通道、商户授权、路由与额度须配置完成；
- 支付 API、Trade/Channel/Ledger RPC、Worker 均指向隔离环境；
- 检查系统时钟/NTP、TLS、回调可达性、可信代理与域名白名单；
- 验证配置加密密钥与 channel_code AAD 对应关系；
- 确认 Worker 正常运行且只有一个受控测试实例。

## 3. 本地启动与检查

1. 从当前 PR 分支检出代码，执行 `bash deploy/dev/migrate.sh <isolated-project>`。
2. 使用 `deploy/dev/run-rpc.sh` 启动 system、merchant、channel、trade、ledger RPC；按仓库实际端口与私钥路径配置。
3. 启动 payment/admin API 及 `go run ./cmd/worker`；检查所有服务日志、健康状态和数据库连接。
4. 先保持 `transfer.enabled=false`，验证管理端配置读取、转账申请、独立复核、收款账户脱敏和拒绝新派发。
5. 核对测试渠道配置与 provider readiness；任何证书、公钥、场景 ID 或限额缺失都应 fail closed。

## 4. 必测场景与证据

| 场景 | 预期结果 | 必须留存证据 |
|---|---|---|
| 支付宝 APP | APP SDK 参数签名正确，支付后查单/回调一致 | 请求摘要、签名校验、服务商订单号、状态和时间 |
| 支付宝 H5 | WAP HTTPS 跳转，return_url 符合白名单 | 跳转域名、回调验签、查单结果 |
| 微信 APP | APP 参数签名有效 | 预下单响应、客户端签名验证、查单结果 |
| 微信 JSAPI | OpenID 与 appid 归属正确，JSAPI 签名有效 | 授权主体、预下单、支付结果 |
| 微信 H5 | client IP 正确，支付 URL host 固定为微信域名 | 代理来源、H5 URL、回调与查单 |
| 转账成功 | 原商户单号、金额、币种、收款人、服务商单号和成功时间一致；Ledger confirm 一次 | provider 查询原始响应（脱敏）、Ledger journal/payout reference |
| 转账失败/取消 | 服务商终态确认后释放 payout hold 一次 | provider 失败事实、Ledger fail 事件 |
| 用户待确认 | 返回并持久化 package_info，确认后查原单 | 用户确认记录、后续查询结果 |
| 服务商处理中/超时 | UNKNOWN/EXECUTING 按退避查原单，不重复 create | 请求次数、原单号、retry schedule |
| 重复请求 | 幂等返回原单或冲突拒绝，不重复出款 | 重复请求结果、provider 单数 |
| 开关关闭 | 不再派发 REVIEWED_WAITING_EXECUTOR；已派发单继续查单并完成 Ledger 终态 | 开关变更、Worker 日志、数据库状态 |
| 金额不匹配/缺字段 | 不确认成功，不推进 Ledger | 负向测试结果、UNKNOWN 状态和告警 |

## 5. 转账沙箱逐笔验收步骤

1. 先由商户操作人登记测试收款账户，核对脱敏信息及 provider/account type。
2. 使用测试商户创建一笔小额转账申请；记录 transfer_no、金额、币种、beneficiary version。
3. 由不同管理员复核；验证申请人自审被拒绝。
4. 在隔离环境经双人确认短时启用 `transfer.enabled`。
5. Worker 执行一次；记录 Ledger prepare、channel reserve、dispatch marker 和 provider request。
6. 通过服务商官方接口/商户后台查原单，核对金额、收款人、状态、服务商单号与成功时间。
7. 验证 Ledger confirm/fail 幂等，余额、payout hold、渠道状态一致。
8. 关闭开关后验证在途单仍可查单；不得重置 dispatch marker 重发。
9. 测试结束后关闭开关、停用测试收款账户、撤销临时凭据并完成账务核对。

## 6. 验收签字

每个渠道、每种支付场景和每种转账终态分别记录：
- 环境与商户测试标识（不记录秘密凭据）；
- 应用版本、Git commit、数据库迁移版本；
- 操作人、独立审批人、财务核验人；
- 测试订单/转账号、金额、币种、服务商流水号；
- 请求/响应摘要、回调验签结果、Ledger 事件和账务核对结果；
- 失败项、缺陷链接、复测 commit 与复测结果。

真实商户沙箱凭据尚未配置、沙箱未实际执行之前，状态必须标记为“未验收”。CI 通过不替代本验收。
