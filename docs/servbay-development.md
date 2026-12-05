# macOS + ServBay 本地开发

## 前置环境

在 ServBay 中启用 MySQL 8.0（项目 CI 使用 8.0.46；8.4 可尝试，尚未做兼容验收）、Go 1.26.x、Node.js 24，配置 ServBay CLI，使 go、node、npm、mysql 可用。不要使用 MariaDB 代替 MySQL。MySQL 必须是专用本地开发实例，脚本使用固定的 mpay_* schema 名称，不允许连接远程数据库；不要与其他项目共享这些库。既有数据库先备份。

只需 Go、Node.js 和 MySQL 即可启动核心系统。MinIO 是可选的附件存储；启用时在 ServBay 或其他本地 S3 服务启动 API 端口（通常 9000，不是控制台 9001），再进入 Admin → 系统管理 → 系统配置 → 对象存储填写主备 Bucket 与访问凭据。服务端加密（AES256 或 aws:kms）、主备双写和 SHA-256 仍为必需。系统不提供恶意文件检测，仅授权运营人员上传。Redis 不是本启动器的强制依赖。

## 启动 / 停止 / 状态

```bash
cp deploy/dev/servbay.env.example .env.servbay
chmod 600 .env.servbay
# 生成一次并将结果填入 GOPAY_CONFIG_ENCRYPTION_KEY，勿重复生成
openssl rand -base64 32
# 编辑 .env.servbay，填写加密密钥及实际 MySQL 端口
./dev.sh start
./dev.sh status
./dev.sh stop
```

首次启动会静默提示 ServBay MySQL root 密码，从 ServBay 控制面板获取。也可在仅本地使用的 .env.servbay 中设置 GOPAY_DEV_ROOT_PASSWORD；建议不保存 root 密码。配置文件为可信 Bash 语法，字符串含特殊字符时请正确引用。脚本用临时 0600 MySQL client option file 运行原迁移检查，退出时删除。每次启动校验迁移记录和 checksum，并创建/复用五个最小权限 RPC 数据库用户（包含 ledger），不会自动重置已有用户密码；密钥只在不存在时生成，务必备份已有 secrets。

默认启动 13 个 GoPay 进程：system/merchant/channel/ledger/trade RPC、Admin API、Payment API、交易 Worker、Ledger settlement worker、SLA worker、EOD、evidence monitor、Vite。管理与商户/收银台共用 Vite 多页面入口；服务均使用 loopback。ServBay 依赖由 ServBay 或用户管理，stop 不关闭 MySQL 或 MinIO，不删除数据、密钥或日志。

| 入口 | 地址 |
|---|---|
| Admin | http://127.0.0.1:5173/admin/ |
| Merchant | http://127.0.0.1:5173/merchant/ |
| Cashier | http://127.0.0.1:5173/cashier/ |
| Admin API | http://127.0.0.1:8080/health/live |
| Payment API | http://127.0.0.1:8081/health/live |
| Ledger SLA | http://127.0.0.1:9091/healthz |
| Evidence monitor | http://127.0.0.1:9092/healthz |

RPC 端口 9101–9105、9113、9114、9115（专用存储 RPC）；Vite 5173。端口冲突直接报错，不杀其他应用。状态检查包含 PID、启动时间、命令、端口归属及可用的 HTTP 健康接口；无监听端口的 Worker 只能检测进程存活，不等于业务就绪。对象存储关闭时监控待机，/healthz 返回 DISABLED（200）；启用但不可用时状态为 UNREADY，不影响其他服务。

## 初始化管理员（仅全新库）

启动后在仓库根目录执行（已有管理员不重复安装）：

```bash
bash -c 'set -a; . secrets/system.db.env; set +a; read -r -s -p "Initial admin password: " p; printf "\n" >&2; printf "%s\n" "$p" | bin/dev/system-rpc -install admin'
```

使用数据库实际端口；若后续更改 DB_PORT，请同步已有 secrets/*.db.env 中的端口供单独运行命令使用。密码不写入命令历史。

### 可选：本地开发固定账号 SQL

仅在隔离、全新开发库中，完成全部迁移后，可不使用上面的 CLI 安装方式，改为手动执行：

```bash
mysql --protocol=TCP -h 127.0.0.1 -P 3306 -u root -p < deploy/dev/seed-admin.sql
```

端口按 ServBay 实际 MySQL 配置调整。开发运营端账号为 `admin`，密码为 `admin123456`。SQL 保存的是系统兼容的 Argon2id 哈希，并同步安装标记；已有管理员或已安装的库会跳过，不会重置密码、权限或 MFA。

此固定密码公开且不足系统正常设置密码的 12 字节下限，仅供本地测试。SQL 不属于自动 migration，也不会由 `dev.sh start` 自动运行；生产、共享测试环境必须使用上面的 CLI 初始化独立强密码。不要将已知默认账号暴露到网络。

## 调试及限制

- 每个进程日志在 .gopay-dev/logs/<服务>.log；Go 二进制位于 bin/dev/。
- Go 代码修改后执行 stop 再 start 重新构建；Vue 由 Vite HMR 热更新。
- 如果启动失败，已启动的本项目进程会按反向依赖顺序停止；数据库迁移和账号创建不会回滚。停止使用 SIGTERM，不强杀长时间未退出进程；可查看日志并再次 stop。
- start/stop 通过目录锁串行执行。如果脚本遭 SIGKILL 造成残留锁，先核实 .gopay-dev/lock/pid 对应的脚本已退出，再手工删除锁目录。
- payment.enabled 已移除；不自动打开 transfer.enabled，不自动配置真实支付渠道；已有数据库的配置原样保留。只使用测试数据和本地测试凭据。真实支付、出款、账务验收另行执行。
- 运行状态属于本机，不等价于生产就绪；ServBay 的实际安装、权限及依赖需在你的 Mac 上验证。

ServBay 文档：[命令行工具](https://support.servbay.com/zh-CN/basic-usage/command-line-support)、[MySQL 连接信息](https://support.servbay.com/zh-CN/database-management/getting-started/database-account-and-connection-info)。

## 系统配置中心 V2

- 配置密钥仅 System RPC 使用，必须长期保存及备份。新增 secrets/storage-runtime.key 由 create-keys.sh 生成，独立于普通 RPC 密钥。
- 已有 .env.servbay 不会被模板覆盖；请自行补充 GOPAY_CONFIG_ENCRYPTION_KEY（生成一次），移除无效的旧 S3/扫描环境变量。没有业务数据时直接在后台填写 MinIO 配置即可。
- 对象存储地址必须在 GOPAY_STORAGE_ALLOWED_ENDPOINTS 中（默认 http://127.0.0.1:9000）；后续在允许范围内修改运行配置无需重启。改变部署网络白名单或主密钥本身属于部署操作，不能热更新。
- 测试连接需要已存在的主备 bucket，执行临时对象双写、独立读取及删除。保存本身不要求连接通过；下一次文件操作或监控会尝试初始化 bucket 和策略。
- 详见 [系统配置中心 V2](system-config-v2.md)。
