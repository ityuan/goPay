# 对账差异处理与人工审批设计

## 目标

在现有 `ledger.reconcile.run/list/items` 只负责识别和记录差异的基础上，增加可审计的差异处理流程。第一阶段只管理差异案件、调查记录和审批，不自动修改原始 Journal、余额或对账结果。

## 现有边界

- 对账运行及明细是事实快照；创建后不得因人工处理而改写原始金额、外部引用、匹配状态或请求指纹。
- 差异处理不能直接更新 `ledger_journal`、`ledger_entry` 或账户累计额。
- 任何账务更正必须通过独立、幂等、可追溯的 Ledger 调整/冲正能力；本阶段不实现自动冲正。
- 账单原始文件及凭证不应存入数据库大字段；数据库保存受控对象存储引用、SHA-256、文件名、大小和上传者。

## 差异案件生命周期

建议状态：

1. `OPEN`：系统从对账差异创建案件。
2. `INVESTIGATING`：经办人已认领并调查。
3. `PENDING_APPROVAL`：经办人提交处理建议，等待独立审批人。
4. `APPROVED`：审批通过，允许执行被批准的非账务操作或后续账务更正流程。
5. `REJECTED`：审批拒绝，案件回到 `INVESTIGATING`，必须记录拒绝理由。
6. `RESOLVED`：处理完成，必须填写处理类型、说明及关联凭证/外部工单。
7. `REOPENED`：已解决案件因新证据重新打开，保留完整历史。

状态转换必须由服务端校验，不接受客户端直接指定任意目标状态。每次转换均写入不可变审计事件。

## 案件来源与幂等

- 每个案件唯一关联 `run_no + reconciliation_item_id`；同一差异重复触发创建时返回已有案件。
- 对账项目必须属于指定 run；只允许对非 `MATCHED` 项创建案件。
- 案件保存来源快照：事件类型、外部引用、支付号、预期金额、实际金额、币种及原始差异状态。
- 如果后续重新运行对账，不覆盖旧案件；可通过显式关联建立新旧案件关系。

## 数据模型建议

### `ledger_reconciliation_case`

- `id`：主键
- `case_no`：全局唯一案件号
- `run_no`、`reconciliation_item_id`：来源及唯一约束
- `channel_id`、`statement_date`、`event_type`、`external_ref`、`pay_no`
- `expected_amount`、`actual_amount`、`currency`、`source_state`
- `status`、`assignee_id`、`resolution_type`、`resolution_note`
- `created_at`、`updated_at`、`resolved_at`

### `ledger_reconciliation_case_event`

追加写入的状态及操作历史：案件号、动作、前后状态、操作者、理由、请求指纹、创建时间。应用层禁止 UPDATE/DELETE。

### `ledger_reconciliation_case_evidence`

记录凭证元数据：案件号、对象存储 key、原文件名、MIME、字节数、SHA-256、上传者、创建时间。对象存储访问必须经授权签名 URL；不能接受任意外部 URL 作为可信凭证。

### `ledger_reconciliation_case_approval`

记录审批决定、审批人、决定理由、提交版本及时间。审批人不得与提交审批的经办人相同；同一审批版本只能产生一个有效决定。

## 权限与职责分离

- 查询案件、认领案件、提交调查记录、上传凭证、提交审批、审批、驳回、重新打开分别定义权限。
- maker-checker：提交审批的用户不能审批自己的申请。
- 审批时必须校验案件版本，防止调查内容在审批期间被修改。
- 已解决案件不可直接编辑；只能通过 `REOPENED` 重新打开并新增事件。
- 内部 RPC 必须继续使用现有 HMAC 服务间鉴权，不暴露给商户开放 API。

## 第一阶段 RPC 草案

- `ledger.reconcile.case.create-from-item`
- `ledger.reconcile.case.list`
- `ledger.reconcile.case.get`
- `ledger.reconcile.case.assign`
- `ledger.reconcile.case.add-note`
- `ledger.reconcile.case.submit-approval`
- `ledger.reconcile.case.approve`
- `ledger.reconcile.case.reject`
- `ledger.reconcile.case.resolve`
- `ledger.reconcile.case.reopen`
- `ledger.reconcile.case.events`

