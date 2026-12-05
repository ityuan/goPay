package wechat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/provider"
)

func (n Native) mobilePrecreate(ctx context.Context, o contract.ScanOrder) (contract.Result, error) {
	var path string
	body := map[string]any{
		"appid": n.AppID, "mchid": n.MchID, "description": o.Subject,
		"out_trade_no": o.PayNo, "time_expire": o.ExpiresAt.Format(time.RFC3339),
		"notify_url": n.NotifyURL, "amount": map[string]any{"total": o.Amount, "currency": "CNY"},
	}
	switch o.PaymentScene {
	case "JSAPI":
		if o.PayerOpenID == "" {
			return contract.Result{}, errors.New("WeChat JSAPI payer openid required")
		}
		path = "/v3/pay/transactions/jsapi"
		body["payer"] = map[string]string{"openid": o.PayerOpenID}
	case "APP":
		path = "/v3/pay/transactions/app"
	case "H5":
		if o.ClientIP == "" || !strings.HasPrefix(o.ReturnURL, "https://") || strings.TrimSpace(n.H5AppName) == "" || len([]rune(n.H5AppName)) > 64 {
			return contract.Result{}, errors.New("WeChat H5 requires trusted client IP, HTTPS return URL and configured app name")
		}
		returnURL, err := url.Parse(o.ReturnURL)
		if err != nil || returnURL.Scheme != "https" || returnURL.Hostname() == "" || returnURL.User != nil || returnURL.Fragment != "" {
			return contract.Result{}, errors.New("invalid H5 application URL")
		}
		path = "/v3/pay/transactions/h5"
		body["scene_info"] = map[string]any{
			"payer_client_ip": o.ClientIP,
			"h5_info":         map[string]string{"type": "Wap", "app_name": n.H5AppName, "app_url": o.ReturnURL},
		}
	default:
		return contract.Result{}, errors.New("unsupported mobile payment scene")
	}
	code, raw, err := n.request(ctx, "POST", path, body)
	if err != nil {
		return contract.Result{}, err
	}
	if code != 200 {
		return contract.Result{}, errors.New("WeChat mobile prepay not confirmed")
	}
	if o.PaymentScene == "H5" {
		var v struct {
			H5URL string `json:"h5_url"`
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return contract.Result{}, err
		}
		u, parseErr := url.Parse(v.H5URL)
		if parseErr != nil || u.Scheme != "https" || u.Hostname() != "wx.tenpay.com" || u.User != nil || len(v.H5URL) > 4096 {
			return contract.Result{}, errors.New("invalid WeChat H5 payment URL")
		}
		u.Query().Set("redirect_url", o.ReturnURL)
		q := u.Query()
		q.Set("redirect_url", o.ReturnURL)
		u.RawQuery = q.Encode()
		return contract.Result{Status: contract.Paying, Amount: o.Amount, Currency: o.Currency, PresentationType: "redirect", Presentation: u.String()}, nil
	}
	var v struct {
		PrepayID string `json:"prepay_id"`
	}
	if err = json.Unmarshal(raw, &v); err != nil || v.PrepayID == "" || len(v.PrepayID) > 256 {
		return contract.Result{}, errors.New("WeChat prepay ID missing")
	}
	nonce, err := auth.Random(18)
	if err != nil {
		return contract.Result{}, err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	presentationType := "app"
	params := map[string]string{}
	if o.PaymentScene == "JSAPI" {
		pkg := "prepay_id=" + v.PrepayID
		message := []byte(n.AppID + "\n" + timestamp + "\n" + nonce + "\n" + pkg + "\n")
		signature, signErr := provider.SignRSA2(n.PrivateKey, message)
		if signErr != nil {
			return contract.Result{}, signErr
		}
		params = map[string]string{"appId": n.AppID, "timeStamp": timestamp, "nonceStr": nonce, "package": pkg, "signType": "RSA", "paySign": signature}
		presentationType = "jsapi"
	} else {
		// WeChat APP v3 signing string is appId, timestamp, nonce, prepay_id.
		message := []byte(n.AppID + "\n" + timestamp + "\n" + nonce + "\n" + v.PrepayID + "\n")
		signature, signErr := provider.SignRSA2(n.PrivateKey, message)
		if signErr != nil {
			return contract.Result{}, signErr
		}
		params = map[string]string{"appid": n.AppID, "partnerid": n.MchID, "prepayid": v.PrepayID, "package": "Sign=WXPay", "noncestr": nonce, "timestamp": timestamp, "sign": signature}
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return contract.Result{}, err
	}
	if len(encoded) > 4096 {
		return contract.Result{}, fmt.Errorf("WeChat payment presentation too large")
	}
	return contract.Result{Status: contract.Paying, Amount: o.Amount, Currency: o.Currency, PresentationType: presentationType, Presentation: string(encoded)}, nil
}
