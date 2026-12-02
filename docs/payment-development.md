# 支付领域下一阶段基线

本次新增 trade-rpc 只读订单列表、纯状态机、支付宝 RSA2 请求签名/通知验签以及微信支付 APIv3 请求签名/消息验签基础。
参考官方规则：
- 支付宝通知验签：https://help.alipay.com/support/help_detail.htm?help_id=491081
- 微信 APIv3 请求签名：https://pay.wechatpay.cn/doc/v3/merchant/4012365336
- 微信签名验签：https://pay.wechatpay.cn/doc/v3/merchant/4012365352

尚未实现：实际 Pay/Query/Close/Refund 适配器、证书/公钥 ID 轮换、微信 AES-GCM 回调解密、可信回调与订单核对、订单状态持久化、Outbox、实际支付派发、跨 RPC 恢复、商户开放 API 验签中间件和限额事务写入联动。通道服务保留执行禁用开关，不能以签名测试通过代替真实支付联调。

订单状态机不允许未知状态通过本地超时直接释放额度；真实支付事实迟到时须持久化异常并补记额度，幂等消费。系统支付开关不可从后台打开，直到上述闭环完成。
