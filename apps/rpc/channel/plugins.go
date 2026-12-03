package channel

// Compiled-in descriptors only. Implemented=false deliberately prevents
// payment execution until the real official adapter and tests are supplied.
type Plugin struct {
 Code string `json:"code"`
 Name string `json:"name"`
 Method string `json:"method"`
 Implemented bool `json:"implemented"`
 Fields []PluginField `json:"fields"`
}
type PluginField struct {
 Key string `json:"key"`
 Label string `json:"label"`
 Secret bool `json:"secret"`
}
var plugins=[]Plugin{
 {Code:"alipay_api",Name:"支付宝官方",Method:"alipay",Fields:[]PluginField{{"app_id","应用 APPID",false},{"seller_id","支付宝收款账户 ID",false},{"private_key","应用私钥",true},{"alipay_public_key","支付宝公钥",true}}},
 {Code:"wechat_api",Name:"微信支付官方",Method:"wechat",Fields:[]PluginField{{"app_id","应用 APPID",false},{"mch_id","商户号",false},{"serial_no","证书序列号",false},{"private_key","商户私钥",true},{"api_v3_key","API v3 密钥",true},{"platform_public_key","平台公钥",true},{"platform_key_id","微信支付公钥 ID / 证书序列号",false}}},
}
func pluginByCode(code string)(Plugin,bool){for _,p:=range plugins{if p.Code==code{return p,true}};return Plugin{},false}

