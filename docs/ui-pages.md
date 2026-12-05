# UI 实施清单（原型 60 个视图 + 40 个二级视图）

首批历史实现：管理员登录（当时无 MFA）、运营概览空状态、商户列表和基本编辑、支付方式/通道授权/商户 API 凭证、支付方式字典、静态插件及 Schema 详情、平台通道及两级交易限制、实时额度、通道组成员编辑、业务订单/支付订单只读列表、系统配置、管理员及角色。二级新增/编辑 Modal、复杂 Drawer、停用确认、凭证一次性弹窗已接入。仅为首批可联调实现，未通过目标环境构建或 UI 逐页验收。其他页面及二级交互仍按以下清单开发。以下按此前 15 组原型的顺序编号；4 个视图一组。

| 编号 | 页面/状态 |
|---|---|
|01–04|运营概览；商户列表；商户基本信息；商户支付方式|
|05–08|商户通道授权；商户通道交易限制；商户资金配置；商户 API 凭证|
|09–12|支付方式；支付插件；插件 Schema；支付通道列表|
|13–16|通道基本信息；通道插件配置；平台交易限制；通道统计|
|17–20|通道分组列表；固定通道；顺序轮询；权重随机及预览|
|21–24|业务订单；支付订单；支付详情；退款订单|
|25–28|转账；异常订单；上游回调；商户通知|
|29–32|资金总览；商户账户；资金流水；冻结记录|
|33–36|清算订单；清算详情；账单对账；对账差异|
|37–40|系统配置；管理员；角色权限；文件管理|
|41–44|服务状态；商户工作台；商户收款通道；商户支付订单|
|45–48|商户退款与转账；商户余额；商户流水；商户清算|
|49–52|API 凭证；接入文档；签名调试；通知记录|
|53–56|PC 收银台；移动收银台；扫码等待；支付结果|
|57–60|管理员登录及 MFA；权限矩阵；账户资料安全；子账户|

## 二级页面（10 组各四个）
1. 商户：新增、编辑、重置密码、停用确认（存量订单仍处理）。
2. 商户通道：分配、编辑限制、统计明细、移除授权确认。
3. 支付方式与插件：新增支付方式、查看已编译插件注册信息、Schema 预览、连接测试结果。原图上传任意插件和运行时改 Schema 不作为实现要求。
4. 通道：新增、编辑插件参数、交易时段编辑、启停确认（无独立发布审批）。
5. 通道组：新建、添加成员、权重/排序、只读路由预览。
6. 订单退款：支付详情、上游查单、退款申请、退款详情。
7. 转账异常通知：转账申请、可信事实异常处理、通知重试、投递详情。
8. 资金清算：冻结详情、创建清算任务、导入账单、对账差异。
9. 系统：新增管理员、角色权限、配置保存确认、上传文件。
10. 开发者与收银台：新建 API Key、签名结果、过期、明确失败。

约束：NModal 用于短表单/确认；NDrawer 用于复杂详情/授权；长表单用独立路由。所有表单需 loading/error/empty/无权限状态、提交锁及后端校验。不得直接补写成功状态或余额。商户只读平台限额；密钥掩码；退款/转账严格按实际授权。收银台未知状态不得显示失败重试。

第三阶段：新增 PC/移动响应式收银台、二维码与轮询、成功/失败/关闭/未知及过期等待状态。当前 main 已新增商户显式指定 payment_method=cashier 时的首次支付方式选择；既有指定支付方式保持不变。APP/H5/JSAPI 官方适配与自动化测试已补；商户沙箱/真实 App SDK 调起及全部原型验收仍待完成。


## 2026-12-03 三端逐视图实施核对（已合并 main）

