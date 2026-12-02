# GoPay

全新支付系统，Go 1.26 + Go-Zero + gRPC / MySQL 8.0.46 / Node 24 + Vue 3 + Naive UI。

## 当前阶段
- 系统 RPC：一次性 CLI 安装、管理员、角色权限、JWT 会话、系统配置。
- 商户 RPC：新增/修改/启停及加密 API 凭证。
- 通道 RPC：支付方式、内置插件注册、通道、通道组、商户授权及支付配置、真实双层额度快照。
- 交易 RPC：业务订单、支付订单只读查询；支付状态机和官方签名工具起步。
- 管理 API 与 Vue：真实鉴权、数据读写、列表、弹窗、抽屉及确认。
- 双层预占/确认/释放已有 MySQL 事务代码及并发测试；正式交易派发仍禁用。

**开发阶段，未完成 Go 1.26 / Node 24 / MySQL 8.0.46 目标环境验收，禁止生产使用。** 当前本地 loopback gRPC 与 HTTP 是阶段性实现，生产集群 mTLS、正式 Go-Zero 生成式 API/Protobuf、MFA、Redis 配置热更新、路由执行、官方支付适配器、资金、通知及完整前端仍待实现。

## 本地开发
见 [运行手册](docs/admin-development.md)，包含数据库迁移、服务专用账号、密钥生成、首次安装、启动 RPC/HTTP 和 Vue。

## 开发资料
- [架构基线](docs/architecture.md)
- [UI 页面清单](docs/ui-pages.md)
- [测试计划](docs/test-plan.md)
- [支付领域进展](docs/payment-development.md)

无旧协议兼容、历史数据迁移、收款流水监听及独立审计中心。所有金额使用整数最小货币单位。生产密钥不得提交仓库。
