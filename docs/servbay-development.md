# macOS + ServBay 本地开发

## 前置环境

在 ServBay 中启用 MySQL 8.0（项目 CI 使用 8.0.46；8.4 可尝试，尚未做兼容验收）、Go 1.26.x、Node.js 24，配置 ServBay CLI，使 go、node、npm、mysql 可用。不要使用 MariaDB 代替 MySQL。MySQL 必须是专用本地开发实例，脚本使用固定的 mpay_* schema 名称，不允许连接远程数据库；不要与其他项目共享这些库。既有数据库先备份。

Admin API 强制依赖 S3 对象存储主/备 bucket 和 ClamAV；启动前需在 ServBay 启用 MinIO（或者单独运行本地 S3 服务），另行安装和启动本地 ClamAV clamd，确保病毒库已更新、TCP 监听 127.0.0.1:3310。MinIO 默认 API 端口 9000（非控制台 9001），以实际配置为准。需具有创建 bucket、配置版本控制/生命周期及读写对象的权限。凭证上传仍要求服务器端加密能力（AES256 等），不能通过本脚本绕过；必要时配置本地 KMS。Redis 不是当前 Go 进程的启动依赖，本脚本不管理 Redis。

## 启动 / 停止 / 状态

```bash
cp deploy/dev/servbay.env.example .env.servbay
chmod 600 .env.servbay
# 编辑 .env.servbay，填写本地 MinIO access key / secret key 和实际端口
./dev.sh start
./dev.sh status
./dev.sh stop
```

首次启动会静默提示 ServBay MySQL root 密码，从 ServBay 控制面板获取。也可在仅本地使用的 .env.servbay 中设置 GOPAY_DEV_ROOT_PASSWORD；建议不保存 root 密码。配置文件为可信 Bash 语法，字符串含特殊字符时请正确引用。脚本用临时 0600 MySQL client option file 运行原迁移检查，退出时删除。每次启动校验迁移记录和 checksum，并创建/复用五个最小权限 RPC 数据库用户（包含 ledger），不会自动重置已有用户密码；密钥只在不存在时生成，务必备份已有 secrets。

默认启动 13 个 GoPay 进程：system/merchant/channel/ledger/trade RPC、Admin API、Payment API、交易 Worker、Ledger settlement worker、SLA worker、EOD、evidence monitor、Vite。管理与商户/收银台共用 Vite 多页面入口；服务均使用 loopback。ServBay 依赖由 ServBay 或用户管理，stop 不关闭 MySQL、MinIO、ClamAV，不删除数据、密钥或日志。

| 入口 | 地址 |
|---|---|
| Admin | http://127.0.0.1:5173/admin/ |
| Merchant | http://127.0.0.1:5173/merchant/ |
| Cashier | http://127.0.0.1:5173/cashier/ |
| Admin API | http://127.0.0.1:8080/health/live |
| Payment API | http://127.0.0.1:8081/health/live |
| Ledger SLA | http://127.0.0.1:9091/healthz |
| Evidence monitor | http://127.0.0.1:9092/healthz |

RPC 端口 9101–9105、9113、9114；Vite 5173。端口冲突直接报错，不杀其他应用。状态检查包含 PID、启动时间、命令、端口归属及可用的 HTTP 健康接口；无监听端口的 Worker 只能检测进程存活，不等于业务就绪。证据监控首次检查可能暂为 UNREADY，请查看日志。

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
- 不自动打开 payment.enabled / transfer.enabled，不自动配置真实支付渠道；已有数据库的配置原样保留。只使用测试数据和本地测试凭据。真实支付、出款、账务验收另行执行。
- 运行状态属于本机，不等价于生产就绪；ServBay 的实际安装、权限及依赖需在你的 Mac 上验证。

ServBay 文档：[命令行工具](https://support.servbay.com/zh-CN/basic-usage/command-line-support)、[MySQL 连接信息](https://support.servbay.com/zh-CN/database-management/getting-started/database-account-and-connection-info)。
