# GoPay

全新支付系统，Go 1.26 + Go-Zero + gRPC / MySQL 8.0.46 / Node 24 + Vue 3 + Naive UI。

## 当前阶段
P0/P1 起步：开发基础设施、服务健康入口、通道双层限额领域规则及 MySQL 预占/确认/释放事务、MySQL 初始表、前端通用限制表单、原型页面开发清单。真实支付、授权 API、RPC 生成及集成测试未完成；禁止生产使用。前端只演示编辑和校验，不发送支付请求或保存生产配置。

## 本地开发
- Go 1.26.x、Node 24.x、Docker Compose。
- cp .env.example .env，修改 DB/Redis 密码后运行 docker compose up -d mysql redis。
- go mod tidy && go test ./...；go run ./cmd/service -name admin-api（仅健康检查）。
- cd web && npm install && npm run dev（前端开发原型）。
- SQL 初始化脚本仅用于全新开发数据库；生产账号及版本迁移需另行配置。

设计与进度见 docs/architecture.md、docs/ui-pages.md。无历史数据迁移、旧 API 兼容、流水监听及独立审计中心。所有金额使用整数最小货币单位。
