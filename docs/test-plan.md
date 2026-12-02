# 当前测试与阻塞

目标环境 Go 1.26 / MySQL 8.0.46 / Node 24。当前提交未完成目标环境构建、依赖锁、端到端测试。
- Go: go mod tidy && go test -race ./...
- Web: cd web && npm install && npm run build
- MySQL 集成测试初稿已覆盖：两个商户竞争平台额度、相同 pay_no 重试、释放后迟到成功、确认重放、超额停止准入。待补充：同 pay_no 并发竞争、跨午夜未知保留、重复回调；交易时段切换；关单与成功并发；修改规则不清计数；同一通道在多个组不能绕过限额。
- 真实支付、退款、转账、通知任务默认未开放。QuotaStore 只供受信任域服务调用，不是公开 API。上游证据的认证与校验属于待开发的交易应用层。
- 依赖锁 go.sum / npm lockfile 待在可下载依赖的环境生成，须提交仓库。

第二阶段已加入 HTTP→真实 gRPC→MySQL 管理链路集成测试（GOPAY_TEST_ADMIN_DSN，仅一次性 CI 数据库）；覆盖安装、登录、RBAC、商户新增与修改、凭证生成与停用、通道配置/授权、平台与商户额度快照及退出。CI 加载 002_admin.sql 并执行 go build ./...、go test -race ./...、npm run build。新增支付状态机及 RSA 签名测试。尚未取得目标环境的通过记录，不得标记为已验收。
