package wechat

import(
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/rsa"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "strings"
 "strconv"
 "regexp"
 "time"

 "github.com/ityuan/goPay/pkg/auth"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/provider"
)
const gateway="https://api.mch.weixin.qq.com"
type TrustedKey struct{PublicKey *rsa.PublicKey;ValidFrom time.Time;ValidUntil *time.Time}
type Native struct{
 AppID,MchID,MerchantSerial,PlatformKeyID,NotifyURL string
 PrivateKey *rsa.PrivateKey
 PlatformKey *rsa.PublicKey
 PlatformKeys map[string]TrustedKey
 APIv3Key []byte
 Transport http.RoundTripper // test seam; never user-supplied network destination
}
var _ contract.ScanAdapter=Native{}
var _ contract.RefundAdapter=Native{}
func header(h http.Header,k string)string{v:=h.Values(k);if len(v)!=1{return ""};return v[0]}
func(n Native) verify(h http.Header,body []byte)error{
 serial:=header(h,"Wechatpay-Serial");timestamp:=header(h,"Wechatpay-Timestamp")
 if len(n.PlatformKeys)>0{
  trusted,ok:=n.PlatformKeys[serial];if !ok||trusted.PublicKey==nil{return errors.New("untrusted WeChat public key ID")}
  unix,e:=strconv.ParseInt(timestamp,10,64);if e!=nil{return errors.New("invalid WeChat signature timestamp")};signedAt:=time.Unix(unix,0)
  if !trusted.ValidFrom.IsZero()&&signedAt.Before(trusted.ValidFrom)||trusted.ValidUntil!=nil&&!signedAt.Before(*trusted.ValidUntil){return errors.New("WeChat key outside validity window")}
  return VerifyMessage(trusted.PublicKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
 }
 if n.PlatformKeyID==""||serial!=n.PlatformKeyID{return errors.New("untrusted WeChat public key ID")}
 return VerifyMessage(n.PlatformKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
}
func(n Native) request(ctx context.Context,method,path string,input any)(int,[]byte,error){
 var body []byte;var e error
 if input!=nil{body,e=json.Marshal(input);if e!=nil{return 0,nil,e}}
 nonce,e:=auth.Random(18);if e!=nil{return 0,nil,e}
 sig,e:=SignRequest(n.PrivateKey,n.MchID,n.MerchantSerial,method,path,nonce,time.Now(),body);if e!=nil{return 0,nil,e}
 h:=http.Header{"Authorization":[]string{sig},"Accept":[]string{"application/json"},"Content-Type":[]string{"application/json"}}
 status,headers,b,e:=provider.Do(ctx,n.Transport,method,gateway+path,h,bytes.NewReader(body));if e!=nil{return 0,nil,e}
 // A close response may be empty. Never release quota based on its status
 // alone: the caller must follow with a signed query confirming CLOSED.
 if status==204&&len(b)==0{return status,b,nil}
 if e=n.verify(headers,b);e!=nil{return 0,nil,e}
 return status,b,nil
}
func(n Native) Precreate(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o)||o.Subject==""||!o.ExpiresAt.After(time.Now())||!strings.HasPrefix(n.NotifyURL,"https://")||n.AppID==""||n.MchID==""{return contract.Result{},errors.New("invalid native order")}
 body:=map[string]any{"appid":n.AppID,"mchid":n.MchID,"description":o.Subject,"out_trade_no":o.PayNo,"time_expire":o.ExpiresAt.Format(time.RFC3339),"notify_url":n.NotifyURL,"amount":map[string]any{"total":o.Amount,"currency":"CNY"}}
 code,b,e:=n.request(ctx,"POST","/v3/pay/transactions/native",body);if e!=nil{return contract.Result{},e}
 var v struct{CodeURL string `json:"code_url"`}
 if code!=200||json.Unmarshal(b,&v)!=nil||!strings.HasPrefix(v.CodeURL,"weixin://")||len(v.CodeURL)>4096{return contract.Result{},errors.New("native creation not confirmed")}
 return contract.Result{Status:contract.Paying,Amount:o.Amount,Currency:o.Currency,PresentationType:"qr",Presentation:v.CodeURL},nil
}
func(n Native) QueryOrder(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o){return contract.Result{},errors.New("invalid order")}
 path:="/v3/pay/transactions/out-trade-no/"+o.PayNo+"?mchid="+url.QueryEscape(n.MchID)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.Result{},e};if code!=200{return contract.Result{},errors.New("query not confirmed")}
 return n.fact(o,b)
}
func(n Native) CloseOrder(ctx context.Context,o contract.ScanOrder)error{
 if !provider.ValidOrder(o){return errors.New("invalid order")}
 code,_,e:=n.request(ctx,"POST","/v3/pay/transactions/out-trade-no/"+o.PayNo+"/close",map[string]string{"mchid":n.MchID})
 if e!=nil{return e};if code!=204{return errors.New("close not acknowledged")};return nil
}
type resource struct{
 Algorithm string `json:"algorithm"`
 Ciphertext string `json:"ciphertext"`
 Nonce string `json:"nonce"`
 AAD string `json:"associated_data"`
}
func decrypt(key []byte,r resource)([]byte,error){
 if len(key)!=32||r.Algorithm!="AEAD_AES_256_GCM"{return nil,errors.New("invalid resource algorithm/key")}
 b,e:=base64.StdEncoding.DecodeString(r.Ciphertext);if e!=nil{return nil,e}
 block,e:=aes.NewCipher(key);if e!=nil{return nil,e};g,e:=cipher.NewGCM(block);if e!=nil{return nil,e}
 if len(r.Nonce)!=g.NonceSize(){return nil,errors.New("invalid resource nonce")}
 return g.Open(nil,[]byte(r.Nonce),b,[]byte(r.AAD))
}
func(n Native) Callback(o contract.ScanOrder,h http.Header,b []byte)(contract.Result,error){
 if len(b)>1<<20{return contract.Result{},errors.New("notification too large")}
 if e:=n.verify(h,b);e!=nil{return contract.Result{},e}
 var v struct{Event string `json:"event_type"`;Resource resource `json:"resource"`}
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e};if v.Event!="TRANSACTION.SUCCESS"{return contract.Result{},errors.New("unsupported event")}
 plain,e:=decrypt(n.APIv3Key,v.Resource);if e!=nil{return contract.Result{},e}
 result,e:=n.fact(o,plain);if e!=nil{return result,e};if result.Status!=contract.Success{return contract.Result{},errors.New("non-success notification")};return result,nil
}
func(n Native) fact(o contract.ScanOrder,b []byte)(contract.Result,error){
 var v struct{
  AppID string `json:"appid"`;MchID string `json:"mchid"`;PayNo string `json:"out_trade_no"`;TradeNo string `json:"transaction_id"`;State string `json:"trade_state"`;TradeType string `json:"trade_type"`;PaidAt string `json:"success_time"`
  Amount struct{Total int64 `json:"total"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e}
 if !provider.ValidOrder(o)||v.AppID!=n.AppID||v.MchID!=n.MchID||v.PayNo!=o.PayNo||v.Amount.Total!=o.Amount||v.Amount.Currency!=o.Currency{return contract.Result{},errors.New("WeChat fact does not match local order")}
 result:=contract.Result{Amount:o.Amount,Currency:o.Currency,ChannelTradeNo:v.TradeNo}
 switch v.State{
 case "SUCCESS":
  paid,e:=time.Parse(time.RFC3339,v.PaidAt);if e!=nil||v.TradeNo==""||v.TradeType!="NATIVE"{return contract.Result{},errors.New("invalid success evidence")};result.Status=contract.Success;result.PaidAt=paid
 case "NOTPAY","USERPAYING":result.Status=contract.Paying
 case "CLOSED":result.Status=contract.Closed
 default:result.Status=contract.Unknown
 }
 return result,nil
}

func(n Native) CreateRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund")}
 body:=map[string]any{"out_trade_no":o.PayNo,"out_refund_no":r.RefundNo,"reason":r.Reason,"notify_url":r.NotifyURL,"amount":map[string]any{"refund":r.Amount,"total":o.Amount,"currency":r.Currency}}
 code,b,e:=n.request(ctx,"POST","/v3/refund/domestic/refunds",body);if e!=nil{return contract.RefundResult{},e};if code!=200&&code!=201{return contract.RefundResult{},errors.New("WeChat refund not accepted")}
 return n.refundFact(r,b)
}
func(n Native) QueryRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund query")}
 path:="/v3/refund/domestic/refunds/"+url.PathEscape(r.RefundNo)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.RefundResult{},e};if code!=200{return contract.RefundResult{},errors.New("WeChat refund query not confirmed")}
 return n.refundFact(r,b)
}
func(n Native) refundFact(r contract.RefundOrder,b []byte)(contract.RefundResult,error){
 var v struct{
  RefundNo string `json:"out_refund_no"`
  RefundID string `json:"refund_id"`
  State string `json:"status"`
  SuccessAt string `json:"success_time"`
  Amount struct{Refund int64 `json:"refund"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.RefundResult{},e}
 if v.RefundNo!=r.RefundNo||v.Amount.Refund!=r.Amount||v.Amount.Currency!=r.Currency{return contract.RefundResult{},errors.New("WeChat refund fact mismatch")}
 out:=contract.RefundResult{Status:contract.RefundUnknown,RefundNo:r.RefundNo,ProviderRefundNo:v.RefundID,Amount:r.Amount,Currency:r.Currency}
 switch v.State{
 case "SUCCESS":at,e:=time.Parse(time.RFC3339,v.SuccessAt);if e!=nil||v.RefundID==""{return contract.RefundResult{},errors.New("WeChat refund success evidence missing")};out.Status=contract.RefundSuccess;out.SuccessAt=at
 case "PROCESSING":out.Status=contract.RefundProcessing
 case "CLOSED":out.Status=contract.RefundFailed
 case "ABNORMAL":out.Status=contract.RefundUnknown
 }
 return out,nil
}
var wechatRefundCode=regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}package wechat

