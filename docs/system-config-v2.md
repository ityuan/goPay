# GoPay 系统配置中心 V2（无病毒扫描依赖）

本轮在 main 基线 57613d4 开发；不打开 payment.enabled 或 transfer.enabled，不改变资金业务。系统为全新无历史业务数据。本方案不做扫描状态兼容、不增加配置表、无配置草稿和发布流程。

## 数据与接口
Migration 031 移除 ledger_reconciliation_case_evidence.scan_status、scanned_at，保留 retention_until；原 016 checksum 不变。迁移可在空库直接执行，不需重置数据库。新配置 storage.settings 是 sys_config 的单个 JSON 记录（主备、启用状态、加密模式、对账凭证保留天数、监控间隔），避免主备参数部分更新；version 仅用于 CAS 防止并发覆盖，UI 不展示版本。默认关闭，凭据为空，主/备 bucket 不同，保留 2555 天、周期 300 秒。
- config.list 排除含密钥的配置记录；普通单项/批量更新不允许直接写 storage.settings。
- config.storage.get/save 为脱敏读和结构化直接保存；config.storage.test 测试当前表单（不保存、不修改生命周期），要求已存在 bucket。config.storage.status 返回最近监控状态。
- system:config:storage:read/write/test 分别授权；配置变更应用日志记录操作者 ID，不打印参数。
- System RPC 从 GOPAY_CONFIG_ENCRYPTION_KEY 加载 32 字节 Base64 主密钥；Access Key/Secret Key 分别使用 AES-256-GCM、随机 nonce、字段专属 AAD。留空不修改。无数据库新增表，也无明文或密文回显。密钥不可丢失或自动重新生成。
- 专用 runtime 监听 127.0.0.1:9115，使用独立 secrets/storage-runtime.key；普通 System RPC 和 Admin HTTP 都不提供运行期明文接口。该隔离针对当前同机拓扑，跨主机生产仍需 mTLS/网络 ACL/独立进程身份与密钥文件访问控制。

## 按需生效
每次文件上传/下载开始前，Admin API 通过专用 RPC 获取最新快照；相同连接与存储策略复用客户端，变化时重建，已有请求持有原快照。关闭、读取失败或新配置初始化失败时返回 503，不回退旧配置。Monitor 保持运行，每轮按同样方式读取配置；关闭时 DISABLED（健康 HTTP 200），启用后显示 READY/PENDING/UNAVAILABLE。状态是最近检查结果，不等同于刚保存配置的连通性。

部署白名单 GOPAY_STORAGE_ALLOWED_ENDPOINTS 只允许预设精确 origin（默认 http://127.0.0.1:9000）；HTTP 仅字面回环地址，生产使用 HTTPS，禁用重定向及代理，生产另限制 DNS/网络出口。变更白名单本身需要部署操作。已经启用的存储更换 endpoint/bucket 必须先关闭，等待在途文件请求结束，迁移并校验对象，再确认位置变更。程序不会自动迁移或删除旧对象；没有历史数据时直接设置即可。对账凭证保留期限修改会应用于 `reconciliation/` 对象生命周期，须审慎缩短。`healthcheck/` 探针版本 1 天后清理；通用文件 `files/` 目前没有自动过期及数据库目录清理流程，不受该保留期限控制。

## Web
Admin 系统管理 / 系统配置保留原绿色主题：基础、支付、安全、通知、对象存储、存储策略、服务监控。对象存储主备独立配置，备份可继承主凭据；三个存储分类一次保存原子配置，支持读取和测试，不出现发布及版本历史。ServiceHealth 增加存储状态，DISABLED 不计故障。其他两端不改变。

## 文件安全
不提供恶意文件检测。保留 RBAC、文件名/大小/内容类型限制、随机对象键、AES256/SSE-KMS、主备同步、SHA-256、附件下载与 nosniff/CSP sandbox。生产 Bucket 必须由运维预先确认无匿名读取/列举权限；当前应用不会自动设置或验证 Bucket Public Access Block / 公共访问策略。不得把文件内容识别或哈希当成病毒检测。财务凭证限制 50 MiB，通用文件限制 10 MiB。跨服务登记结果不确定时保留对象等待核对，不误删可能已登记的文件。孤儿对象治理仍需后续完善。

## 本地开发
见 servbay-development.md。仅 Go 1.26、Node 24、MySQL 8.0 必须；MinIO 按需安装。旧 .env.servbay 需增加主密钥并删去无效的旧存储/扫描变量。运行 create-keys.sh 初始化独立 runtime key（dev.sh 会调用）。密钥和已有数据库都不要覆盖、重置。启动/停止/状态参数保持原样；无需 Redis 或 Docker 数据库。

## 验收
CI #108（Commit `4d1227cb4ca8f2f38818faadfb7551ff660a12b5`）、CI #109（Run ID `47396182622`）及 CI #110（Run ID `47399436891`，Commit `7e05fe7e65cf232e9461d1651aceb84e5e79829e`）的 Go、MySQL Migration Runner、Web 三个 Job 均通过。CI #109 后的审查修复了 S3 生命周期配置覆盖问题：读取并保留 Bucket 原有非 GoPay 规则及顶层扩展，只替换 GoPay 自有规则；对可能缩短 `reconciliation/` 或 `healthcheck/` 保留期限的全局/重叠规则 fail closed；并补强仅配置备份凭据时的存储位置变更保护。CI #110 后的最终审查又发现 Tag-only 生命周期规则可绕过前缀冲突检查，现已改为任何全局、Tag-only 或重叠前缀规则均 fail closed，并增加对应测试。最新修复发生在 CI #110 之后，须在当前 PR 最新 head 上执行 CI #111。另需在 Mac + ServBay 验收无 MinIO 启动、真实 MinIO 配置连接、文件上传下载、换密钥、禁用及恢复。真实 MinIO SSE/KMS、Bucket 公共访问策略、独立备份恢复和真实渠道资金闭环仍待本地/预生产实测。

### 已执行的独立单元测试

本轮在 Linux 独立临时目录执行以下测试，源码及测试文件的 Git blob SHA 与工作分支逐一一致：
- Go 1.23.2（仅依赖标准库的 pkg/storageconfig）：go test -race -v ./pkg/storageconfig，2 个用例通过。
- Node 22.16.0（仅纯 TypeScript 表单逻辑）：node --experimental-strip-types --test web/tests/storageForm.test.ts，3 个用例通过。

上述独立测试使用 Go 1.23.2 / Node 22，仅为早期隔离单元测试；完整 Go 1.26 / Node 24 验证以 CI #108 为准。
