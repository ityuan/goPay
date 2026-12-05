# GoPay

全新支付系统：Go 1.26、MySQL 8.0.46、Node 24、gRPC、Vue 3 + Naive UI。

## 当前阶段
管理系统、商户及通道配置、双层交易限额、三种路由、原生 HMAC API、幂等订单、支付尝试、支付宝当面付/微信 Native 扫码适配器、独立执行 RPC、主动查单及关单 Worker、Outbox 与商户通知、响应式收银台均已编写阶段性代码。旧基线 CI #7 和包含扫码适配器的 CI #11 通过；最新提交的验收以 Actions 实际记录为准。

**开发阶段，禁止生产使用。** 全局支付开关已移除，支付由通道启停、商户授权、路由及额度控制；转账开关仍默认关闭；没有实际商户沙箱联调及资金闭环验收。不是完整可运营的支付平台。

## 本地开发
- [macOS / ServBay 一键调试](docs/servbay-development.md)：`./dev.sh start|stop|status`，直接使用本地 MySQL，无需 Docker 数据库。
- [项目总体完成度与剩余开发任务清单](docs/PROJECT_STATUS.md)：当前唯一项目进度基线及后续迭代顺序
- [运行手册](docs/admin-development.md)：数据库、独立账号、密钥、服务启动
- [系统配置中心 V2](docs/system-config-v2.md)：可选 MinIO、加密配置、保存后按需生效
- [支付开发与 API](docs/payment-development.md)
- [架构](docs/architecture.md)
- [UI 原型实现清单](docs/ui-pages.md)
- [测试计划](docs/test-plan.md)

无旧协议兼容、历史数据迁移、收款流水监听及独立审计中心。金额使用整数最小货币单位；禁止提交真实密钥。
