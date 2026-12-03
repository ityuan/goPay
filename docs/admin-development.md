# 管理后台开发阶段运行手册

目标 Go 1.26.x / Node 24 / MySQL 8.0.46。尚未完成生产部署与真实支付。
在仓库根目录执行：
```bash
cp .env.example .env
# 修改开发数据库/Redis 密码。仅在本地开发电脑启动。
docker compose -f compose.yaml -f compose.dev.yaml up -d mysql redis
# 等待 mysql healthy 后执行（已初始化的开发库也需要执行新增 SQL）
bash deploy/dev/migrate.sh（包括新增 migration 004、005、006、007）
bash deploy/dev/provision-db.sh
bash deploy/dev/create-keys.sh
go mod tidy
```
首次安装（非公开 HTTP，输入密码不少于 12 字节）：
```bash
read -rs -p 'Initial admin password: ' password; echo
printf '%s\n' "$password" | bash deploy/dev/run-rpc.sh system -install admin
unset password
```
然后在八个终端分别执行：
```bash
bash deploy/dev/run-rpc.sh system
bash deploy/dev/run-rpc.sh merchant
bash deploy/dev/run-rpc.sh channel
bash deploy/dev/run-rpc.sh trade
go run ./cmd/admin-api
go run ./cmd/payment-api
go run ./cmd/ledger-rpc
go run ./cmd/worker\ngo run ./cmd/ledger-rpc\ngo run ./cmd/admin-api -ledger 127.0.0.1:9105 -ledger-key ./secrets/ledger.key -evidence-dir ./var/evidence
```
前端：cd web && npm install && npm run dev，浏览器访问 Vite 本地地址。
开发期 RPC 与 HTTP 均限制 loopback，使用私有挂载文件认证；跨主机部署必须升级 mTLS 与服务级 ACL。管理网关当前使用 Go 标准 HTTP 显式超时与限制，原 Go-Zero liveness 骨架保留；后续再统一 Go-Zero 生成式 API。RPC 为 gRPC + Protobuf BytesValue JSON envelope 过渡方案，未使用最终生成的强类型 protobuf。
管理员 JWT 存内存，不落 localStorage；会话数据库可撤销，管理员停用/修改密码时旧 token 失效。根管理员 CLI 一次创建，不能通过普通编辑停用；角色和管理员写入仅 root。MFA、根账号安全恢复、跨实例登录限流、TLS、配置密钥轮换尚待实现。
系统配置仅允许白名单写入；支付/转账开关及业务时区暂时锁定。商户 API Secret 只创建时返回一次，加密保存。轮换先创建新 Key，再停用旧 Key。通道配置只保存加密密文，修改时完整重录全部参数；官方扫码适配器代码已接入独立执行 RPC，但插件生产启用标志仍为 false；系统支付开关锁定。QuotaStore 支持执行快照与真实额度读写。当前只可在隔离测试中验证支付派发，不可生产收款。
\n案件凭证上传/下载由 admin-api 提供受控端点。开发环境文件保存在 `./var/evidence`，不得提交到 Git；该文件系统后端仅用于单机开发和集成测试。生产部署必须换成共享 S3/MinIO 存储并启用服务端加密、备份及病毒扫描。\n