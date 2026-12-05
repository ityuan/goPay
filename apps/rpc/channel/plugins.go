package channel

// Compiled-in descriptors only. Production execution remains gated by the
// global feature flags and each channel's explicit enabled state.
type Plugin struct {
	Code        string        `json:"code"`
	Name        string        `json:"name"`
	Method      string        `json:"method"`
	Implemented bool          `json:"implemented"`
	Fields      []PluginField `json:"fields"`
}
type PluginField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
}

var plugins = []Plugin{
	{Code: "alipay_api", Name: "支付宝官方", Method: "alipay", Implemented: true, Fields: []PluginField{
		{Key: "app_id", Label: "应用 APPID", Required: true},
		{Key: "seller_id", Label: "支付宝收款账户 ID", Required: true},
		{Key: "private_key", Label: "应用私钥", Secret: true, Required: true},
		{Key: "alipay_public_key", Label: "支付宝公钥", Secret: true, Required: true},
		{Key: "transfer_scene_name", Label: "支付宝转账场景名称（启用转账时必填）"},
	}},
	{Code: "wechat_api", Name: "微信支付官方", Method: "wechat", Implemented: true, Fields: []PluginField{
		{Key: "app_id", Label: "应用 APPID", Required: true},
		{Key: "mch_id", Label: "商户号", Required: true},
		{Key: "serial_no", Label: "证书序列号", Required: true},
		{Key: "private_key", Label: "商户私钥", Secret: true, Required: true},
		{Key: "api_v3_key", Label: "API v3 密钥", Secret: true, Required: true},
		{Key: "platform_public_key", Label: "平台公钥", Secret: true, Required: true},
		{Key: "platform_key_id", Label: "微信支付公钥 ID / 证书序列号", Required: true},
		{Key: "h5_app_name", Label: "微信 H5 应用名称（使用 H5 支付时必填）"},
		{Key: "transfer_scene_id", Label: "商家转账场景 ID（启用转账时必填）"},
		{Key: "transfer_scene_report_infos", Label: "转账场景报备信息 JSON 数组（启用转账时必填）"},
		{Key: "transfer_scene_info_type", Label: "旧版单项报备类型（兼容字段）"},
		{Key: "transfer_scene_info_content", Label: "旧版单项报备内容（兼容字段）"},
	}},
}

func pluginByCode(code string) (Plugin, bool) {
	for _, p := range plugins {
		if p.Code == code {
			return p, true
		}
	}
	return Plugin{}, false
}
