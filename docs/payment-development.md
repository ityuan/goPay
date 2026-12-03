# 第三阶段：支付交易链路（开发、非生产）

## 已编写的实际代码
- route.select：支付方式、商户、通道组、具体通道授权、插件状态、两层单笔/日额度/滚动限频预检查。固定、MySQL 持久轮询游标、权重随机。最终预占时复查配置版本、分组、费率及授权。暂不支持明确拒绝后的自动改选。
- merchant.open.authenticate：HMAC-SHA256；5 分钟时间偏差；MySQL credential+nonce 哈希唯一约束；凭证状态及商户状态。Nonce 保留至少 11 分钟，清理任务待补。
- POST /open/v1/payments、GET /open/v1/payments/{order_no}。业务单和幂等键事务落库，支付单先持久化。金额整数分，只支持 CNY。
- 交易执行私有 RPC 9113：双层预占和加密配置快照同事务；通道层与交易层双 CAS，防重复派发。原始未知单号恢复，不自动换通道。系统与插件开关默认禁用。
- 支付宝当面付扫码：precreate/query/close、签名响应及异步通知、金额/卖家身份核对。TRADE_CLOSED 存在退款后关闭歧义，保守不自动释放，仍需明确无扣款证据。
- 微信 Native：下单、查单、关单，RSA 签名及平台公钥 ID/证书序列号验签，AES-256-GCM 回调解密及订单核对。固定可信公钥快照，轮换策略待补。
- /callback/v1/{pay_no}：先校验上游事实，事务持久化订单状态、异常及额度事件后返回对应上游确认。不能通过管理端或商户 API 直接修改成功状态。
- Worker 9114：持久任务租约、主动查询、超时关单、额度 Outbox 消费后生成商户通知；签名通知失败按系统重试间隔重投，HTTPS 公网 DNS 固定地址、不重定向。未实现通知人工重投页面。
- 收银台：同一 Vue 响应式页面支持 PC 与手机浏览器，访问订单专属 HMAC token，3 秒轮询、二维码及明确结果状态。仅展示 API 选择的扫码方式；手机同设备调起 APP/H5/JSAPI 未实现。

## 开放 API 约定
请求头 X-Api-Key、X-Timestamp（Unix 秒）、X-Nonce、X-Signature（hex）、POST 必填 Idempotency-Key。Nonce 和幂等键为 16–128 位 ASCII 字母数字下划线连字符。签名七行：HTTP method、未编码 ASCII 路径、规范查询字符串（此两接口要求空）、时间戳、nonce、原始 body SHA256 hex、幂等键。每次重试必须换 nonce 和时间戳，保持原幂等键及业务参数。GET 无 body/幂等键。响应中 cashier_url 为相对路径，部署时由受信任前端 origin 拼接；token 在 fragment 不进入 HTTP URL，禁止记录或泄露。支付开关关闭时创建返回 503，查询已存在的订单仍可执行。

通知 POST JSON，X-Event-Id 和 Idempotency-Key 均为稳定 event_id。使用商户最新启用凭证签名，X-Api-Key 标识验签密钥；签名同上（使用通知 URL 的 escaped path 和规范 query）；HTTP 200 且响应正文为 success 才视为确认。接收端按 event_id 幂等。

## 官方参考
- https://developer.alibaba.com/docs/api.htm?apiId=862&docType=4
- https://developer.alibaba.com/docs/doc.htm?articleId=757&docType=4&treeId=180
- https://pay.wechatpay.cn/doc/v3/merchant/4012791877
- https://pay.wechatpay.cn/doc/v3/merchant/4012791880
- https://pay.wechatpay.cn/doc/v3/merchant/4012791881
- https://pay.wechatpay.cn/doc/v3/merchant/4012791882

## 明确未验收
系统 payment.enabled 仍 false 且只读；两个插件 Implemented 仍 false，不允许管理端启用。禁止修改保护绕过生产验收。真实上游商户资质、测试凭证、证书轮换、支付退款、H5/APP/JSAPI、资金账务、服务 mTLS、Redis 热更新、全链路故障注入、路由确定拒绝后换通道、未获得预占快照的过期恢复、重试/查询吞吐及完整前端验收仍需完善。Worker 扫描与 Outbox 是 MySQL 轮询的开发实现，不是最终 Redis Streams 部署。