import(
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/rsa"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "strings"
 "strconv"
 "regexp"
 "time"

 "github.com/ityuan/goPay/pkg/auth"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/provider"
)
const gateway="https://api.mch.weixin.qq.com"
type TrustedKey struct{PublicKey *rsa.PublicKey;ValidFrom time.Time;ValidUntil *time.Time}
type Native struct{
 AppID,MchID,MerchantSerial,PlatformKeyID,NotifyURL string
 PrivateKey *rsa.PrivateKey
 PlatformKey *rsa.PublicKey
 PlatformKeys map[string]TrustedKey
 APIv3Key []byte
 Transport http.RoundTripper // test seam; never user-supplied network destination
}
var _ contract.ScanAdapter=Native{}
var _ contract.RefundAdapter=Native{}
func header(h http.Header,k string)string{v:=h.Values(k);if len(v)!=1{return ""};return v[0]}
func(n Native) verify(h http.Header,body []byte)error{
 serial:=header(h,"Wechatpay-Serial");timestamp:=header(h,"Wechatpay-Timestamp")
 if len(n.PlatformKeys)>0{
  trusted,ok:=n.PlatformKeys[serial];if !ok||trusted.PublicKey==nil{return errors.New("untrusted WeChat public key ID")}
  unix,e:=strconv.ParseInt(timestamp,10,64);if e!=nil{return errors.New("invalid WeChat signature timestamp")};signedAt:=time.Unix(unix,0)
  if !trusted.ValidFrom.IsZero()&&signedAt.Before(trusted.ValidFrom)||trusted.ValidUntil!=nil&&!signedAt.Before(*trusted.ValidUntil){return errors.New("WeChat key outside validity window")}
  return VerifyMessage(trusted.PublicKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
 }
 if n.PlatformKeyID==""||serial!=n.PlatformKeyID{return errors.New("untrusted WeChat public key ID")}
 return VerifyMessage(n.PlatformKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
}
func(n Native) request(ctx context.Context,method,path string,input any)(int,[]byte,error){
 var body []byte;var e error
 if input!=nil{body,e=json.Marshal(input);if e!=nil{return 0,nil,e}}
 nonce,e:=auth.Random(18);if e!=nil{return 0,nil,e}
 sig,e:=SignRequest(n.PrivateKey,n.MchID,n.MerchantSerial,method,path,nonce,time.Now(),body);if e!=nil{return 0,nil,e}
 h:=http.Header{"Authorization":[]string{sig},"Accept":[]string{"application/json"},"Content-Type":[]string{"application/json"}}
 status,headers,b,e:=provider.Do(ctx,n.Transport,method,gateway+path,h,bytes.NewReader(body));if e!=nil{return 0,nil,e}
 // A close response may be empty. Never release quota based on its status
 // alone: the caller must follow with a signed query confirming CLOSED.
 if status==204&&len(b)==0{return status,b,nil}
 if e=n.verify(headers,b);e!=nil{return 0,nil,e}
 return status,b,nil
}
func(n Native) Precreate(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o)||o.Subject==""||!o.ExpiresAt.After(time.Now())||!strings.HasPrefix(n.NotifyURL,"https://")||n.AppID==""||n.MchID==""{return contract.Result{},errors.New("invalid native order")}
 body:=map[string]any{"appid":n.AppID,"mchid":n.MchID,"description":o.Subject,"out_trade_no":o.PayNo,"time_expire":o.ExpiresAt.Format(time.RFC3339),"notify_url":n.NotifyURL,"amount":map[string]any{"total":o.Amount,"currency":"CNY"}}
 code,b,e:=n.request(ctx,"POST","/v3/pay/transactions/native",body);if e!=nil{return contract.Result{},e}
 var v struct{CodeURL string `json:"code_url"`}
 if code!=200||json.Unmarshal(b,&v)!=nil||!strings.HasPrefix(v.CodeURL,"weixin://")||len(v.CodeURL)>4096{return contract.Result{},errors.New("native creation not confirmed")}
 return contract.Result{Status:contract.Paying,Amount:o.Amount,Currency:o.Currency,PresentationType:"qr",Presentation:v.CodeURL},nil
}
func(n Native) QueryOrder(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o){return contract.Result{},errors.New("invalid order")}
 path:="/v3/pay/transactions/out-trade-no/"+o.PayNo+"?mchid="+url.QueryEscape(n.MchID)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.Result{},e};if code!=200{return contract.Result{},errors.New("query not confirmed")}
 return n.fact(o,b)
}
func(n Native) CloseOrder(ctx context.Context,o contract.ScanOrder)error{
 if !provider.ValidOrder(o){return errors.New("invalid order")}
 code,_,e:=n.request(ctx,"POST","/v3/pay/transactions/out-trade-no/"+o.PayNo+"/close",map[string]string{"mchid":n.MchID})
 if e!=nil{return e};if code!=204{return errors.New("close not acknowledged")};return nil
}
type resource struct{
 Algorithm string `json:"algorithm"`
 Ciphertext string `json:"ciphertext"`
 Nonce string `json:"nonce"`
 AAD string `json:"associated_data"`
}
func decrypt(key []byte,r resource)([]byte,error){
 if len(key)!=32||r.Algorithm!="AEAD_AES_256_GCM"{return nil,errors.New("invalid resource algorithm/key")}
 b,e:=base64.StdEncoding.DecodeString(r.Ciphertext);if e!=nil{return nil,e}
 block,e:=aes.NewCipher(key);if e!=nil{return nil,e};g,e:=cipher.NewGCM(block);if e!=nil{return nil,e}
 if len(r.Nonce)!=g.NonceSize(){return nil,errors.New("invalid resource nonce")}
 return g.Open(nil,[]byte(r.Nonce),b,[]byte(r.AAD))
}
func(n Native) Callback(o contract.ScanOrder,h http.Header,b []byte)(contract.Result,error){
 if len(b)>1<<20{return contract.Result{},errors.New("notification too large")}
 if e:=n.verify(h,b);e!=nil{return contract.Result{},e}
 var v struct{Event string `json:"event_type"`;Resource resource `json:"resource"`}
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e};if v.Event!="TRANSACTION.SUCCESS"{return contract.Result{},errors.New("unsupported event")}
 plain,e:=decrypt(n.APIv3Key,v.Resource);if e!=nil{return contract.Result{},e}
 result,e:=n.fact(o,plain);if e!=nil{return result,e};if result.Status!=contract.Success{return contract.Result{},errors.New("non-success notification")};return result,nil
}
func(n Native) fact(o contract.ScanOrder,b []byte)(contract.Result,error){
 var v struct{
  AppID string `json:"appid"`;MchID string `json:"mchid"`;PayNo string `json:"out_trade_no"`;TradeNo string `json:"transaction_id"`;State string `json:"trade_state"`;TradeType string `json:"trade_type"`;PaidAt string `json:"success_time"`
  Amount struct{Total int64 `json:"total"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e}
 if !provider.ValidOrder(o)||v.AppID!=n.AppID||v.MchID!=n.MchID||v.PayNo!=o.PayNo||v.Amount.Total!=o.Amount||v.Amount.Currency!=o.Currency{return contract.Result{},errors.New("WeChat fact does not match local order")}
 result:=contract.Result{Amount:o.Amount,Currency:o.Currency,ChannelTradeNo:v.TradeNo}
 switch v.State{
 case "SUCCESS":
  paid,e:=time.Parse(time.RFC3339,v.PaidAt);if e!=nil||v.TradeNo==""||v.TradeType!="NATIVE"{return contract.Result{},errors.New("invalid success evidence")};result.Status=contract.Success;result.PaidAt=paid
 case "NOTPAY","USERPAYING":result.Status=contract.Paying
 case "CLOSED":result.Status=contract.Closed
 default:result.Status=contract.Unknown
 }
 return result,nil
}

func(n Native) CreateRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund")}
 body:=map[string]any{"out_trade_no":o.PayNo,"out_refund_no":r.RefundNo,"reason":r.Reason,"notify_url":r.NotifyURL,"amount":map[string]any{"refund":r.Amount,"total":o.Amount,"currency":r.Currency}}
 code,b,e:=n.request(ctx,"POST","/v3/refund/domestic/refunds",body);if e!=nil{return contract.RefundResult{},e};if code!=200&&code!=201{return contract.RefundResult{},errors.New("WeChat refund not accepted")}
 return n.refundFact(r,b)
}
func(n Native) QueryRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund query")}
 path:="/v3/refund/domestic/refunds/"+url.PathEscape(r.RefundNo)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.RefundResult{},e};if code!=200{return contract.RefundResult{},errors.New("WeChat refund query not confirmed")}
 return n.refundFact(r,b)
}
func(n Native) refundFact(r contract.RefundOrder,b []byte)(contract.RefundResult,error){
 var v struct{
  RefundNo string `json:"out_refund_no"`
  RefundID string `json:"refund_id"`
  State string `json:"status"`
  SuccessAt string `json:"success_time"`
  Amount struct{Refund int64 `json:"refund"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.RefundResult{},e}
 if v.RefundNo!=r.RefundNo||v.Amount.Refund!=r.Amount||v.Amount.Currency!=r.Currency{return contract.RefundResult{},errors.New("WeChat refund fact mismatch")}
 out:=contract.RefundResult{Status:contract.RefundUnknown,RefundNo:r.RefundNo,ProviderRefundNo:v.RefundID,Amount:r.Amount,Currency:r.Currency}
 switch v.State{
 case "SUCCESS":at,e:=time.Parse(time.RFC3339,v.SuccessAt);if e!=nil||v.RefundID==""{return contract.RefundResult{},errors.New("WeChat refund success evidence missing")};out.Status=contract.RefundSuccess;out.SuccessAt=at
 case "PROCESSING":out.Status=contract.RefundProcessing
 case "CLOSED":out.Status=contract.RefundFailed
 case "ABNORMAL":out.Status=contract.RefundUnknown
 }
 return out,nil
}
)
var wechatRefundCode=regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}package wechat

