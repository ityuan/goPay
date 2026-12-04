# Ledger 调账与冲正工作流（已实现第一版）

## 目标与安全边界

Ledger 调账用于在原始账务事实保持不可变的前提下，处理经对账和人工调查确认的账务差异。案件处理不能直接修改原始 Journal、Entry 或账户累计额；只有经 Maker-Checker 审批的调账申请可以进入 Ledger 内部事务过账。

当前实现包括 Migration 015/016、内部 RPC、可信管理员权限注入、管理后台、余额/Journal 原子过账及 MySQL 集成测试。仍需会计规则评审和生产压测，不能视为已完成生产验收。

## 类型

- MANUAL_ADJUSTMENT：受控人工调整，需填写案件号或业务依据，并提供借贷分录。
- JOURNAL_REVERSAL：引用一笔状态为 POSTED 的源 Journal，由 Ledger 自动生成逐行反向分录。不得修改冲正行；同一源 Journal 同时最多只能有一笔未取消的冲正申请。
- 更正原分录采用“全额冲正原 Journal + 新建正确的 MANUAL_ADJUSTMENT”，不编辑或删除原 Journal。

## RPC 与状态机

- ledger.adjustment.create/list/get/update
- ledger.adjustment.submit/approve/reject/cancel
- ledger.adjustment.post
- ledger.adjustment.report

状态流转：

DRAFT → PENDING_APPROVAL → APPROVED → POSTED

PENDING_APPROVAL → REJECTED → DRAFT（仅人工调账修改后重新提交）

DRAFT / REJECTED → CANCELLED

写操作使用 request_key 和 expected_version。Maker 不能审批自己的申请；申请提交后版本锁定。拒绝后只有人工调账可以编辑，冲正分录不可编辑。取消冲正申请会释放源 Journal 的未完成冲正唯一占位。

## 分录校验

- 2–100 行；金额必须为正整数，币种一致且为三位大写 ISO 货币码。
- 借方总额必须等于贷方总额，且严格等于申请 total_amount。
- 所有账户必须存在、启用且币种匹配；提交审批时校验，过账前在事务内再次锁定和复核。
- 金额单位为最小货币单位整数（CNY 分）；拒绝浮点数和负数。
- 人工调整只能在 DRAFT/REJECTED 状态修改，版本递增；审批引用对应版本。

## 全额冲正

创建冲正时，Ledger 锁定源 Journal，检查其仍为 POSTED，并读取全部原始 Entry，逐行反转 DEBIT/CREDIT，保留 account_id、amount 和 currency。借贷平衡必须与原 Journal 完全一致。

过账事务再次锁定源 Journal 并检查 POSTED；成功后在同一事务将源 Journal 标记 REVERSED。Migration 016 对 reversal source 设置唯一约束，取消的冲正申请释放该约束。Journal 不可编辑或删除。

## 原子过账与幂等

Ledger 过账在单个 MySQL 事务中执行：
1. SELECT adjustment_request FOR UPDATE，校验 APPROVED 状态、version、maker/checker 和幂等键。
2. 对冲正申请锁定源 Journal，确认源仍为 POSTED。
3. 按 account_id 升序锁定所有账户，复核启用状态、币种、分录平衡和累计额溢出边界。
4. 写入唯一 Journal（idempotency_key 为 adjustment:{adjustment_no}）和全部 Entry。
5. 更新账户 debit_total / credit_total。
6. 冲正时把源 Journal 状态改为 REVERSED。
7. 更新申请为 POSTED、写入 journal_no 和 posted_at，追加不可变事件。
8. 提交事务。

任何一步失败均回滚全部 Journal、Entry、账户累计额和申请状态。重复或并发过账最多生成一笔 Journal；超时后按 adjustment_no 查询原结果。唯一 posted_journal_no 防止同一调账申请关联多笔 Journal。

## 权限职责分离

System RPC 对 JWT、会话、管理员状态和 token_version 重新校验；Admin Gateway 覆盖客户端 actor_id/permissions 并注入可信管理员身份。权限分为 ledger:adjustment:read/create/approve/post。Maker 不得批准自己的申请；过账权限独立于申请创建和审批。

## 测试覆盖

GOPAY_TEST_ADMIN_DSN 集成测试覆盖：
- 借贷不平衡申请拒绝。
- Maker 自审拒绝。
- 独立 Checker 审批。
- 两个并发过账请求仅产生一笔 Journal。
- Journal 借贷合计与账户累计额一致。
- 全额冲正分录逐行反向镜像，源 Journal 变为 REVERSED。
- 同一源 Journal 重复创建冲正被唯一约束拒绝。

CI 还运行 Go race detector、前端构建和 Migration 002–016 的干净安装、重复执行、旧库接管与部分 schema 拒绝测试。

## 生产启用前

- 财务团队确认科目映射、调整类型、关账期间、权限矩阵和审批金额阈值。
- 补充审计导出、账期锁定、试算平衡报表和会计期间策略。
- 进行 MySQL 故障注入、死锁/锁等待、响应丢失和高并发压力测试。
- 完成生产 S3 备份恢复演练、存储健康监控、告警接收端和密钥轮换。
- 生产启用前须有独立会计验收；不得通过后台 SQL 手工修改余额。


## 生产化财务控制（Migration 017）

- 调账金额达到控制策略阈值时，审批者必须同时具有基础审批权限和 high-value 权限；阈值保存在 ledger_adjustment_control_policy。
- ledger_adjustment_account_policy 按 ASSET/LIABILITY/EQUITY/REVENUE/EXPENSE 配置科目级权限。创建、修改、提交和过账阶段都会重新检查科目策略。
- 过账事务锁定当前会计期间；当前日期没有 OPEN 期间时拒绝过账。期间创建、关账和重开均保留财务控制审计事件。
- 日终 Worker 按币种生成 trial balance 快照，借贷累计额不平衡时快照标记 FAILED。报告读取快照，不把实时余额冒充历史日终余额。
- adjustment.audit-export 输出最多 90 天、5000 条 CSV 审计事件，并对电子表格公式前缀转义。

MySQL 故障注入测试会在 Journal Entry 插入时通过触发器制造失败，确认事务回滚后申请仍为 APPROVED 且没有残留 Journal；清除故障后重试成功，并再次用相同幂等键模拟响应丢失重试，确认返回相同 Journal。高金额审批、收入科目权限、会计期间、快照和审计导出也纳入集成测试。
