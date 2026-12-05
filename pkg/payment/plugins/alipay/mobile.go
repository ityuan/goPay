package alipay

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

func (a Scan) mobilePresentation(o contract.ScanOrder) (contract.Result, error) {
	endpoint := a.endpoint()
	if endpoint == "" || a.AppID == "" || a.SellerID == "" || a.PrivateKey == nil || !strings.HasPrefix(a.NotifyURL, "https://") {
		return contract.Result{}, errors.New("Alipay mobile payment configuration incomplete")
	}
	if o.PaymentScene == "H5" && (!strings.HasPrefix(o.ReturnURL, "https://") || len(o.ReturnURL) > 2048) {
		return contract.Result{}, errors.New("Alipay WAP return URL must be HTTPS")
	}
	productCode := "QUICK_MSECURITY_PAY"
	method := "alipay.trade.app.pay"
	if o.PaymentScene == "H5" {
		productCode = "QUICK_WAP_WAY"
		method = "alipay.trade.wap.pay"
	}
	mins := int(time.Until(o.ExpiresAt) / time.Minute)
	if mins < 1 {
		return contract.Result{}, errors.New("insufficient payment lifetime")
	}
	biz, err := json.Marshal(map[string]string{
		"out_trade_no":    o.PayNo,
		"total_amount":    fmt.Sprintf("%d.%02d", o.Amount/100, o.Amount%100),
		"subject":         o.Subject,
		"product_code":    productCode,
		"timeout_express": fmt.Sprintf("%dm", mins),
	})
	if err != nil {
		return contract.Result{}, err
	}
	params := map[string]string{
		"app_id": a.AppID, "method": method, "format": "JSON", "charset": "utf-8",
		"sign_type": "RSA2", "timestamp": time.Now().In(china).Format("2006-01-02 15:04:05"),
		"version": "1.0", "notify_url": a.NotifyURL, "biz_content": string(biz),
	}
	if o.PaymentScene == "H5" {
		params["return_url"] = o.ReturnURL
	}
	signature, err := SignRequest(a.PrivateKey, params)
	if err != nil {
		return contract.Result{}, err
	}
	params["sign"] = signature
	values := url.Values{}
	for k, v := range params {
		values.Set(k, v)
	}
	presentation := values.Encode()
	resultType := "app"
	if o.PaymentScene == "H5" {
		presentation = endpoint + "?" + presentation
		resultType = "redirect"
	}
	if len(presentation) > 4096 {
		return contract.Result{}, errors.New("Alipay payment presentation too large")
	}
	return contract.Result{Status: contract.Paying, Amount: o.Amount, Currency: o.Currency, PresentationType: resultType, Presentation: presentation}, nil
}