每个写操作都需要幂等请求标识、操作者身份、版本校验和审计事件。RPC 仅在内部 Ledger 服务使用。

## 实施顺序

1. Migration：创建案件、事件、审批、凭证元数据表及唯一键/索引。
2. 领域状态机：实现允许的状态转换、乐观锁版本、maker-checker 校验。
3. RPC：先实现创建、查询、认领、备注、审批和解决；凭证只实现元数据登记接口。
4. 测试：MySQL 集成测试覆盖重复创建、非法状态转换、并发审批、越权、自己审批自己、版本冲突、重开及审计完整性。
5. 运维：补充案件积压、待审批时长和超时未处理差异的查询指标。

## 验收标准

- 同一对账差异重复创建只产生一个案件。
- 原始对账运行和 Journal 不会因案件处理而被修改。
- 未授权用户不能执行状态变更。
- 经办人与审批人必须不同。
- 并发审批最多一个决定成功。
- 所有成功和失败的业务状态变更均可通过审计事件追溯。
- 账务更正必须走单独的 Ledger 调整/冲正流程，不允许通过案件状态变更直接改余额。

## 暂不纳入

- 支付宝/微信官方账单下载、解密和字段适配（需要真实脱敏样本）。
- 银行转账执行。
- 自动冲正或自动调账。
- 会计期间关账、账期结转及完整财务报表。


## 实际 RPC 与权限边界

已实现的 Ledger RPC 包括案件创建、列表/详情、认领、调查备注、提交审批、审批/驳回、解决、重开、凭证元数据登记及审计/凭证查询。写操作使用 `request_key` 和 `expected_version`；审批记录以案件版本唯一，且 maker 不得审批自己的提交。

调用方必须在已验证后台管理员会话及权限后，才可向内部 Ledger RPC 注入 `actor_id` 和 `permissions`。这些字段不能直接透传浏览器/商户请求。现有 HMAC 仍然只证明服务间调用身份，并不替代后台用户认证。对象存储上传和签名下载仍由可信网关负责；Ledger 只登记受控 object key、SHA-256 与文件元数据。


## 管理后台与对象存储接入（当前开发阶段）

- 管理员登录仍由 System RPC 校验 JWT、数据库会话、管理员状态和 token_version；Admin Gateway 对每个案件 RPC 再执行 authorize。
- Gateway 按案件动作执行 ledger:reconcile:read/create/manage/approve/evidence RBAC。浏览器提交的 actor_id / permissions 会被覆盖；Ledger 操作人标识由已验证管理员 ID 生成，权限集合由 System 身份映射。
- Admin Gateway 通过独立 ledger.key 访问 Ledger RPC；Ledger 不暴露公网 HTTP。
- 案件管理界面已提供列表、详情、认领、调查备注、提交审批、批准/驳回、解决/重开、审计历史及积压指标。
- 凭证上传使用受限 multipart endpoint，单文件最大 50 MiB，仅接受 PDF、PNG、JPEG、纯文本/CSV；服务端生成不可预测 object key，私有目录权限 0700，文件权限 0600，数据库只存元数据和 SHA-256。
- 授权下载必须通过管理员会话和 read 权限，服务端按证据 ID 从 Ledger 元数据取 object key，检查路径边界、文件大小并重新计算 SHA-256 后才发送文件。
- 当前开发默认对象存储适配器是私有本地文件系统目录（--evidence-dir，默认 ./var/evidence），不是生产级 S3/MinIO。多实例部署前必须替换为共享 S3 兼容存储并配置服务端加密、生命周期、备份和病毒扫描；不能把该目录暴露为静态 Web 路径。
- 积压指标包括案件总数、待审批、超过 1 小时/24 小时及最老未解决案件时长。指标当前通过 Ledger 查询实时聚合，后续应接入 Prometheus/告警规则并按状态进入时间定义 SLA。