import(
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/rsa"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "strings"
 "strconv"
 "regexp"
 "time"

 "github.com/ityuan/goPay/pkg/auth"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/provider"
)
const gateway="https://api.mch.weixin.qq.com"
type TrustedKey struct{PublicKey *rsa.PublicKey;ValidFrom time.Time;ValidUntil *time.Time}
type Native struct{
 AppID,MchID,MerchantSerial,PlatformKeyID,NotifyURL string
 PrivateKey *rsa.PrivateKey
 PlatformKey *rsa.PublicKey
 PlatformKeys map[string]TrustedKey
 APIv3Key []byte
 Transport http.RoundTripper // test seam; never user-supplied network destination
}
var _ contract.ScanAdapter=Native{}
var _ contract.RefundAdapter=Native{}
func header(h http.Header,k string)string{v:=h.Values(k);if len(v)!=1{return ""};return v[0]}
func(n Native) verify(h http.Header,body []byte)error{
 serial:=header(h,"Wechatpay-Serial");timestamp:=header(h,"Wechatpay-Timestamp")
 if len(n.PlatformKeys)>0{
  trusted,ok:=n.PlatformKeys[serial];if !ok||trusted.PublicKey==nil{return errors.New("untrusted WeChat public key ID")}
  unix,e:=strconv.ParseInt(timestamp,10,64);if e!=nil{return errors.New("invalid WeChat signature timestamp")};signedAt:=time.Unix(unix,0)
  if !trusted.ValidFrom.IsZero()&&signedAt.Before(trusted.ValidFrom)||trusted.ValidUntil!=nil&&!signedAt.Before(*trusted.ValidUntil){return errors.New("WeChat key outside validity window")}
  return VerifyMessage(trusted.PublicKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
 }
 if n.PlatformKeyID==""||serial!=n.PlatformKeyID{return errors.New("untrusted WeChat public key ID")}
 return VerifyMessage(n.PlatformKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
}
func(n Native) request(ctx context.Context,method,path string,input any)(int,[]byte,error){
 var body []byte;var e error
 if input!=nil{body,e=json.Marshal(input);if e!=nil{return 0,nil,e}}
 nonce,e:=auth.Random(18);if e!=nil{return 0,nil,e}
 sig,e:=SignRequest(n.PrivateKey,n.MchID,n.MerchantSerial,method,path,nonce,time.Now(),body);if e!=nil{return 0,nil,e}
 h:=http.Header{"Authorization":[]string{sig},"Accept":[]string{"application/json"},"Content-Type":[]string{"application/json"}}
 status,headers,b,e:=provider.Do(ctx,n.Transport,method,gateway+path,h,bytes.NewReader(body));if e!=nil{return 0,nil,e}
 // A close response may be empty. Never release quota based on its status
 // alone: the caller must follow with a signed query confirming CLOSED.
 if status==204&&len(b)==0{return status,b,nil}
 if e=n.verify(headers,b);e!=nil{return 0,nil,e}
 return status,b,nil
}
func(n Native) Precreate(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o)||o.Subject==""||!o.ExpiresAt.After(time.Now())||!strings.HasPrefix(n.NotifyURL,"https://")||n.AppID==""||n.MchID==""{return contract.Result{},errors.New("invalid native order")}
 body:=map[string]any{"appid":n.AppID,"mchid":n.MchID,"description":o.Subject,"out_trade_no":o.PayNo,"time_expire":o.ExpiresAt.Format(time.RFC3339),"notify_url":n.NotifyURL,"amount":map[string]any{"total":o.Amount,"currency":"CNY"}}
 code,b,e:=n.request(ctx,"POST","/v3/pay/transactions/native",body);if e!=nil{return contract.Result{},e}
 var v struct{CodeURL string `json:"code_url"`}
 if code!=200||json.Unmarshal(b,&v)!=nil||!strings.HasPrefix(v.CodeURL,"weixin://")||len(v.CodeURL)>4096{return contract.Result{},errors.New("native creation not confirmed")}
 return contract.Result{Status:contract.Paying,Amount:o.Amount,Currency:o.Currency,PresentationType:"qr",Presentation:v.CodeURL},nil
}
func(n Native) QueryOrder(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o){return contract.Result{},errors.New("invalid order")}
 path:="/v3/pay/transactions/out-trade-no/"+o.PayNo+"?mchid="+url.QueryEscape(n.MchID)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.Result{},e};if code!=200{return contract.Result{},errors.New("query not confirmed")}
 return n.fact(o,b)
}
func(n Native) CloseOrder(ctx context.Context,o contract.ScanOrder)error{
 if !provider.ValidOrder(o){return errors.New("invalid order")}
 code,_,e:=n.request(ctx,"POST","/v3/pay/transactions/out-trade-no/"+o.PayNo+"/close",map[string]string{"mchid":n.MchID})
 if e!=nil{return e};if code!=204{return errors.New("close not acknowledged")};return nil
}
type resource struct{
 Algorithm string `json:"algorithm"`
 Ciphertext string `json:"ciphertext"`
 Nonce string `json:"nonce"`
 AAD string `json:"associated_data"`
}
func decrypt(key []byte,r resource)([]byte,error){
 if len(key)!=32||r.Algorithm!="AEAD_AES_256_GCM"{return nil,errors.New("invalid resource algorithm/key")}
 b,e:=base64.StdEncoding.DecodeString(r.Ciphertext);if e!=nil{return nil,e}
 block,e:=aes.NewCipher(key);if e!=nil{return nil,e};g,e:=cipher.NewGCM(block);if e!=nil{return nil,e}
 if len(r.Nonce)!=g.NonceSize(){return nil,errors.New("invalid resource nonce")}
 return g.Open(nil,[]byte(r.Nonce),b,[]byte(r.AAD))
}
func(n Native) Callback(o contract.ScanOrder,h http.Header,b []byte)(contract.Result,error){
 if len(b)>1<<20{return contract.Result{},errors.New("notification too large")}
 if e:=n.verify(h,b);e!=nil{return contract.Result{},e}
 var v struct{Event string `json:"event_type"`;Resource resource `json:"resource"`}
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e};if v.Event!="TRANSACTION.SUCCESS"{return contract.Result{},errors.New("unsupported event")}
 plain,e:=decrypt(n.APIv3Key,v.Resource);if e!=nil{return contract.Result{},e}
 result,e:=n.fact(o,plain);if e!=nil{return result,e};if result.Status!=contract.Success{return contract.Result{},errors.New("non-success notification")};return result,nil
}
func(n Native) fact(o contract.ScanOrder,b []byte)(contract.Result,error){
 var v struct{
  AppID string `json:"appid"`;MchID string `json:"mchid"`;PayNo string `json:"out_trade_no"`;TradeNo string `json:"transaction_id"`;State string `json:"trade_state"`;TradeType string `json:"trade_type"`;PaidAt string `json:"success_time"`
  Amount struct{Total int64 `json:"total"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e}
 if !provider.ValidOrder(o)||v.AppID!=n.AppID||v.MchID!=n.MchID||v.PayNo!=o.PayNo||v.Amount.Total!=o.Amount||v.Amount.Currency!=o.Currency{return contract.Result{},errors.New("WeChat fact does not match local order")}
 result:=contract.Result{Amount:o.Amount,Currency:o.Currency,ChannelTradeNo:v.TradeNo}
 switch v.State{
 case "SUCCESS":
  paid,e:=time.Parse(time.RFC3339,v.PaidAt);if e!=nil||v.TradeNo==""||v.TradeType!="NATIVE"{return contract.Result{},errors.New("invalid success evidence")};result.Status=contract.Success;result.PaidAt=paid
 case "NOTPAY","USERPAYING":result.Status=contract.Paying
 case "CLOSED":result.Status=contract.Closed
 default:result.Status=contract.Unknown
 }
 return result,nil
}

func(n Native) CreateRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund")}
 body:=map[string]any{"out_trade_no":o.PayNo,"out_refund_no":r.RefundNo,"reason":r.Reason,"notify_url":r.NotifyURL,"amount":map[string]any{"refund":r.Amount,"total":o.Amount,"currency":r.Currency}}
 code,b,e:=n.request(ctx,"POST","/v3/refund/domestic/refunds",body);if e!=nil{return contract.RefundResult{},e};if code!=200&&code!=201{return contract.RefundResult{},errors.New("WeChat refund not accepted")}
 return n.refundFact(r,b)
}
func(n Native) QueryRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund query")}
 path:="/v3/refund/domestic/refunds/"+url.PathEscape(r.RefundNo)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.RefundResult{},e};if code!=200{return contract.RefundResult{},errors.New("WeChat refund query not confirmed")}
 return n.refundFact(r,b)
}
func(n Native) refundFact(r contract.RefundOrder,b []byte)(contract.RefundResult,error){
 var v struct{
  RefundNo string `json:"out_refund_no"`
  RefundID string `json:"refund_id"`
  State string `json:"status"`
  SuccessAt string `json:"success_time"`
  Amount struct{Refund int64 `json:"refund"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.RefundResult{},e}
 if v.RefundNo!=r.RefundNo||v.Amount.Refund!=r.Amount||v.Amount.Currency!=r.Currency{return contract.RefundResult{},errors.New("WeChat refund fact mismatch")}
 out:=contract.RefundResult{Status:contract.RefundUnknown,RefundNo:r.RefundNo,ProviderRefundNo:v.RefundID,Amount:r.Amount,Currency:r.Currency}
 switch v.State{
 case "SUCCESS":at,e:=time.Parse(time.RFC3339,v.SuccessAt);if e!=nil||v.RefundID==""{return contract.RefundResult{},errors.New("WeChat refund success evidence missing")};out.Status=contract.RefundSuccess;out.SuccessAt=at
 case "PROCESSING":out.Status=contract.RefundProcessing
 case "CLOSED":out.Status=contract.RefundFailed
 case "ABNORMAL":out.Status=contract.RefundUnknown
 }
 return out,nil
}
var wechatRefundCode=regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}package wechat

