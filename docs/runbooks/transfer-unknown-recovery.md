# 转账 UNKNOWN / 派发不确定状态恢复手册

> 适用范围：本地验收、支付宝/微信商户沙箱和生产运维。  
> 安全原则：**先查原单、先确认服务商事实；禁止生成新转账单号或直接重置派发标记。**  
> 资金执行开关关闭时，已派发单仍应由 Worker 继续查单、Ledger 确认或失败释放；关闭开关只阻止新派发。

## 1. 触发条件与分级

以下任一情况创建 P1 资金异常工单并通知支付值班人与财务值班人：
- 转账状态 `UNKNOWN` 持续超过 5 分钟，或连续 3 次查单失败；
- `EXECUTING` / `WAIT_USER_CONFIRM` 超过渠道 SLA；
- 渠道执行快照 `dispatch_started=1`，但 provider_ref/provider_state 长时间未更新；
- 服务商已显示成功，但本地转账或 Ledger payout 尚未进入终态；
- 本地显示失败，但 Ledger payout hold 未释放。

P0：出现重复出款迹象、金额/收款人不一致、账实不符或无法确认资金归属。立即停止该商户/通道的新转账，保留在途查询，通知财务负责人及安全负责人。

## 2. 首要止损动作

1. 通过受控配置将 `transfer.enabled=false`，阻止新的转账派发。
2. 不要停止 Worker，不要关闭查询 RPC；在途单查询、Ledger confirm/fail 必须继续。
3. 不要删除或修改 `channel_transfer_execution` 记录，不要将 `dispatch_started` 改回 0。
4. 暂停该异常商户/通道后续人工审批；保留所有日志、请求摘要、数据库审计记录。
5. 记录操作人、审批人、UTC 时间、配置变更版本和关联工单号。

## 3. 只读排查 SQL

先按精确转账号查询，不要导出或展示收款账户密文：

```sql
SELECT transfer_no, merchant_id, merchant_transfer_no, amount, currency,
       state, provider_ref, provider_state, verification_status,
       last_error, attempts, next_at, version
FROM mpay_trade.trade_transfer_request
WHERE transfer_no = ?;
```

核对渠道侧不可变快照与派发标记：

```sql
SELECT transfer_no, channel_id, merchant_id, amount, currency,
       plugin_code, dispatch_started, provider_ref, provider_state, updated_at
FROM mpay_channel.channel_transfer_execution
WHERE transfer_no = ?;
```

列出超时在途单（阈值需按实际渠道 SLA 调整）：

```sql
SELECT transfer_no, merchant_id, state, amount, currency,
       provider_ref, provider_state, attempts, next_at, updated_at
FROM mpay_trade.trade_transfer_request
WHERE state IN ('EXECUTING','WAIT_USER_CONFIRM','UNKNOWN')
  AND updated_at < UTC_TIMESTAMP(6) - INTERVAL 5 MINUTE
ORDER BY updated_at;
```

SQL 只用于读取和证据收集。禁止在此流程中直接 UPDATE 状态、余额、Ledger journal 或派发标记。

## 4. 服务商核验步骤

由操作人登录对应服务商商户平台，按原始 `merchant_transfer_no/transfer_no` 查询：
- 核对商户号、原商户转账单号、金额、币种、收款人脱敏信息；
- 记录服务商单号、状态、成功时间/失败原因、用户确认状态及截图/导出证据；
- 对 WAIT_USER_CONFIRM，确认用户确认入口和有效期；不得通过重复 create 生成第二笔；
- 对 NOT_FOUND，至少由服务商官方查询接口及商户后台双重核对；必要时取得服务商工单/书面确认。

服务商结果必须与本地原单号、金额、币种和收款人一致。任一字段不一致，按 P0 处理，不得推进 Ledger。

## 5. 处理矩阵

| 服务商权威事实 | 允许动作 | 禁止动作 |
|---|---|---|
| SUCCESS，金额/币种/原单号/服务商单号/成功时间齐全 | 恢复 Worker 查原单，让正常流程完成 Ledger confirm；核对账务 | 人工直接改本地状态为 SUCCESS |
| FAIL/CANCELLED，服务商确认终态 | 恢复 Worker 查原单，让正常流程执行 Ledger fail/release | 人工直接修改余额或删除 payout hold |
| PROCESSING / WAIT_USER_CONFIRM | 保持原单并继续查单/等待用户确认 | 新建转账号、重复 create |
| NOT_FOUND / 结果不确定 | 保持 UNKNOWN 与资金保护；向服务商升级核验 | 重置 dispatch_started 后重发 |
| 金额、收款人、商户号或原单号不匹配 | P0，冻结新派发，双人复核 | 任何自动确认或释放 |

当前系统没有提供“人工把 UNKNOWN 改成成功/失败”或“重置 dispatch marker 后重发”的安全管理接口。若服务商长期无法给出权威事实，升级给财务负责人、服务商和研发负责人制定专项账务处置方案；必须保留原始记录和完整双人审批。不得通过 SQL 绕过状态机。

## 6. 关闭工单条件

- 服务商权威事实与本地快照核对一致；
- 原转账单由 Worker 正常查单，Ledger confirm 或 fail 成功；
- payout hold、商户可用余额、渠道状态和服务商流水核对一致；
- 无重复出款或未解释差额；
- 操作人与独立审批人签署工单，证据归档；
- 如曾关闭全局开关，确认其他在途单均继续处理后，按单独变更审批恢复新派发。

## 7. 责任分工

- 支付值班工程师：技术止损、只读查询、日志与状态核对。
- 财务值班人员：服务商账务核验、金额/收款人核对、账务确认。
- 独立审批人：批准任何恢复/例外处理，不得与操作人为同一人。
- 安全/合规负责人：P0 事件、疑似重复出款、敏感信息泄露及证据留存策略。
