# GoPay 生产化控制与运维手册（Migration 017）

本文件描述可部署的生产化控制代码。提交代码不会自动创建 AWS 资源、授予 KMS 权限或启动生产 worker；云端凭证、密钥 ARN、网络访问策略和审批人必须由环境管理员配置。

## 1. S3 / MinIO 生产配置

生产主备必须使用不同故障域，推荐主存储和备份存储位于不同 AWS 账号/Region，使用独立 IAM Role、bucket 和 KMS CMK。不要把两个 bucket 放在同一 MinIO 节点上当作灾备。

必需配置：
- GOPAY_S3_ENDPOINT、GOPAY_S3_REGION、GOPAY_S3_BUCKET、GOPAY_S3_ACCESS_KEY、GOPAY_S3_SECRET_KEY
- GOPAY_S3_BACKUP_ENDPOINT、GOPAY_S3_BACKUP_REGION、GOPAY_S3_BACKUP_BUCKET、GOPAY_S3_BACKUP_ACCESS_KEY、GOPAY_S3_BACKUP_SECRET_KEY
- GOPAY_S3_ENCRYPTION=aws:kms、GOPAY_S3_KMS_KEY_ID
- GOPAY_S3_BACKUP_ENCRYPTION=aws:kms、GOPAY_S3_BACKUP_KMS_KEY_ID
- GOPAY_S3_USE_TLS=true、GOPAY_S3_BACKUP_USE_TLS=true

S3 上传对每个对象签名并发送 SSE-KMS headers。主备 KMS key 可以不同；对应 IAM principal 需要最小化的 s3:PutObject/GetObject/DeleteObject、s3:ListBucket（运维所需）以及 kms:GenerateDataKey、kms:Decrypt 权限。KMS key policy 还需允许 bucket 所在账号/角色使用密钥。凭证必须从 Secret Manager 注入，不要提交到 .env、CI 或仓库。

Bucket 启用版本控制、当前对象/非当前版本保留和未完成分段上传清理。默认保留 2555 天；实际期限须经法务、财务和数据保留政策审批。对象双写不是事务性跨云复制：任何部分失败都会返回错误并尽力清理，运维必须监控失败并进行定期对账。

## 2. 备份恢复与安全扫描监控

启动：
    bash deploy/dev/run-evidence-storage-monitor.sh

默认只监听 127.0.0.1:9092，可由 GOPAY_EVIDENCE_METRICS_ADDR 配置为受控私网地址。/healthz 在 S3 主/备写入、主对象读取、备份对象独立读取校验和 ClamAV 检查都成功时返回 200；/metrics 暴露 S3 健康、ClamAV 健康、病毒库年龄和最近成功检查时间。

监控器每五分钟写入一份临时健康对象，验证主备复制、SHA-256 和备份读取，再删除临时对象；ClamAV 通过 VERSION 检查签名数据库更新时间（超过 72 小时视为过期），并执行 INSTREAM 健康扫描。应将 /healthz 和指标接入 Prometheus/Alertmanager，并对健康失败、数据库过期、指标长期无更新报警。

恢复演练：每月从独立备份端点抽样读取真实凭证对象，核验对象长度/SHA-256、权限、KMS 解密和恢复授权；每季度在隔离环境恢复一组案件凭证并由审计人员确认。健康探针仅验证基础路径，不替代真实恢复演练。

## 3. 金额分级与科目权限

Migration 017 创建 ledger_adjustment_control_policy，默认阈值为 100,000,000 个最小货币单位（按币种需重新评估）。达到或超过阈值时，Checker 除 ledger:adjustment:approve 外，还必须拥有 ledger:adjustment:approve:high-value。

ledger_adjustment_account_policy 默认要求：
- ASSET、LIABILITY：普通调账权限。
- EQUITY：ledger:adjustment:account:equity。
- REVENUE：ledger:adjustment:account:revenue。
- EXPENSE：ledger:adjustment:account:expense。