视觉依据：[60 视图原型目录](https://chatgpt.com/s/t_6b116de495cc8191a26d532d989b2892) 与本轮会话上传的 10 组二级视图（40 视图）。按图采用深绿侧栏、白色品牌条、绿色主操作、白色紧凑表格/表单、状态标签、NModal 与 NDrawer；保持仓库品牌 GoPay。60 个主视图的逐页 PNG/PDF 尚未成功取得，仅核对公开目录和文字说明；40 个二级图已作为视觉参考，尚未完成逐图截图验收。

状态定义：**联动**＝代码具有当前约定范围内的真实接口/本地交互；不代表构建通过、视觉一致或运行验收。**部分**＝核心能力存在但页面或接口仍缺；**阻塞**＝当前缺必要能力，不能用假数据或假成功代替。CI #79 已通过（Go build、race tests、数据库迁移测试、Vue build）；所有视图仍待真实环境逐页验证。主视图编号沿用上表；二级视图编号 S01–S40 按 10 组上传图排序。原型的第三方原始账单、直接补账、无条件重试等操作服从本项目安全边界。

本次 `work/ui-partial-views` 分支基于 main `3563567`，CI #80 已通过并经 PR #9 合并至 main `2e8158b55e1f8bcb19b0de04b970263aae5d52eb`；合并文件树与 CI 验证的开发头 `9b55f9b18b621d2c790d493a97ab88fe0cf54e7a` 完全一致。本轮 work/ui-remaining-views 基于 main 9b23db6，CI #81 已通过、PR #10 已合并 main（`c2601808d4dbb1a757da6a7a69f3da0bfc1d380f`）；下表在本轮开发分支 work/ui-final-views 更新为候选代码状态；尚未通过 CI 或合并 main，非逐页运行或视觉验收结果。

### 主视图 01–60

| 编号 | 原型视图 | 端 | 路由/组件 | 状态 | 说明 |
|---|---|---|---|---|---|
|01|运营概览|admin|dashboard|联动|真实运营汇总|
|02|商户列表|admin|merchants|联动|列表|
|03|商户基本信息|admin|merchant-edit / 基本信息|联动|商户主体、联系人、联系方式及备注的版本化保存|
|04|商户支付方式|admin|paymentconfigs|联动|支付方式、费率与通道组|
|05|商户通道授权|admin|authorizations|联动|商户授权|
|06|商户通道交易限制|admin|authorizations / 限额|联动|独立商户限额|
|07|商户资金配置|admin|merchant-edit / 资金配置、settlement-plans|部分|周期和最低金额配置、计划快照、人工复核/驳回、按快照金额创建幂等 PREPARED 余额预占；不调用银行、不确认到账|
|08|商户 API 凭证|admin|credentials|联动|创建、停用、掩码|
|09|支付方式|admin|methods|联动|支付方式字典|
|10|支付插件|admin|plugins|联动|编译内置插件|
|11|插件 Schema|admin|plugins / Schema 预览|联动|编译内置 Schema 详情及只读动态表单预览|
|12|支付通道列表|admin|channels|联动|通道列表|
|13|通道基本信息|admin|channels / 基本信息|联动|通道编辑 Tab|
|14|通道插件配置|admin|channels / 插件配置|联动|参数替换、不回显 Secret|
|15|平台交易限制|admin|channels / 交易限制|联动|平台限额|
|16|通道统计|admin|channel-stats、channel-pending|联动|日统计与当前预占|
|17|通道分组列表|admin|groups|联动|通道组列表|
|18|固定通道|admin|groups / FIXED|联动|固定成员|
|19|顺序轮询|admin|groups / ROUND_ROBIN|联动|排序配置|
|20|权重随机及预览|admin|groups / WEIGHTED_RANDOM|联动|真实双层限额与资格评估、相对权重；不推进轮询或预占|
|21|业务订单|admin|bizorders|联动|游标分页、详情|
|22|支付订单|admin|payorders|联动|游标分页、详情|
|23|支付详情|admin|payorders / 详情|联动|真实支付详情、状态事件、回调与查单审计；新增历史自迁移后记录|
|24|退款订单|admin|refunds / 详情|联动|管理员退款详情 API 及商户退款详情|
|25|转账|admin|transfers|部分|申请/详情/独立复核；Worker 以 Ledger 预占后调用支付宝统一转账或微信商家转账并查单；执行开关默认关闭，待 CI 与商户沙箱验收|
|26|异常订单|admin|exceptions|联动|真实异常记录只读查询；人工处置流程仍缺（S26）|
|27|上游回调|admin|callbacks|联动|真实上游回调接收及验签结果审计，敏感报文不回显|
|28|商户通知|admin|notifications|联动|投递列表、耗尽重试、人工重试审计|
|29|资金总览|admin|funds-overview|联动|真实科目汇总、商户应付、通道应收及银行账面余额；非银行可用余额|
|30|商户账户|admin|accounts|联动|账户余额及活动|
|31|资金流水|admin|journals|联动|Journal 及分录|
|32|冻结记录|admin|holds / quota-reservations|联动|真实出款预占记录和通道额度预占，二者区分展示；非银行冻结或通用冻结操作|
|33|清算订单|admin|settlements|联动|真实清算批次查询、筛选及账单状态|
|34|清算详情|admin|settlements / 详情|联动|清算批次详情及游标分页明细|
|35|账单对账|admin|reconciliations|联动|标准 CSV 导入、JSON 对账、批次列表|
|36|对账差异|admin|reconciliation-cases|联动|差异明细与案件|
|37|系统配置|admin|configs|联动|基础/支付/安全/通知配置；对象存储主备配置加密保存，按需热更新，无发布及版本历史|
|38|管理员|admin|admins|联动|账号管理及当前管理员 MFA 安全设置|
|39|角色权限|admin|roles|联动|根管理员授权|
|40|文件管理|admin|files|联动|独立文件目录、授权上传、对象存储主备同步、SHA-256 校验下载；不提供病毒扫描|
|41|服务状态|admin|health|联动|管理网关聚合五个 RPC 数据库就绪探测；未覆盖所有 Worker 与生产基础设施|
|42|商户工作台|merchant|overview|联动|独立商户会话及 localhost HMAC 联调入口|
|43|商户收款通道|merchant|collection-channels|联动|当前商户真实授权通道、支付方式及费率；不承诺实时可路由|
|44|商户支付订单|merchant|payments、orders|联动|商户隔离查询及业务单详情|
|45|商户退款与转账|merchant|refunds / transfers|部分|商户退款 API、密码/MFA 重新认证及幂等查询；转账收款账户加密/脱敏、停用、申请和执行状态查询；待 CI 与沙箱验收|
|46|商户余额|merchant|balance|联动|实际余额查询|
|47|商户流水|merchant|journals|联动|商户 Journal 列表|
|48|商户清算|merchant|payouts|联动|实际出款批次查询，不执行银行出款|
|49|API 凭证|merchant|credentials|联动|所有者自助创建、停用、命名、有效期与掩码；先建新 Key 再停用旧 Key|
|50|接入文档|merchant|integration|联动|已有接入说明|
|51|签名调试|merchant|signing|联动|本地签名结果，不宣称服务端验签|
|52|通知记录|merchant|notifications|联动|商户通知列表|
|53|PC 收银台|cashier|payment / PC|联动|二维码与首次支付尝试前的授权方式选择；已锁定订单不可切换|
|54|移动收银台|cashier|payment / 移动端|部分|响应式收银台；支付宝 APP/WAP、微信 APP/H5/JSAPI 官方支付场景适配及自动化测试已补，待 CI 与商户沙箱验收|
|55|扫码等待|cashier|payment / 等待|联动|轮询、未知和超时保护|
|56|支付结果|cashier|payment / 结果|联动|服务端终态与本地过期等待区分|
|57|管理员登录及 MFA|admin|登录 / 安全设置|联动|密码登录、TOTP MFA 绑定验证、防重放、一次性恢复码与会话撤销|
|58|权限矩阵|admin|role-matrix|联动|真实角色权限只读矩阵|
|59|账户资料安全|merchant|security|联动|独立账号、改密、会话撤销、TOTP MFA、恢复码、防重放及敏感操作重新认证|
|60|子账户|merchant|subaccounts|联动|所有者管理七项只读数据范围、停用与密码重置；商户隔离，写操作仅所有者|

### 二级视图 S01–S40

| 编号 | 原型视图 | 状态 | 说明 |
|---|---|---|---|
|S01|商户新增|联动|AdminPage Modal：已有字段|
|S02|商户编辑|联动|独立编辑及扩展资料、支付方式、授权、凭证与资金配置 Tab|
|S03|商户重置密码|联动|根管理员开通/重置所有者账号，所有者重置子账户，撤销既有会话|
|S04|商户停用确认|联动|已有停用确认|
|S05|商户通道分配|联动|已有授权 Drawer|
|S06|编辑商户通道交易限制|联动|TradeLimitForm|
|S07|商户通道使用统计|联动|统计 Drawer、平台与商户双层额度及精确范围历史数据|
|S08|移除通道授权|联动|停用授权，不删历史|
|S09|新增支付方式|联动|已有字典字段|
|S10|注册支付插件|联动|按已确认范围改为查看编译内置插件|
|S11|Schema 预览|联动|编译 Schema 字段生成只读表单预览|
|S12|插件连接测试结果|部分|新增本地配置预检：解密校验插件参数、信任公钥及 HTTPS 回调，不发上游请求；真实连接仍需已有同版本支付尝试只读查单|
|S13|新增支付通道|联动|独立新增通道长表单、插件参数及交易限制 Tab|
|S14|编辑插件参数|联动|配置 Tab|
|S15|每日交易时段编辑|联动|交易限制组件|
|S16|通道启停确认|联动|无独立发布审批|
|S17|新建通道组|联动|已有组编辑 Drawer|
|S18|添加成员通道|联动|同支付方式成员选择|
|S19|权重/排序编辑|联动|后端相对权重|
|S20|路由预览|联动|真实路由候选资格评估；无额度预占、无轮询游标推进|
|S21|支付订单详情|联动|支付详情及真实状态事件、回调和查单审计|
|S22|上游查单|联动|受权查单、原因、幂等、Worker 租约与可信事实处理；不重新派发|
|S23|发起退款|联动|localhost 商户 HMAC 退款申请；稳定幂等键、未知结果原退款号查询；未开放管理员代退款|
|S24|退款详情|联动|管理员退款独立详情与已有商户详情|
|S25|发起转账|部分|收款账户独立加密、脱敏、渠道约束与停用；独立复核后 Ledger 预占、支付宝/微信官方适配及查单；账户核验以服务商结果为准，执行开关默认关闭|
|S26|异常订单处理|联动|认领、调查、升级、独立复核、重开及可信查单，版本与审计保护，不直接更改资金事实|
|S27|手动重试通知|联动|EXHAUSTED、权限、原因、幂等|
|S28|通知投递详情|联动|逐次通知投递及人工重试审计；保留状态、耗时和摘要，不保存敏感原始正文|
|S29|冻结记录详情|联动|真实出款预占、消费及释放事件；旧批次无事件历史时不补造|
|S30|新建清算任务|联动|完整匹配的标准账单经确认后排程、租约执行、幂等过账及重试；非银行出款|
|S31|导入对账单|联动|标准 CSV 导入及 JSON 对账弹窗；无原始第三方适配|
|S32|对账差异处理|联动|案件流程，不直接补写余额|
|S33|新增管理员|联动|已有账号、密码、角色和状态|
|S34|角色权限配置|联动|已有角色配置及只读矩阵；无数据范围|
|S35|系统配置发布确认|联动|受控配置批量差异确认、版本冲突整批回滚；不含定时发布|
|S36|文件上传|联动|独立文件上传、类型和大小限制、主备存储及校验下载|
|S37|新建 API Key|联动|凭证有效期、一次性 Secret、IPv4/IPv6 CIDR 白名单及显式可信代理来源校验|
|S38|签名调试结果|联动|本地生成弹窗、哈希及签名|
|S39|收银台订单过期|联动|本地过期显示等待确认，关闭以服务端为准|
|S40|收银台支付失败|联动|仅明确 FAILED 显示失败，不无条件重试|

### 验收规则

- 每个视图分别核对正常、加载、空、失败、无权限及移动端；截取 1280×760 和移动端截图与原图对照。
- 检查 admin 写操作权限、重复提交锁、错误/冲突反馈，merchant 禁止跨商户、HMAC 仅 localhost；cashier 不因网络错误、未知或倒计时归零误判失败。
- 账单只使用 GoPay 标准化 CSV/JSON；管理网关当前 256 KiB 上限，页面限制 250 KiB，不擅自拆分同一业务日账单。
- 本轮手动 CI #79 已通过：https://github.com/ityuan/goPay/actions/runs/47120922595 。PR #8 已合并 main。后续继续本地 API 联调和逐图验收；真实资金清算、支付及银行出款仍留待本地运行阶段。


## 本轮 27 个部分视图复核（CI #80 通过，已合并 main）

- 新增联动 13 项：11、20、24、29、33、34、S07、S11、S13、S20、S23、S24、S35。
- 继续完善但仍为部分 6 项：03、07、23、45、S02、S21。
- 尚待实现剩余能力 8 项：40、49、53、54、57、S28、S36、S37。分别涉及通用文件中心、独立商户账号/凭证授权与轮换、真实支付方式重选和适配器呈现、管理员 MFA、通知投递尝试记录、通用上传及凭证策略。
- 合计：主视图 43 联动、9 部分、8 阻塞；二级视图 28 联动、5 部分、7 阻塞；总计 71 联动、14 部分、15 阻塞。原有阻塞 15 项不变。
- 无新增 Migration；管理网关仅对需要操作员审计的 Ledger 动作注入操作员字段，避免严格 JSON 校验拒绝普通查询。保留现有 RBAC、金额整数、生产交易开关限制和手动 CI 策略。
- 本轮手动 CI #80（https://github.com/ityuan/goPay/actions/runs/47139862472）已通过 Go build、race tests、MySQL 初始化和迁移测试、npm ci、Vue build；PR #9（https://github.com/ityuan/goPay/pull/9）已合并。尚未执行本地逐页验收，不能将联动统计当成原型视觉验收或真实资金闭环验收。


## 本轮剩余 14 个部分视图与关联阻塞项（CI #81 通过，已合并 main）

- 原 14 个部分视图中，10 个提升为联动：03、23、40、49、53、57、S02、S21、S28、S36；4 个仍为部分：07、45、54、S37。
- 原阻塞视图中，5 个提升为联动：26、27、43、S03、S22；2 个提升为部分：59、60。异常订单列表与可信查单已接入，S26 独立异常处置仍阻塞。
- 当前 main 状态：主视图 52 联动、5 部分、3 阻塞；二级视图 34 联动、1 部分、5 阻塞；合计 86 联动、6 部分、8 阻塞。
- Migration 019–023 新增交易事件/回调/通知/查单审计、商户扩展资料及结算计划、管理员 MFA、通用文件目录、独立商户账号/会话及 API Key 策略。历史记录不伪造补齐。通知与回调审计仅保留安全摘要；文件需启用可选对象存储，不提供病毒扫描；未知上传结果的孤儿对象治理待完善。
- 仍部分：07 结算计划执行；45 转账及会话退款申请；54 APP/H5/JSAPI；59 商户 MFA；60 细粒度权限与数据范围；S37 可信 IP 白名单。
- 仍阻塞：25 转账、32 冻结记录、41 服务状态、S12 插件连接测试、S25 发起转账、S26 异常独立处置、S29 冻结详情、S30 创建清算任务。
- 本轮手动 CI #81（https://github.com/ityuan/goPay/actions/runs/47238662395）验证提交 `73a8671bba1867679ac6ca1007c891aa6b8dbad9`，go、migration-runner、web 三项 Job 均成功；PR #10（https://github.com/ityuan/goPay/pull/10）已合并，文件树与 CI 验证提交完全一致。Migration 002–023 共 22 个版本；本地逐页截图及真实支付、资金清算和银行出款验收边界不变。


## 2026-12-04 剩余 14 个视图推进（CI #82 通过，PR #11 已合并）

- 基于 main `5d4a1ab04f0b5354bec258d4bb7086d0d5dc715c` 开发，PR #11 已合并至 main，合并提交 `a18db917b9cfebdb0d74cde14ba6e465ef14603a`。CI 验证头 `af29af38f50dabca40c01d6cead6640293d8fbd8`。
- PR #11 合并后 main：主视图 56 联动、4 部分、0 阻塞；二级视图 38 联动、2 部分、0 阻塞；合计 **94 联动、6 部分、0 阻塞**。此为代码清单状态，不替代逐页视觉验收。
- 剩余 6 个部分：07、25、45、54、S12、S25。07 已有人工复核及幂等 Ledger 余额预占，但真实银行出款执行仍未完成；S12 已有本地配置预检，但不代表上游连通，真实签名查单仍需已有同版本支付尝试。25/45/S25 转账账户核验及可信执行适配仍缺；54 APP/H5/JSAPI 尚缺官方适配。
- Migration 024–028 新增商户 MFA、数据范围及 IP 策略、出款预占事件、异常处置、清算任务/计划与转账申请。共 27 个迁移版本（002–028）。手动 CI #82（Run 47246067271）已通过 Go、migration-runner、web 三个 Job；验证提交 `af29af38f50dabca40c01d6cead6640293d8fbd8`，PR #11 已合并。
- 独立清算 Worker 启动（按现有 ledger DB 环境加载方式）：`go run ./cmd/ledger-settlement-worker`。只有已匹配且授权的标准账单可执行已有清算过账；计划快照仅供审批参考。
- 支付网关默认直接读取 TCP 对端地址。仅实际受控代理可通过 `--trusted-proxy-cidrs` 配置；入口须剥离不可信转发头并防止绕过代理；不能信任广泛网段。部署后需实测。
- 保持手动 CI；不启用真实支付、转账或银行出款开关。逐页截图及真实资金验收仍未完成。


## 2026-12-04 生产化与剩余视图推进（CI #83 通过，PR #12 已合并）

- 07 新增商户结算计划复核工作区：查看周期快照、最低金额、账面应付、已预占和建议金额；有 ledger:payout:prepare 权限的管理员可记录复核依据并准备或驳回。准备动作只创建幂等 PREPARED 出款批次及 Ledger 余额预占，不调用银行、不写银行流水、不确认到账。
- S12 新增本地配置预检：验证已保存加密配置、插件适配器构造、当前有效信任公钥和 HTTPS callback base。预检明确标记 network_request_performed=false；现有真实连接测试仍仅对已有派发尝试执行签名只读查单。
- 新增 Migration 029：为每个商户策略快照保存唯一复核决定、可信操作员、原因、幂等请求键、稳定出款批次和恢复状态；PREPARING 可用相同请求键恢复，不会重复预占。
- 25、45、S25 仍不核验真实收款账户、不调用银行转账；54 仍未实现 APP/H5/JSAPI 官方适配器。以上不能以页面或本地预检替代真实上游/银行能力。
- 当前仍为 94 联动、6 部分；本轮只提升 07 与 S12 的安全边界和工作流，不将其标记为完整资金执行或真实连接验收。
- 手动 CI #83（Run 47269489783）已通过，go、migration-runner、web 三个 Job 全部 success；验证提交 `1b703b5d661363542e98b8361d982fb8807c93ae`。PR #12 已 squash 合并至 main，合并提交 `1988a1f9a4644c95c90d5339d18abf331392fb3e`。保持 workflow_dispatch，不启用 push CI。


## CI #83 与 PR #12 合并记录

- CI #83 / Run 47269489783：Go、Migration Runner、Vue Web 三个 Job 全部 success，验证代码提交 `1b703b5d661363542e98b8361d982fb8807c93ae`。
- PR #12 已合并 main（squash），合并提交 `1988a1f9a4644c95c90d5339d18abf331392fb3e`。
- Migration 029 与 07/S12 本轮新增工作流进入 main。视图统计仍为 94 联动、6 部分、0 阻塞；代码联动统计不替代 100 个视图逐页视觉验收。


## 2026-12-04 转账执行、账户核验及移动支付适配（开发分支，尚未合并）

- 工作分支：`work/transfer-execution-app-h5-jsapi`。本节记录分支开发进度，不计入上文 main 分支 94 联动 / 6 部分的历史统计。
- **25 转账资金执行**：新增受控 Transfer Worker；复核后先通过 Ledger 建立幂等 PREPARED 预占，再调用渠道执行并按原转账号查单。明确区分 WAIT_USER_CONFIRM、EXECUTING、UNKNOWN、SUCCESS、FAILED；只有服务商成功事实、交易单号和成功时间齐备后才确认 Ledger。执行开关 `transfer.enabled` 默认 false。
- **45 商户退款与转账**：保留退款真实状态机、账号密码/MFA 重新认证和原商户退款号查询；商户端新增收款账户登记/停用、转账申请和详情。转账申请由独立管理员复核，申请人不能自审。
- **54 APP/H5/JSAPI**：支付宝 APP/WAP 参数签名、微信 APP/JSAPI 客户端签名及 H5 安全跳转；微信 H5 应用名称改为通道配置项。JSAPI 仅允许微信并要求格式有效的 payer_openid；H5 要求 HTTPS return_url 与合法 payer_client_ip。新增支付场景验证测试。
- **S25 转账账户核验及执行适配**：账户及实名分开加密保存、仅回显脱敏值；请求绑定 beneficiary_id/version，账户停用与新申请通过同一行锁串行化；旧版无收款账户快照的转账不得复核/执行。支付宝使用 `alipay.fund.trans.uni.transfer` / `alipay.fund.trans.common.query`；微信使用商家转账 API，支持完整多字段场景报备及 WAIT_USER_CONFIRM package_info。
- **资金安全边界**：渠道适配器在 dispatch marker 之前完成本地配置校验；轮询不得清空已取得的服务商单号/用户确认 package；失败释放 Ledger 预占失败时保持可重试状态；缺少服务商成功时间时不伪造 paid_at。账户核验状态只有服务商返回成功事实后才标记 VERIFIED。
- **测试与验收**：已新增支付宝统一转账签名响应/场景配置测试、微信转账确认凭据与成功事实测试、收款账户校验及脱敏测试、APP/H5/JSAPI 场景验证测试；`transfers_test.go` 覆盖申请人自审/自拒、独立复核、申请取消窗口及终态锁定；`go test -race ./...` 已通过。已补充 Transfer Worker 与 channel transfer RPC 的数据库/服务集成测试，并在 Web Job 中增加 Node 24 前端逻辑自动化测试；具体覆盖范围及首次 CI 结果见下方“测试缺口补齐记录”。尚未连接真实支付宝/微信商户沙箱；因此四项仍为“部分实现”，不得视为生产验收完成。
- **上线前置条件**：完成 Go build/race tests、migration-runner 和 web build；配置真实商户证书、公钥、支付宝转账场景名称、微信商家转账场景 ID 及完整报备字段；由财务/商户在沙箱完成真实转账申请、用户确认、查单、失败释放和重复请求验收后，才可通过受控变更开启 `transfer.enabled`。


### 本轮代码审查、边界修复与手动 CI 验证（2026-12-04）

- 复核四项功能的资金状态边界：保持“预占成功后才派发、派发不确定时查原单、服务商成功事实齐备才确认 Ledger”；未知状态不得自动释放余额，缺少成功时间/交易单号不得伪造成功。收款账户按 ID+版本绑定，停用/更新与申请通过事务行锁串行化。
- 修复 Migration 030 的 MySQL TEXT 默认值和字段依赖顺序；迁移版本计数按 migrations/002–030 共 29 条记录核对。迁移 CI 覆盖 clean install、legacy adoption、partial-schema refusal。
- 修复测试夹具边界：cashier selection 明确传 payment_scene；Alipay 签名成功响应包含业务成功 code；channel 乐观锁测试使用明确过期版本。Go build 与 race tests 均通过。
- **手动 CI #97**：https://github.com/ityuan/goPay/actions/runs/47302813090；提交 `b82dd6e683f2b44ffac3bc939f2b1d5530754d99`；Go、migration-runner、web 三个 Job 全部 success。Go Job 完成 `go build ./...` 与 `go test -race ./...`；Migration Job 完成 clean、legacy 与 partial-schema 测试；Web Job 完成 `npm ci` 与 `npm run build`。
- **尚未完成**：前端自动化测试框架与 UI 交互测试；Transfer Worker/渠道转账 RPC 的专用集成测试；真实支付宝/微信沙箱、用户确认、异步查单、失败释放与幂等重试验收；生产转账开关仍保持关闭。四个视图/功能仍标记为部分实现，不提升 94/6 统计，不代表视觉逐页验收。


### 2026-12-04 测试缺口补齐记录（CI #99 首轮反馈，修订待复验）

- **Transfer Worker**：新增 `transfer_worker_integration_test.go`，使用隔离 MySQL schema 和模拟 RPC，覆盖过期租约回收、服务商成功事实写入、Ledger 确认幂等、终态不重复领取、传输不可用后的退避重试、未知状态重查，以及缺少服务商交易号/成功时间时不确认成功。测试断言遵循 Worker 的语义：重试已可靠写入数据库时返回 nil，检查 state/attempts/next_at/lease_token，而不是要求调度函数把可恢复错误抛给上层。
- **Channel transfer RPC**：新增 `transfer_rpc_test.go`（参数校验先于配置读取、执行开关 fail-closed、管理 RPC 不暴露执行动作、转账号格式、配置损坏拒绝）；新增 `transfer_integration_test.go`，覆盖 MySQL 预留快照幂等、同一转账号参数冲突、无授权渠道拒绝、派发标记只允许一次及原转账号查单。集成测试还覆盖渠道配置加密 AAD 必须使用不可变 channel_code；修复 `transferAdapter` 解密配置时错误使用合成编码的问题。
- **Web 自动化测试**：新增 `transferForm.ts`，由真实 `TransferWorkspace.vue` 使用；新增 `web/tests/transferForm.test.ts` 六项 Node 24 测试，覆盖人民币精确分转、金额非法/越界、收款账户状态、申请号和原因校验、payload 规范化、并发重复提交拦截及失败后重试。新增 `npm test` 并纳入 Web CI，保持无新增第三方依赖。
- **CI #99 首轮**：https://github.com/ityuan/goPay/actions/runs/47305151452。Web 的 `npm test`、`npm run build` 成功；Migration Runner 成功；Go build 成功，但 `go test -race ./...` 暴露三个测试断言/模拟响应夹具问题（Worker 的持久化重试语义断言、Alipay signed response envelope fixture）。已修正 Worker 断言为验证 durable retry state，并改用与插件单测一致的 JSON RawMessage 签名响应 envelope；增加 Worker fixture eligibility 断言。**这些修订尚未重新执行 CI，不能记为通过。**
- **当前结论**：三个测试缺口已有自动化测试代码并接入 CI；Go 测试最终复验待完成。MySQL 集成测试仅在 CI 提供的隔离数据库运行，不会访问真实支付商户；前端测试不连接生产 API。保持 `transfer.enabled=false`。


### CI #100 复验结果（2026-12-04）

- Run #100：https://github.com/ityuan/goPay/actions/runs/47306522391，提交 `b793d6a`，结论 **failure**。
- Web Job：通过（`npm ci`、`npm test`、`npm run build`）。Migration Runner：通过。Go Job：`go build ./...` 通过，`go test -race ./...` 失败。
- Go 失败项：`TestTransferChannelReserveCreateAndQueryAreIdempotent` 返回 Alipay business result not confirmed；`TestTransferWorkerTimeoutSchedulesQueryRetryWithoutNewDispatch` 的测试先关闭 RPC 连接，随后错误地断言服务端 handler 被调用两次。
- CI #100 后修订：Worker 测试移除提前关闭 RPC 连接，使用模拟 provider Unavailable 响应并验证两次查询；Alipay 查询成功响应补齐 `code=10000`，并增强业务码错误诊断，便于定位真实返回码。以上改动已推送到工作分支，但尚未由后续 CI 复验。
- 当前验收状态：Web、Migration Runner 通过；Go 集成测试待 CI #101 复验。不得将 CI #100 标记为通过。


### CI #101 复验结果与下一轮修正（2026-12-04）

- Run #101：https://github.com/ityuan/goPay/actions/runs/47307939887，提交 `bcd7b39`，结论 **failure**。
- Web Job：成功（`npm ci`、`npm test`、`npm run build`）；Migration Runner：成功；Go build：成功；Go race tests：失败。
- 本次 Go 仅剩 `TestTransferWorkerTimeoutSchedulesQueryRetryWithoutNewDispatch` 一项失败。日志表明模拟 RPC handler 已按预期收到首次查询（计数为 1），而测试仍保留了上一版“关闭连接后 handler 不应被调用”的过期断言。首次查询和到期后的第二次查询均应由模拟 handler 收到；退避期间立即重入不应产生额外调用。
- 已修复测试断言：确认首次查询计数为 1、退避期间立即重入后仍为 1、将 `next_at` 置为到期后第二次查询计数为 2。该修正提交 `f1c7f1b`，尚待 CI #102 验证。
- CI #101 未通过，不得标记三个测试缺口全部验收，不合并 main，不开启真实转账执行。


### CI #102 最终复验结果（2026-12-04）

- Run #102：https://github.com/ityuan/goPay/actions/runs/47308490451，提交 `ea1d61b78f3111ffbdbc0c31ad2a6b7e081c348f`，结论 **success**。
- Go Job：`go build ./...` 与 `go test -race ./...` 全部通过，包含新增 Transfer Worker 与 Channel Transfer RPC 集成测试。
- Migration Runner：clean install、legacy adoption、partial-schema refusal 全部通过。
- Web：`npm ci`、`npm test`、`npm run build` 全部通过。
- 结论：本轮补齐的三类自动化测试已通过 CI #102。该结论仅代表代码构建、自动化测试与迁移测试通过，不代表真实支付宝/微信商户沙箱、真实用户确认、生产资金执行、银行出款或逐视图视觉验收完成。四项业务仍按真实验收情况标记，`transfer.enabled` 保持关闭；未合并 main。


### 四项功能整体代码审查与生产化准备（2026-12-04）

- 新增专项报告：`docs/transfer-production-readiness.md`，记录 25 转账资金执行、45 商户退款与转账流程、54 APP/H5/JSAPI、S25 转账账户核验及执行适配的代码审查结论、P1/P2 风险、测试可信范围和合并门槛。
- 审查确认 CI #102 的 Go / Migration / Web 三个 Job 全部通过；但发现两个需要代码修复的 P1：`transfer.enabled=false` 当前会停止所有转账 Worker，包括已派发单的查单/对账；微信转账 `transferFact` 未校验服务商返回的 `transfer_amount` 与本地订单金额一致。
- 另有 P1：渠道派发标记与外部请求之间存在进程崩溃窗口，必须建立人工核验、双人审批、审计和告警的恢复流程，不得直接重置派发标记重发。
- 真实支付宝/微信沙箱、APP/JSAPI/H5 真机端侧、可信代理 IP、return_url 域名策略、商户限额、浏览器 E2E 和生产运维 runbook 尚未完成。
- **合并决策：暂缓合并 main**。先修复 P1-1/P1-3 并重新跑全量 CI，再完善派发崩溃恢复 runbook；合并后继续保持 `transfer.enabled=false`，真实商户沙箱验收通过并另行审批前不得打开。
- 分支比较：工作分支相对 main ahead 167、behind 0；当前未创建本轮开放 PR；GitHub API 显示 main 和工作分支均未启用 branch protection。本轮未合并。



### 五阶段集中实施更新（2026-12-04）

- **代码修复**：转账开关关闭时仅停止新派发，已派发单继续查单和完成 Ledger 终态；微信转账 SUCCESS 必须核对服务商 `transfer_amount`。新增 Worker MySQL 集成测试和微信金额负向测试。
- **异常恢复**：新增 `docs/runbooks/transfer-unknown-recovery.md`，明确 UNKNOWN 止损、只读排查、服务商核验、双人审批及禁止重置 dispatch marker 重发。
- **本地沙箱**：新增 `docs/runbooks/local-provider-sandbox-acceptance.md`，列出隔离数据库、支付宝/微信凭据、APP/H5/JSAPI、转账终态和证据签字验收流程。实际真实沙箱尚未运行。
- **CI**：修复后的新代码必须手动执行 workflow_dispatch；CI #102 仅是修复前基线，不能代替本轮复验。
- **PR**：本轮建立 draft PR 用于 review 和 CI，不自动合并；生产开关保持关闭。


### PR #13 安全审查与资金一致性专项更新（2026-12-04）

- 新增 `docs/reviews/pr-13-security-and-funds-acceptance.md`，记录 56 文件 PR 审查范围、签名与金额核验问题、Ledger 状态流、H5 域名与可信 IP 风险。
- 核验微信 APP 支付 SDK 签名串与官方四行 canonical string 一致，并调整测试按官方规范独立验签。
- 微信转账服务商事实在所有状态下校验金额；新增 FAIL 缺失/错配金额负向测试。
- 新增 Worker 失败释放、WAIT_USER_CONFIRM 后成功、UNKNOWN 恢复成功测试；新增 Ledger payout FAILED/RELEASED hold 幂等测试。
- CI #103 早于这些新增提交，需对最新 PR head 重新手动执行 CI。当前没有真实商户沙箱凭据及本地运行环境，支付宝/微信 APP/H5/JSAPI 实测仍标记为未验收。
- 合并仍暂缓；H5 return_url 域名白名单、限额和 UNKNOWN 告警是剩余生产化项目。


### CI #105 复验记录（2026-12-04）

- [CI #105](https://github.com/ityuan/goPay/actions/runs/47315767918)，workflow_dispatch，验证提交 `5ffac05c78056f04bd2a9136be841476601b84fa`，结论 **success**，Go / migration-runner / web 三个 Job 均通过。
- Go build、`go test -race ./...` 均通过；日志确认 Trade、Channel、Ledger、Alipay、WeChat 包测试成功。CI #104 的微信 APP 签名换行符回归失败已通过复验。Web 的 npm ci/test/build 及 MySQL clean install/legacy adoption/partial-schema refusal 均成功。
- 本次仅确认 CI 验证范围；日志为包级结果，不等同逐个用例或真实渠道资金对账的独立验收。真实商户沙箱、APP/H5/JSAPI 真机、真实 Ledger 对账尚未执行。H5 商户域名白名单、商户及渠道限额、UNKNOWN 告警工单仍待完善。
- PR #13 保持 Draft、未合并；本次仅追加验收文档，不改变业务代码或生产开关。真实支付闭环及银行出款仍按既定本地验收安排执行。


## 系统配置中心 V2（CI #111 通过，待本地浏览器与 ServBay 验收）

Admin 系统配置页面升级为基础配置、支付配置、安全配置、通知配置、对象存储、存储策略、服务监控七个分类。保留现有导航和绿色主题，敏感凭据仅输入新值，不可回显；普通配置按分类保存，对象存储相关三个分类作为同一原子快照保存。无草稿、发布、版本历史；数据库 version 仅用于并发 CAS。对象存储配置保存后，下一次文件操作读取新快照并按需重建客户端；监控在下一轮检查时读取新配置，不重启服务。服务状态新增对象存储 READY/DISABLED/PENDING/UNAVAILABLE。Merchant、Cashier 不新增配置权限。

- ClamAV 服务、依赖、配置、扫描状态字段及 UI 扫描文案均已移除；文件类型/大小限制、SHA-256、RBAC、主备同步和 SSE 保留，不将这些能力描述为病毒检测。
- 文件模块默认关闭；不启用 MinIO 时核心系统仍可运行。文件操作只有在启用对象存储并完成配置后才可用。
- CI #111（Run ID `47400572679`）在代码提交 `f036439378a3fda164eb176bffb1db26357245bd` 上 Go、Migration Runner、Web 三个 Job 全部通过。PR #14 仍为 Draft，尚未合并。
- 本地待验收：Mac + ServBay 无 MinIO 启动；MinIO 主备上传/下载与故障切换；SSE-KMS；禁用/重新启用；配置换密钥；独立备份恢复。Bucket 公共访问策略须由部署人员核实；`files/` 通用文件自动过期与目录清理、孤儿对象治理仍未实现。

详见 `docs/system-config-v2.md`。

## 2026-12-05 商户名称展示

admin、merchant 的商户 ID 展示统一改为商户名，覆盖通用列表/详情、转账、账户安全、账号密码确认、通道使用统计、结算计划及商户选择器。真实商户编号 `merchant_code` 保留，内部主键仍用于查询、授权和提交。

公开网关仅根据已授权结果中的 `merchant_id` / `MerchantID`，通过私有 `merchant.names` 分批解析名称；不读取全量商户列表，也不增加公开商户枚举接口。返回中的原 ID 和整数金额保持原值。平台范围显示“平台”或“平台汇总”；缺失名称或解析不可用时显示“商户名称暂不可用”。

`merchant_name` 为响应展示字段。将读取结果回填到表单后，保存资料或移除授权时剔除该展示字段，保持原有严格接口校验。

验证：隔离数据库全量 Go race 测试、前端 31 项测试及生产构建通过。

## 2026-12-05 状态中文展示

列表、筛选项、通用详情（含嵌套记录和状态变化）、转账/调账/对账/结算任务/服务检查等状态使用统一中文展示。额度预占的 RESERVED / CONFIRMED / RELEASED 分别显示“已预占 / 已确认占用 / 已释放”，详情与列表使用相同口径。通知待投递、账户验证中等状态按上下文区分。HTTP 状态码不翻译，接口枚举和状态判断保持原值；未识别的新枚举显示“未知状态（原值）”。验证通过：前端 34 项测试、生产构建、额度详情与嵌套状态 SSR 渲染（含 HTTP 200 保留）。

## 2026-12-05 系统配置表单

基础、支付、安全、通知配置使用类型化表单，不再要求手工编辑 JSON：名称/HTTPS 地址为文本输入，有效期为带单位与范围的数字输入，通知重试间隔为可增删的有序列表（1–12 项，严格递增）。业务时区及转账开关保留只读，布尔值显示“已开启/已关闭”。确认弹窗用普通文字展示变更前后值。

存储格式和配置接口保持兼容，仍按原键、数据类型及版本号保存；未识别的配置仅供查看。保留权限校验、版本冲突保护、保存确认及表单内验证。验证通过：前端 38 项测试、生产构建，以及用本地只读配置快照渲染四个分类和无写权限账号的 SSR 检查。未执行真实配置写入。
