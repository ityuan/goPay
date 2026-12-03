# GoPay 管理后台、Ledger 调账及 SLA 开发手册

目标 Go 1.26.x / Node 24 / MySQL 8.0.46。所有服务仍处于开发/集成验证阶段，禁止直接用于生产收款。

## 本地依赖启动

    cp .env.example .env
    # 修改数据库、Redis、MinIO 凭据；开发凭据不得用于生产。
    docker compose -f compose.yaml -f compose.dev.yaml up -d mysql redis minio clamav
    bash deploy/dev/migrate.sh
    bash deploy/dev/provision-db.sh
    bash deploy/dev/create-keys.sh
    go mod tidy

Migration 018 为当前最新迁移。MinIO 和 ClamAV 端口仅绑定到 127.0.0.1；ClamAV 首次启动需要完成病毒库更新后才能接受凭证上传。

## 服务启动

每个服务单独启动：

    bash deploy/dev/run-rpc.sh system
    bash deploy/dev/run-rpc.sh merchant
    bash deploy/dev/run-rpc.sh channel
    bash deploy/dev/run-rpc.sh trade
    bash deploy/dev/run-rpc.sh ledger
    bash deploy/dev/run-admin-api.sh
    bash deploy/dev/run-ledger-sla-worker.sh
    bash deploy/dev/run-evidence-storage-monitor.sh
    bash deploy/dev/run-ledger-eod.sh
    go run ./cmd/payment-api
    go run ./cmd/worker

前端：进入 web 目录执行 npm install 和 npm run dev，浏览器访问 Vite 本地地址。

Admin API 启动时会检查并初始化主/备 S3 bucket、版本控制和生命周期策略；没有 S3 主备桶或 GOPAY_CLAMAV_ADDR 时启动失败。凭证上传在病毒扫描不可用时 fail-closed。

## 凭证对象存储

- GOPAY_S3_ENDPOINT / GOPAY_S3_BUCKET 是主存储。
- GOPAY_S3_BACKUP_ENDPOINT / GOPAY_S3_BACKUP_BUCKET 是备份存储；备份端点、区域和凭据可独立配置。未设置备份端点/凭据时开发环境回退到主端点/凭据，但使用不同 bucket。
- 每次上传同步写入主、备对象，并通过 HEAD 校验长度及 SHA-256 元数据；任一副本失败会触发清理并拒绝登记。
- Bucket 开启版本控制；生命周期对当前对象和非当前版本应用保留期限，默认 2555 天（约七年），可通过 GOPAY_EVIDENCE_RETENTION_DAYS 配置，范围 365–36500 天。
- ClamAV 使用 INSTREAM 协议扫描文件；只有 CLEAN 才登记到 Ledger。下载先从主对象读取，若主对象不可用或完整性不符则尝试备份对象，并再次校验长度和 SHA-256。
- MinIO 单节点开发环境的两个 bucket 不是物理隔离备份。生产必须配置独立账号/端点、独立故障域或异地 S3、服务端加密、访问审计、恢复演练和生命周期审批；不要仅依赖同一 MinIO 节点的双 bucket。

## 案件 SLA 与运营报表

Migration 016 创建 SLA policy 和 alert outbox，默认在案件最近一次活动后 60 分钟预警、24 小时升级。cmd/ledger-sla-worker 周期扫描未解决案件，按案件版本和级别生成唯一告警；Webhook 使用 Idempotency-Key 和可选 HMAC X-GoPay-Signature，失败指数退避，最多十次后进入 DEAD。未设置 GOPAY_ALERT_WEBHOOK_URL 时告警保留在 outbox，不会假报已送达。

案件后台显示实时积压指标及最多 90 天日汇总：新增、已解决、待审批、超时数和平均解决时长。调账后台显示待审批、已过账数量、过账总额、冲正数和最老待处理时长。

## Ledger 调账与冲正

RPC 通过 Admin Gateway 的 System authorize 和 ledger:adjustment:* RBAC，Gateway 覆盖客户端 actor_id/permissions。接口包括：
- ledger.adjustment.create/list/get/update
- ledger.adjustment.submit/approve/reject/cancel
- ledger.adjustment.post
- ledger.adjustment.report

人工调账必须至少两行、币种一致、借贷严格平衡，金额单位为最小货币单位整数。账户必须存在、启用且币种一致。Maker 不能批准自己的申请；提交后按版本锁定。拒绝后只有人工调账可修改并重新提交；冲正分录不可编辑。

全额冲正从源 Journal 自动生成逐行反向分录，原 Journal 必须仍为 POSTED；同一源 Journal 只允许一个未取消的冲正申请。执行时在单个 MySQL 事务内锁申请、源 Journal 和按 account_id 升序排列的账户，复核状态/版本/币种/平衡、写入 Journal/Entry、更新账户累计额、将源 Journal 标记 REVERSED、更新申请和追加审计事件。Journal 幂等键为 adjustment_no 派生值，重复执行不会生成第二笔 Journal。

## 并发与验收

CI 通过 GOPAY_TEST_ADMIN_DSN 对 MySQL 8 执行 Ledger 集成测试，包括双人审批、并发重复过账、唯一 Journal、账户累计额与 Journal 平衡、全额冲正镜像和重复冲正拒绝。对象存储单元测试覆盖 SigV4 请求、主备同步写、备份读取回退和 ClamAV INSTREAM 协议。

正式启用前还需完成生产 S3/KMS 配置、备份恢复演练、ClamAV 病毒库更新监控、Webhook 告警接收端部署、会计期间/关账规则评审及真实并发压测。所有金额调整仍必须保留审批与审计轨迹。


## 生产化财务控制（Migration 017）

- S3 上传支持 SSE-S3（AES256）或 SSE-KMS（aws:kms）；生产主备建议使用不同 Region/账号和独立 KMS CMK。配置 GOPAY_S3_ENCRYPTION/GOPAY_S3_KMS_KEY_ID 与 GOPAY_S3_BACKUP_ENCRYPTION/GOPAY_S3_BACKUP_KMS_KEY_ID，密钥通过 Secret Manager 注入。
- evidence-storage-monitor 每五分钟验证主备对象写入、主对象读取、备份独立读取、SHA-256、ClamAV VERSION 数据库年龄（72 小时阈值）和 INSTREAM 扫描；Prometheus 默认 127.0.0.1:9092。
- Ledger 调账金额达到 ledger_adjustment_control_policy.high_value_threshold 时需要额外 ledger:adjustment:approve:high-value 权限。科目权限由 ledger_adjustment_account_policy 控制；默认权益、收入、费用科目需要各自权限。
- ledger_accounting_period 支持按月创建、关账和受控重开；每次调账过账都在事务内锁定当前 OPEN 期间，关账期间禁止过账。
- ledger-eod 每日 23:55 UTC 按币种生成日终试算平衡快照；必须将 GOPAY_EOD_TIMEZONE 与 MySQL 会计时区保持一致。报表接口读取快照，借贷不平衡时快照为 FAILED。
- ledger.adjustment.audit-export 导出最多 90 天、5000 条审计事件 CSV，并防止电子表格公式注入。
- 详细配置、权限矩阵、恢复演练和生产门槛见 docs/production-controls.md。
