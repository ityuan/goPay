package trade

import "testing"

func validPaymentRequest() CreateRequest {
	return CreateRequest{MerchantID: 1, IdempotencyKey: "idem_payment_scene_001", Payment: CreatePayment{
		MerchantOrderNo: "merchant_order_001", Subject: "test payment", Amount: 100, Currency: "CNY",
		PaymentMethod: "alipay", PaymentScene: "NATIVE", NotifyURL: "https://merchant.example/notify",
		ExpireSeconds: 300,
	}}
}

func TestPaymentSceneValidation(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*CreateRequest)
		wantErr bool
	}{
		{"alipay native", func(r *CreateRequest) {}, false},
		{"alipay app", func(r *CreateRequest) { r.Payment.PaymentScene = "APP" }, false},
		{"alipay h5", func(r *CreateRequest) {
			r.Payment.PaymentScene = "H5"
			r.Payment.ReturnURL = "https://merchant.example/return"
			r.Payment.PayerClientIP = "203.0.113.10"
		}, false},
		{"wechat jsapi", func(r *CreateRequest) {
			r.Payment.PaymentMethod = "wechat"
			r.Payment.PaymentScene = "JSAPI"
			r.Payment.PayerOpenID = "o_MYE42l80oelYMDE34nYD456Xoy"
		}, false},
		{"wechat h5", func(r *CreateRequest) {
			r.Payment.PaymentMethod = "wechat"
			r.Payment.PaymentScene = "H5"
			r.Payment.ReturnURL = "https://merchant.example/return"
			r.Payment.PayerClientIP = "203.0.113.10"
		}, false},
		{"alipay jsapi", func(r *CreateRequest) {
			r.Payment.PaymentScene = "JSAPI"
			r.Payment.PayerOpenID = "o_MYE42l80oelYMDE34nYD456Xoy"
		}, true},
		{"invalid jsapi openid", func(r *CreateRequest) {
			r.Payment.PaymentMethod = "wechat"
			r.Payment.PaymentScene = "JSAPI"
			r.Payment.PayerOpenID = "bad"
		}, true},
		{"unused openid", func(r *CreateRequest) { r.Payment.PayerOpenID = "o_MYE42l80oelYMDE34nYD456Xoy" }, true},
		{"cashier app", func(r *CreateRequest) { r.Payment.PaymentMethod = "cashier"; r.Payment.PaymentScene = "APP" }, true},
		{"h5 invalid ip", func(r *CreateRequest) {
			r.Payment.PaymentScene = "H5"
			r.Payment.ReturnURL = "https://merchant.example/return"
			r.Payment.PayerClientIP = "not-an-ip"
		}, true},
		{"h5 missing return url", func(r *CreateRequest) { r.Payment.PaymentScene = "H5"; r.Payment.PayerClientIP = "203.0.113.10" }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := validPaymentRequest()
			tc.mutate(&r)
			err := r.validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("validate() error=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
