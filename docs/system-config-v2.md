# GoPay 系统配置中心 V2（无病毒扫描依赖）

本轮在 main 基线 57613d4 开发；不打开 payment.enabled 或 transfer.enabled，不改变资金业务。系统为全新无历史业务数据。本方案不做扫描状态兼容、不增加配置表、无配置草稿和发布流程。

## 数据与接口
Migration 031 移除 ledger_reconciliation_case_evidence.scan_status、scanned_at，保留 retention_until；原 016 checksum 不变。迁移可在空库直接执行，不需重置数据库。新配置 storage.settings 是 sys_config 的单个 JSON 记录（主备、启用状态、加密模式、保留天数、监控间隔），避免主备参数部分更新；version 仅用于 CAS 防止并发覆盖，UI 不展示版本。默认关闭，凭据为空，主/备 bucket 不同，保留 2555 天、周期 300 秒。
- config.list 排除含密钥的配置记录；普通单项/批量更新不允许直接写 storage.settings。
- config.storage.get/save 为脱敏读和结构化直接保存；config.storage.test 测试当前表单（不保存、不修改生命周期），要求已存在 bucket。config.storage.status 返回最近监控状态。
- system:config:storage:read/write/test 分别授权；配置变更应用日志记录操作者 ID，不打印参数。
- System RPC 从 GOPAY_CONFIG_ENCRYPTION_KEY 加载 32 字节 Base64 主密钥；Access Key/Secret Key 分别使用 AES-256-GCM、随机 nonce、字段专属 AAD。留空不修改。无数据库新增表，也无明文或密文回显。密钥不可丢失或自动重新生成。
- 专用 runtime 监听 127.0.0.1:9115，使用独立 secrets/storage-runtime.key；普通 System RPC 和 Admin HTTP 都不提供运行期明文接口。该隔离针对当前同机拓扑，跨主机生产仍需 mTLS/网络 ACL/独立进程身份与密钥文件访问控制。

## 按需生效
每次文件上传/下载开始前，Admin API 通过专用 RPC 获取最新快照；相同连接与存储策略复用客户端，变化时重建，已有请求持有原快照。关闭、读取失败或新配置初始化失败时返回 503，不回退旧配置。Monitor 保持运行，每轮按同样方式读取配置；关闭时 DISABLED（健康 HTTP 200），启用后显示 READY/PENDING/UNAVAILABLE。状态是最近检查结果，不等同于刚保存配置的连通性。

部署白名单 GOPAY_STORAGE_ALLOWED_ENDPOINTS 只允许预设精确 origin（默认 http://127.0.0.1:9000）；HTTP 仅字面回环地址，生产使用 HTTPS，禁用重定向及代理，生产另限制 DNS/网络出口。变更白名单本身需要部署操作。已经启用的存储更换 endpoint/bucket 必须先关闭，等待在途文件请求结束，迁移并校验对象，再确认位置变更。程序不会自动迁移或删除旧对象；没有历史数据时直接设置即可。保留期限修改会应用生命周期策略，须审慎缩短。

## Web
Admin 系统管理 / 系统配置保留原绿色主题：基础、支付、安全、通知、对象存储、存储策略、服务监控。对象存储主备独立配置，备份可继承主凭据；三个存储分类一次保存原子配置，支持读取和测试，不出现发布及版本历史。ServiceHealth 增加存储状态，DISABLED 不计故障。其他两端不改变。

## 文件安全
不提供恶意文件检测。保留 RBAC、文件名/大小/内容类型限制、随机对象键、私有 bucket、AES256/SSE-KMS、主备同步、SHA-256、附件下载与 nosniff/CSP sandbox。不得把文件内容识别或哈希当成病毒检测。财务凭证限制 50 MiB，通用文件限制 10 MiB。跨服务登记结果不确定时保留对象等待核对，不误删可能已登记的文件。孤儿对象治理仍需后续完善。

## 本地开发
见 servbay-development.md。仅 Go 1.26、Node 24、MySQL 8.0 必须；MinIO 按需安装。旧 .env.servbay 需增加主密钥并删去无效的旧存储/扫描变量。运行 create-keys.sh 初始化独立 runtime key（dev.sh 会调用）。密钥和已有数据库都不要覆盖、重置。启动/停止/状态参数保持原样；无需 Redis 或 Docker 数据库。

## 验收
本轮新增配置校验、加密/脱敏/字段 AAD、MySQL 持久化/CAS、运行期 RPC 隔离、预览不保存、热加载/关闭/失败不回退、监控状态、脚本冒烟及迁移检查。必须对本分支手动运行 GoPay CI（Go build/race、MySQL migration runner、Web test/build），另在 Mac + ServBay 验收无 MinIO 启动、配置连接、文件上传下载、换密钥、禁用及恢复。真实 MinIO SSE/KMS、独立备份恢复和真实渠道资金闭环仍待本地实测。本轮提交不代表上述测试已经执行通过。

### 已执行的独立单元测试

本轮在 Linux 独立临时目录执行以下测试，源码及测试文件的 Git blob SHA 与工作分支逐一一致：
- Go 1.23.2（仅依赖标准库的 pkg/storageconfig）：go test -race -v ./pkg/storageconfig，2 个用例通过。
- Node 22.16.0（仅纯 TypeScript 表单逻辑）：node --experimental-strip-types --test web/tests/storageForm.test.ts，3 个用例通过。

当前容器无法解析 github.com，无法克隆完整仓库；上述是隔离单元测试，不是项目要求的 Go 1.26 / Node 24 完整 CI。加密持久化 MySQL 集成、runtime ACL、上传下载、监控和脚本测试已写入 CI 范围，仍待手动执行。不得将其标为通过。
