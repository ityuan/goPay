# 当前测试与阻塞

目标环境 Go 1.26 / MySQL 8.0.46 / Node 24。依赖锁已纳入仓库，完整端到端测试及真实支付验收仍待完成。
- Go: go mod download && go build ./... && go test -race ./...
- Web: cd web && npm ci && npm run build
- MySQL 集成测试初稿已覆盖：两个商户竞争平台额度、相同 pay_no 重试、释放后迟到成功、确认重放、超额停止准入。待补充：同 pay_no 并发竞争、跨午夜未知保留、重复回调；交易时段切换；关单与成功并发；修改规则不清计数；同一通道在多个组不能绕过限额。
- 真实支付、退款、转账、通知任务默认未开放。QuotaStore 只供受信任域服务调用，不是公开 API。上游证据的认证与校验属于待开发的交易应用层。
- 已包含 go.sum / web/package-lock.json；CI 按锁文件安装依赖，依赖变更时同步更新锁文件。

第二阶段已加入 HTTP→真实 gRPC→MySQL 管理链路集成测试（GOPAY_TEST_ADMIN_DSN，仅一次性 CI 数据库）；覆盖安装、登录、RBAC、商户新增与修改、凭证生成与停用、通道配置/授权、平台与商户额度快照及退出。CI 加载 002_admin.sql 并执行 go build ./...、go test -race ./...、npm run build。新增支付状态机及 RSA 签名测试。尚未取得目标环境的通过记录，不得标记为已验收。

第三阶段新增测试：路由策略、HMAC 防篡改及时间窗、订单并发幂等、派发互斥、可信事实与 Outbox、支付宝金额匹配、微信回调解密、通知地址防 SSRF、收银台 token。CI 旧提交 7124ae4 的 push run #7 通过，包含扫码适配器的 e06e716 的 push run #11 通过；新提交以 Actions 记录为准，尚无实际商户沙箱验收。


## 2026-12-03 服务端补全新增测试
- trade 运营统计日期范围（默认近 30 日、最大 366 日）。
- channel 统计日期范围（按 business.timezone、最大 90 日），当前 pending 与历史 daily quota 分开返回。
- system callback base 仅接受安全 HTTPS URL；通知重试时间必须递增；支付/转账开关保持只读。
- admin Gateway 对 Ledger 余额、Journal、清算、对账、出款、交易运营和通知人工重试执行独立 RBAC。
- notification retry 只允许 EXHAUSTED 记录，使用 trusted actor、request_key、reason 和 Migration 018 审计。


## 最新 CI 验收记录（2026-12-03）
- CI #75 / Run 47105739066：Go build、go test -race、Migration Runner、Vue build 全部成功。
- Migration Runner 验证 002–018 共 17 个迁移，包含 Migration 018 重放和旧库接管。
- CI #73 的迁移数量断言错误已在 workflow 修复；CI #75 为修复后的完整通过记录。

- 订单列表筛选/游标分页：校验状态白名单、商户/通道过滤、日期范围、limit 上限和游标字段成对要求。

- CI #76 / Run 47106905176：Go build、go test -race、Migration Runner、Vue build 全部成功，覆盖最新订单列表筛选/游标分页实现。

- 商户工作台 HMAC 只读 API：覆盖路由存在性、服务边界、拒绝 merchant_id 伪造、重复参数、未知参数、无效 limit/channel_id。

- CI #78 / Run 47108787378：Go build、go test -race、Migration Runner、Vue build 全部成功，覆盖商户工作台 HMAC 查询 API 和 Ledger merchant_id 范围过滤。


## 2026-12-04 生产化增量测试（CI #83 已通过）

- channel connection preflight：HTTPS callback base 接受/拒绝单元用例；执行 gate 必须同时满足插件已实现、payment.enabled、通道启用和 callback 有效；MySQL 集成测试使用加密 Alipay 配置构造适配器并确认本地预检不发起网络请求、不创建支付尝试。
- ledger settlement plan review：MySQL 集成测试覆盖快照 PREPARE、相同 request_key 幂等重放、不同请求冲突拒绝、单次 RESERVED hold event、出款 Journal 不存在、REJECT 记录。
- Migration 029：CI 初始化和重复执行均加载 ledger_merchant_settlement_plan_action；Migration Runner clean/legacy 数据库迁移数量断言更新为 28。
- 本轮未触发 CI，保持 workflow_dispatch 手动执行。用户执行 CI #83 后，再根据 Go build、go test -race、Migration Runner 和 Vue build 的实际结果更新验收记录；不得提前标记通过。


## CI #83 结果摘要

- Run: https://github.com/ityuan/goPay/actions/runs/47269489783
- Go: success；Migration Runner: success；Vue Web: success。
- Migration Runner 校验 002–029 共 28 个版本及 Migration 029 重放/旧库接管路径。
- CI 验证提交 `1b703b5d661363542e98b8361d982fb8807c93ae`；PR #12 合并提交 `1988a1f9a4644c95c90d5339d18abf331392fb3e`。
