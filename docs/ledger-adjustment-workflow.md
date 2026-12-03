# Ledger 调账与冲正工作流（阶段一：模型与控制面）

## 目标与禁止事项

本模块用于在原始账务事实保持不可变的前提下，受控处理经对账、人工调查确认的账务差异。Migration 015 仅创建申请、借贷行、审批和审计表；**本阶段不提供过账 RPC，不更新 ledger_account 累计额，也不写 ledger_journal / ledger_entry**。

任何后续执行必须通过 Ledger 自己的数据库事务完成，并在一个事务内写入 Journal、Entry、账户累计额、请求状态及审计事件。禁止通过案件状态变更或后台 SQL 直接调整余额。

## 类型

- MANUAL_ADJUSTMENT：无源 Journal 的受控调整，必须填写案件号或独立业务依据。
- JOURNAL_REVERSAL：对一笔既有 Journal 做完整镜像冲正；必须引用 source_journal_no。数据库生成列唯一约束保证同一源 Journal 只能产生一笔冲正申请。
- 更正原分录时应采用“冲正原 Journal + 新建正确 Journal”，不允许编辑或删除原 Journal。

## 表模型（Migration 015）

- ledger_adjustment_request：申请头、幂等 request_key、类型、来源 Journal、案件、币种、总额、状态、maker/checker、版本及最终 Journal。
- ledger_adjustment_line：借贷方向、账户、金额、币种及行备注。
- ledger_adjustment_approval：按申请版本唯一的 maker-checker 决策。
- ledger_adjustment_event：追加式状态和操作历史，request_key 唯一。

金额单位为最小货币单位整数（CNY 分）。所有行必须为正数、币种一致、账户有效，借方总额必须严格等于贷方总额，且与申请头 total_amount 相符。

## 目标状态机

DRAFT → PENDING_APPROVAL → APPROVED → POSTED

PENDING_APPROVAL → REJECTED → DRAFT

DRAFT → CANCELLED

- maker 不得审批自己的申请；提交后申请版本锁定。
- 修改申请内容只能在 DRAFT 状态，并必须递增 version。
- 审批必须引用待审批版本，审批成功只允许一次。
- POSTED 只能由 Ledger 内部过账服务执行；客户端不能指定 journal_no 或目标账户余额。
- 任何超时未知结果使用稳定幂等键查询/重试，不创建第二笔 Journal。
- 冲正 Journal 的借贷方向必须与原 Journal 完全相反，逐行金额、币种及账户一一对应；不得部分冲正。部分更正必须使用 MANUAL_ADJUSTMENT 并关联原始业务/案件。

## 下一阶段实施

1. 通过管理员认证网关注入操作者身份和 ledger:adjustment:* 权限。
2. 实现草稿 CRUD、行项目平衡校验、提交审批、独立审批/驳回、撤销。
3. 实现原 Journal 只读查询和全额冲正行自动生成。
4. 实现过账事务：锁申请、锁相关账户（按 account_id 升序）、复查状态/版本/币种/总额、写入平衡 Journal/Entry、更新账户累计额、标记 POSTED、追加审计事件；全部在单个 MySQL 事务中。
5. MySQL 并发测试覆盖双人审批、重复请求、版本冲突、重复冲正、余额溢出、事务中断与响应丢失。
6. 财务规则验收后才开放后台执行按钮；生产启用前完成会计审核和账期关账策略。

## 生产控制

Migration 015 不代表调账功能已可用。未完成上述过账事务及财务验收前，不得将这些表作为可执行调账能力，也不得直接更新账户累计额。