import(
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/rsa"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "strings"
 "strconv"
 "regexp"
 "time"

 "github.com/ityuan/goPay/pkg/auth"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/provider"
)
const gateway="https://api.mch.weixin.qq.com"
type TrustedKey struct{PublicKey *rsa.PublicKey;ValidFrom time.Time;ValidUntil *time.Time}
type Native struct{
 AppID,MchID,MerchantSerial,PlatformKeyID,NotifyURL string
 PrivateKey *rsa.PrivateKey
 PlatformKey *rsa.PublicKey
 PlatformKeys map[string]TrustedKey
 APIv3Key []byte
 Transport http.RoundTripper // test seam; never user-supplied network destination
}
var _ contract.ScanAdapter=Native{}
var _ contract.RefundAdapter=Native{}
func header(h http.Header,k string)string{v:=h.Values(k);if len(v)!=1{return ""};return v[0]}
func(n Native) verify(h http.Header,body []byte)error{
 serial:=header(h,"Wechatpay-Serial");timestamp:=header(h,"Wechatpay-Timestamp")
 if len(n.PlatformKeys)>0{
  trusted,ok:=n.PlatformKeys[serial];if !ok||trusted.PublicKey==nil{return errors.New("untrusted WeChat public key ID")}
  unix,e:=strconv.ParseInt(timestamp,10,64);if e!=nil{return errors.New("invalid WeChat signature timestamp")};signedAt:=time.Unix(unix,0)
  if !trusted.ValidFrom.IsZero()&&signedAt.Before(trusted.ValidFrom)||trusted.ValidUntil!=nil&&!signedAt.Before(*trusted.ValidUntil){return errors.New("WeChat key outside validity window")}
  return VerifyMessage(trusted.PublicKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
 }
 if n.PlatformKeyID==""||serial!=n.PlatformKeyID{return errors.New("untrusted WeChat public key ID")}
 return VerifyMessage(n.PlatformKey,timestamp,header(h,"Wechatpay-Nonce"),header(h,"Wechatpay-Signature"),body,time.Now())
}
func(n Native) request(ctx context.Context,method,path string,input any)(int,[]byte,error){
 var body []byte;var e error
 if input!=nil{body,e=json.Marshal(input);if e!=nil{return 0,nil,e}}
 nonce,e:=auth.Random(18);if e!=nil{return 0,nil,e}
 sig,e:=SignRequest(n.PrivateKey,n.MchID,n.MerchantSerial,method,path,nonce,time.Now(),body);if e!=nil{return 0,nil,e}
 h:=http.Header{"Authorization":[]string{sig},"Accept":[]string{"application/json"},"Content-Type":[]string{"application/json"}}
 status,headers,b,e:=provider.Do(ctx,n.Transport,method,gateway+path,h,bytes.NewReader(body));if e!=nil{return 0,nil,e}
 // A close response may be empty. Never release quota based on its status
 // alone: the caller must follow with a signed query confirming CLOSED.
 if status==204&&len(b)==0{return status,b,nil}
 if e=n.verify(headers,b);e!=nil{return 0,nil,e}
 return status,b,nil
}
func(n Native) Precreate(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o)||o.Subject==""||!o.ExpiresAt.After(time.Now())||!strings.HasPrefix(n.NotifyURL,"https://")||n.AppID==""||n.MchID==""{return contract.Result{},errors.New("invalid native order")}
 body:=map[string]any{"appid":n.AppID,"mchid":n.MchID,"description":o.Subject,"out_trade_no":o.PayNo,"time_expire":o.ExpiresAt.Format(time.RFC3339),"notify_url":n.NotifyURL,"amount":map[string]any{"total":o.Amount,"currency":"CNY"}}
 code,b,e:=n.request(ctx,"POST","/v3/pay/transactions/native",body);if e!=nil{return contract.Result{},e}
 var v struct{CodeURL string `json:"code_url"`}
 if code!=200||json.Unmarshal(b,&v)!=nil||!strings.HasPrefix(v.CodeURL,"weixin://")||len(v.CodeURL)>4096{return contract.Result{},errors.New("native creation not confirmed")}
 return contract.Result{Status:contract.Paying,Amount:o.Amount,Currency:o.Currency,PresentationType:"qr",Presentation:v.CodeURL},nil
}
func(n Native) QueryOrder(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o){return contract.Result{},errors.New("invalid order")}
 path:="/v3/pay/transactions/out-trade-no/"+o.PayNo+"?mchid="+url.QueryEscape(n.MchID)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.Result{},e};if code!=200{return contract.Result{},errors.New("query not confirmed")}
 return n.fact(o,b)
}
func(n Native) CloseOrder(ctx context.Context,o contract.ScanOrder)error{
 if !provider.ValidOrder(o){return errors.New("invalid order")}
 code,_,e:=n.request(ctx,"POST","/v3/pay/transactions/out-trade-no/"+o.PayNo+"/close",map[string]string{"mchid":n.MchID})
 if e!=nil{return e};if code!=204{return errors.New("close not acknowledged")};return nil
}
type resource struct{
 Algorithm string `json:"algorithm"`
 Ciphertext string `json:"ciphertext"`
 Nonce string `json:"nonce"`
 AAD string `json:"associated_data"`
}
func decrypt(key []byte,r resource)([]byte,error){
 if len(key)!=32||r.Algorithm!="AEAD_AES_256_GCM"{return nil,errors.New("invalid resource algorithm/key")}
 b,e:=base64.StdEncoding.DecodeString(r.Ciphertext);if e!=nil{return nil,e}
 block,e:=aes.NewCipher(key);if e!=nil{return nil,e};g,e:=cipher.NewGCM(block);if e!=nil{return nil,e}
 if len(r.Nonce)!=g.NonceSize(){return nil,errors.New("invalid resource nonce")}
 return g.Open(nil,[]byte(r.Nonce),b,[]byte(r.AAD))
}
func(n Native) Callback(o contract.ScanOrder,h http.Header,b []byte)(contract.Result,error){
 if len(b)>1<<20{return contract.Result{},errors.New("notification too large")}
 if e:=n.verify(h,b);e!=nil{return contract.Result{},e}
 var v struct{Event string `json:"event_type"`;Resource resource `json:"resource"`}
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e};if v.Event!="TRANSACTION.SUCCESS"{return contract.Result{},errors.New("unsupported event")}
 plain,e:=decrypt(n.APIv3Key,v.Resource);if e!=nil{return contract.Result{},e}
 result,e:=n.fact(o,plain);if e!=nil{return result,e};if result.Status!=contract.Success{return contract.Result{},errors.New("non-success notification")};return result,nil
}
func(n Native) fact(o contract.ScanOrder,b []byte)(contract.Result,error){
 var v struct{
  AppID string `json:"appid"`;MchID string `json:"mchid"`;PayNo string `json:"out_trade_no"`;TradeNo string `json:"transaction_id"`;State string `json:"trade_state"`;TradeType string `json:"trade_type"`;PaidAt string `json:"success_time"`
  Amount struct{Total int64 `json:"total"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.Result{},e}
 if !provider.ValidOrder(o)||v.AppID!=n.AppID||v.MchID!=n.MchID||v.PayNo!=o.PayNo||v.Amount.Total!=o.Amount||v.Amount.Currency!=o.Currency{return contract.Result{},errors.New("WeChat fact does not match local order")}
 result:=contract.Result{Amount:o.Amount,Currency:o.Currency,ChannelTradeNo:v.TradeNo}
 switch v.State{
 case "SUCCESS":
  paid,e:=time.Parse(time.RFC3339,v.PaidAt);if e!=nil||v.TradeNo==""||v.TradeType!="NATIVE"{return contract.Result{},errors.New("invalid success evidence")};result.Status=contract.Success;result.PaidAt=paid
 case "NOTPAY","USERPAYING":result.Status=contract.Paying
 case "CLOSED":result.Status=contract.Closed
 default:result.Status=contract.Unknown
 }
 return result,nil
}

func(n Native) CreateRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund")}
 body:=map[string]any{"out_trade_no":o.PayNo,"out_refund_no":r.RefundNo,"reason":r.Reason,"notify_url":r.NotifyURL,"amount":map[string]any{"refund":r.Amount,"total":o.Amount,"currency":r.Currency}}
 code,b,e:=n.request(ctx,"POST","/v3/refund/domestic/refunds",body);if e!=nil{return contract.RefundResult{},e};if code!=200&&code!=201{return contract.RefundResult{},errors.New("WeChat refund not accepted")}
 return n.refundFact(r,b)
}
func(n Native) QueryRefund(ctx context.Context,o contract.ScanOrder,r contract.RefundOrder)(contract.RefundResult,error){
 if !provider.ValidOrder(o)||!wechatRefundValid(o,r){return contract.RefundResult{},errors.New("invalid WeChat refund query")}
 path:="/v3/refund/domestic/refunds/"+url.PathEscape(r.RefundNo)
 code,b,e:=n.request(ctx,"GET",path,nil);if e!=nil{return contract.RefundResult{},e};if code!=200{return contract.RefundResult{},errors.New("WeChat refund query not confirmed")}
 return n.refundFact(r,b)
}
func(n Native) refundFact(r contract.RefundOrder,b []byte)(contract.RefundResult,error){
 var v struct{
  RefundNo string `json:"out_refund_no"`
  RefundID string `json:"refund_id"`
  State string `json:"status"`
  SuccessAt string `json:"success_time"`
  Amount struct{Refund int64 `json:"refund"`;Currency string `json:"currency"`} `json:"amount"`
 }
 if e:=json.Unmarshal(b,&v);e!=nil{return contract.RefundResult{},e}
 if v.RefundNo!=r.RefundNo||v.Amount.Refund!=r.Amount||v.Amount.Currency!=r.Currency{return contract.RefundResult{},errors.New("WeChat refund fact mismatch")}
 out:=contract.RefundResult{Status:contract.RefundUnknown,RefundNo:r.RefundNo,ProviderRefundNo:v.RefundID,Amount:r.Amount,Currency:r.Currency}
 switch v.State{
 case "SUCCESS":at,e:=time.Parse(time.RFC3339,v.SuccessAt);if e!=nil||v.RefundID==""{return contract.RefundResult{},errors.New("WeChat refund success evidence missing")};out.Status=contract.RefundSuccess;out.SuccessAt=at
 case "PROCESSING":out.Status=contract.RefundProcessing
 case "CLOSED":out.Status=contract.RefundFailed
 case "ABNORMAL":out.Status=contract.RefundUnknown
 }
 return out,nil
}
)
)
func wechatRefundValid(o contract.ScanOrder,r contract.RefundOrder)bool{
 return r.RefundNo!=""&&len(r.RefundNo)<=64&&wechatRefundCode.MatchString(r.RefundNo)&&r.Amount>0&&r.Amount<=o.Amount&&r.Currency==o.Currency&&r.Reason!=""&&len(r.Reason)<=256&&strings.HasPrefix(r.NotifyURL,"https://")
}