Gateway 仅从可信管理员身份映射这些权限；浏览器提交的 permissions 不可信。上线前由财务负责人配置阈值及各科目权限，并测试不同角色。高金额阈值是每个币种的最小货币单位整数，不能把不同币种金额直接比较；多币种环境必须拆分阈值或补充统一基准币种换算控制。

## 4. 会计期间

Migration 017 自动创建当前月 OPEN 期间。管理员可通过：
- ledger.accounting-period.create：创建 YYYY-MM 期间（支持未来月份）
- ledger.accounting-period.close：关账
- ledger.accounting-period.reopen：经额外权限重新打开

Ledger 每次调账过账都会在事务内锁定当前日期所属 OPEN 期间；没有 OPEN 期间时拒绝过账。关账前必须先处理所有已批准但未过账的调账。关闭/重开都写入不可变控制事件。不要直接更新数据库状态绕过 API。

## 5. 日终试算平衡与审计导出

启动每日快照 worker：
    bash deploy/dev/run-ledger-eod.sh

默认每日 23:55 UTC 执行；GOPAY_EOD_TIME 和 GOPAY_EOD_TIMEZONE 必须与 MySQL CURDATE() 的会计时区一致。Worker 按币种分别生成账户累计借贷余额快照。借贷总额不平衡时快照状态为 FAILED 并返回错误，不得当作已关账报表。查询：
- ledger.trial-balance.snapshot（受控手动补跑，当日、单币种）
- ledger.trial-balance.report（读取快照）
- ledger.adjustment.audit-export（最多 90 天、最多 5000 条 CSV，包含操作者、动作、理由、版本、Journal 编号）

审计 CSV 会对潜在电子表格公式前缀做转义。正式报表还应由财务确认科目余额方向、外币折算、汇率来源、未达账项及会计期间规则。

## 6. SLA 与统一监控

ledger-sla-worker 默认监听 127.0.0.1:9091，提供 /healthz 和 Prometheus /metrics：告警 Outbox 各状态积压、Webhook 成功/失败总数和 SLA 扫描失败次数。将以下指标接入告警：
- PENDING / DEAD Outbox 持续增长
- Webhook 失败次数增加或告警投递延迟
- SLA 扫描失败、worker 健康检查失败
- S3 / ClamAV 健康检查失败或病毒库年龄超过 72 小时

两个指标端点默认只监听回环地址；生产环境应通过 sidecar/私网采集，不要暴露到公网。

## 7. 故障注入与验收

CI 的 MySQL 集成测试覆盖：
- 高金额调账缺少 elevated permission 时拒绝审批。
- 收入科目缺少科目权限时拒绝申请。
- Journal Entry 写入触发器注入失败，验证 Journal、账户余额、申请状态整体回滚。
- 清除故障后重试过账成功；模拟响应丢失后使用同一 request key 重试，仍返回同一 Journal。
- 人为反向锁定两个账户制造 InnoDB 死锁，确认数据库选择一个事务作为死锁牺牲者并释放锁。
- 将账户累计借方余额设为接近 BIGINT 上限，注入溢出过账并确认没有残留 Journal 或余额变更。
- 单币种日终快照、会计期间关账/重开、审计 CSV 导出。
- 金额累计溢出在提交前拒绝。

仍需在专用 MySQL 环境增加真实死锁/锁等待压力、网络中断、数据库 failover 和响应提交后断连演练。不得在生产库执行破坏性故障注入。

## 8. 生产启用门槛

1. 生产 S3 主备端点、KMS CMK、IAM 与生命周期规则由云平台团队审核。
2. 完成真实对象恢复演练、ClamAV 更新监控和告警接收端验收。
3. 财务批准金额阈值、科目权限、期间关账日历、外币和试算平衡口径。
4. 在预生产执行 MySQL 并发、死锁、故障转移和响应丢失测试。
5. 安全、财务和运维共同签署验收后，才允许启用生产调账权限。
