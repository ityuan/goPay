package trade

import (
	"strings"
	"testing"
)

func TestTransferBeneficiaryValidationAndMasking(t *testing.T) {
	cases := []struct {
		name string
		q    BeneficiaryCreateRequest
		want bool
	}{
		{"alipay login", BeneficiaryCreateRequest{MerchantID: 1, BeneficiaryRef: "payee_001", ChannelID: 2, ProviderCode: "alipay", AccountType: "ALIPAY_LOGONID", Account: "payee@example.com", AccountName: "张三"}, true},
		{"alipay user id", BeneficiaryCreateRequest{MerchantID: 1, BeneficiaryRef: "payee_002", ChannelID: 2, ProviderCode: "alipay", AccountType: "ALIPAY_USERID", Account: "2088102000275795", AccountName: "张三"}, true},
		{"wechat openid", BeneficiaryCreateRequest{MerchantID: 1, BeneficiaryRef: "payee_003", ChannelID: 3, ProviderCode: "wechat", AccountType: "WECHAT_OPENID", Account: "o_MYE42l80oelYMDE34nYD456Xoy", AccountName: "张三"}, true},
		{"unsupported alipay account type", BeneficiaryCreateRequest{MerchantID: 1, BeneficiaryRef: "payee_004", ChannelID: 2, ProviderCode: "alipay", AccountType: "BANK_CARD", Account: "6222000000000000", AccountName: "张三"}, false},
		{"wechat name too long in bytes", BeneficiaryCreateRequest{MerchantID: 1, BeneficiaryRef: "payee_005", ChannelID: 3, ProviderCode: "wechat", AccountType: "WECHAT_OPENID", Account: "o_MYE42l80oelYMDE34nYD456Xoy", AccountName: strings.Repeat("张", 50)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validBeneficiary(tc.q); got != tc.want {
				t.Fatalf("validBeneficiary()=%v want %v", got, tc.want)
			}
		})
	}
	if got := maskBeneficiaryAccount("alipay", "ALIPAY_USERID", "2088102000275795"); got != "2088****5795" {
		t.Fatalf("Alipay user id mask %q", got)
	}
	if got := maskBeneficiaryAccount("alipay", "ALIPAY_LOGONID", "payee@example.com"); got != "p***@example.com" {
		t.Fatalf("Alipay login mask %q", got)
	}
	if got := maskBeneficiaryAccount("wechat", "WECHAT_OPENID", "o_MYE42l80oelYMDE34nYD456Xoy"); got != "o_MY****6Xoy" {
		t.Fatalf("WeChat OpenID mask %q", got)
	}
	if got := maskBeneficiaryName("张三"); got != "张*" {
		t.Fatalf("recipient name mask %q", got)
	}
}
