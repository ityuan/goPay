# V1.0 实施基线

以会话中 Word 方案和后续原型为依据。冲突时以业务规则为准，而非生成图中的额外功能。静态编译插件，Schema 只读定义；不允许运行时上传执行插件。固定通道、顺序轮询、权重随机（权重正整数，不要求和为 100）。通道组与授权交集才可使用。

## 服务边界
admin-api / merchant-api / payment-api → system-rpc / merchant-rpc / channel-rpc / trade-rpc / ledger-rpc + worker。
RPC 及 Worker 只可写自己域的 Schema。系统配置入库，.env 仅 MySQL/Redis 连接；基础设施绑定地址由部署管理。根密钥独立挂载。数据库独立服务账号、Redis 认证及 TLS 是生产部署前置条件。

## 双层准入
平台 channel_id + merchant_id=0；商户 channel_id + merchant_id。成功金额按业务日累计，pending 跨日。频率基于全部已准入支付尝试的滚动窗口，启停/退款/失败不返还。两层独立判断交易时段（外时段仍可交易），多段半开区间，跨午夜允许。默认建议业务时区 Asia/Shanghai，待产品确认；最大频率窗口暂定 1440 分钟，历史不得提前清除。

P1 事务必须先锁平台通道，再锁授权及额度行，复查 pay_no 幂等和参数，取同一业务时间，分别读取活跃窗口统计，双层预占和次数、reservation 同事务提交。确认/释放使用同一锁序及状态条件；未知结果不释放；迟到可信成功要补记事实，不重复扣款。Check 是纯规则预检，不等同原子准入。当前已增加 database/sql 事务实现；仍未挂接 RPC、未完成 MySQL 8.0.46 并发与故障集成测试。所有其他通道写入者必须遵守同一锁序；禁止物理删除通道或授权历史。调用者负责可信上游证据校验及异常持久化。

## 开放 API
REST + JSON，HMAC-SHA256；method/path/query/timestamp/nonce/body SHA256/idempotency key 七行签名。防重放、规范化、密钥轮换、数据权限尚未实现；不开放真实 API。
## 实施进度
- P0: [部分] 版本、开发 compose、API liveness、初始表、配置种子、前端骨架。
- P1: [部分] 规则、插件契约和限额 proto；已实现额度事务初稿；待实现真实 RPC、配置与授权 CRUD、路由及并发集成验证。
- P2: 支付双订单、官方插件、回调及收银台。
- P3: 原生开放 API、通知、Outbox/Inbox。
- P4: 复式记账、冻结、清算、对账。
- P5: 退款、转账、异常恢复（转账默认关闭）。
- P6: 全页面联调、部署、安全及压力测试。
禁止真实交易直到资金正确性、上游授权及安全验收通过。
