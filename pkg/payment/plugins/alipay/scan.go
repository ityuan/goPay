package alipay

import(
 "context"
 "os"
 "fmt"
 "github.com/ityuan/goPay/pkg/payment/provider"
 "crypto/rsa"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/url"
 "strings"
 "time"

 "github.com/ityuan/goPay/pkg/money"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/provider"
)
const gateway="https://openapi.alipay.com/gateway.do"
const sandboxGateway="https://openapi.alipaydev.com/gateway.do"
var china=time.FixedZone("CST",8*3600)
type Scan struct{
 AppID,SellerID,NotifyURL string
 Endpoint string
 AlipayKeys map[string]TrustedKey
 PrivateKey *rsa.PrivateKey
 AlipayKey *rsa.PublicKey
 Transport http.RoundTripper
}
var _ contract.ScanAdapter=Scan{}
func(a Scan) endpoint()string{if a.Endpoint==""{return gateway};if a.Endpoint==sandboxGateway{return sandboxGateway};return ""}
func(a Scan) verify(message []byte,sig string,at time.Time)error{if len(a.AlipayKeys)>0{return VerifyRSA2Any(a.AlipayKeys,message,sig,at)};return provider.VerifyRSA2(a.AlipayKey,message,sig)}
func(a Scan) request(ctx context.Context,method string,biz any,notify bool)(json.RawMessage,error){
 if a.AppID==""||a.SellerID==""||a.endpoint()==""{return nil,errors.New("missing Alipay identity or unapproved endpoint")}
 b,e:=json.Marshal(biz);if e!=nil{return nil,e}
 params:=map[string]string{"app_id":a.AppID,"method":method,"format":"JSON","charset":"utf-8","sign_type":"RSA2","timestamp":time.Now().In(china).Format("2006-01-02 15:04:05"),"version":"1.0","biz_content":string(b)}
 if notify{params["notify_url"]=a.NotifyURL}
 sig,e:=SignRequest(a.PrivateKey,params);if e!=nil{return nil,e};params["sign"]=sig
 values:=url.Values{};for k,v:=range params{values.Set(k,v)}
 h:=http.Header{"Content-Type":[]string{"application/x-www-form-urlencoded; charset=utf-8"}}
 code,_,raw,e:=provider.Do(ctx,a.Transport,"POST",a.endpoint(),h,strings.NewReader(values.Encode()));if e!=nil{return nil,e}
 if code!=200{return nil,errors.New("Alipay response not confirmed")}
 var envelope map[string]json.RawMessage
 if e=json.Unmarshal(raw,&envelope);e!=nil{return nil,e}
 response:=envelope[strings.ReplaceAll(method,".","_")+"_response"];var signature string
 if len(response)==0||json.Unmarshal(envelope["sign"],&signature)!=nil{return nil,errors.New("missing signed response")}
 if e=a.verify(response,signature,time.Now());e!=nil{return nil,e}
 var result struct{Code string `json:"code"`}
 if e=json.Unmarshal(response,&result);e!=nil||result.Code!="10000"{return nil,errors.New("Alipay business result not confirmed")}
 return response,nil
}
func(a Scan) Precreate(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o)||o.Subject==""||!o.ExpiresAt.After(time.Now())||!strings.HasPrefix(a.NotifyURL,"https://"){return contract.Result{},errors.New("invalid Alipay order")}
 // Express expiry is relative. Floor to whole minutes so it never exceeds
 // the local deadline; refuse a sub-minute remaining lifetime.
 mins:=int(time.Until(o.ExpiresAt)/time.Minute);if mins<1{return contract.Result{},errors.New("insufficient payment lifetime")}
 raw,e:=a.request(ctx,"alipay.trade.precreate",map[string]any{"out_trade_no":o.PayNo,"total_amount":fmt.Sprintf("%d.%02d",o.Amount/100,o.Amount%100),"subject":o.Subject,"seller_id":a.SellerID,"timeout_express":fmt.Sprintf("%dm",mins)},true)
 if e!=nil{return contract.Result{},e}
 var v struct{PayNo string `json:"out_trade_no"`;QR string `json:"qr_code"`}
 if e=json.Unmarshal(raw,&v);e!=nil||v.PayNo!=o.PayNo||v.QR==""||len(v.QR)>4096{return contract.Result{},errors.New("invalid precreate response")}
 return contract.Result{Status:contract.Paying,Amount:o.Amount,Currency:o.Currency,PresentationType:"qr",Presentation:v.QR},nil
}
func(a Scan) QueryOrder(ctx context.Context,o contract.ScanOrder)(contract.Result,error){
 if !provider.ValidOrder(o){return contract.Result{},errors.New("invalid order")}
 raw,e:=a.request(ctx,"alipay.trade.query",map[string]string{"out_trade_no":o.PayNo},false);if e!=nil{return contract.Result{},e}
 var v struct{PayNo string `json:"out_trade_no"`;TradeNo string `json:"trade_no"`;State string `json:"trade_status"`;Amount string `json:"total_amount"`;PaidAt string `json:"send_pay_date"`}
 if e=json.Unmarshal(raw,&v);e!=nil{return contract.Result{},e}
 return fact(o,v.PayNo,v.TradeNo,v.State,v.Amount,v.PaidAt)
}
func(a Scan) CloseOrder(ctx context.Context,o contract.ScanOrder)error{
 if !provider.ValidOrder(o){return errors.New("invalid order")}
 raw,e:=a.request(ctx,"alipay.trade.close",map[string]string{"out_trade_no":o.PayNo},false);if e!=nil{return e}
 var v struct{PayNo string `json:"out_trade_no"`}
 if e=json.Unmarshal(raw,&v);e!=nil||v.PayNo!=o.PayNo{return errors.New("close result mismatch")};return nil
}
func(a Scan) Callback(o contract.ScanOrder,_ http.Header,body []byte)(contract.Result,error){
 if len(body)>1<<20{return contract.Result{},errors.New("notification too large")}
 v,e:=url.ParseQuery(string(body));if e!=nil{return contract.Result{},e}
 verifyAt:=time.Now();if ts:=v.Get("notify_time");ts!=""{if parsed,x:=time.ParseInLocation("2006-01-02 15:04:05",ts,china);x==nil{verifyAt=parsed}}
 if len(a.AlipayKeys)>0{e=VerifyNotifyAny(a.AlipayKeys,v,verifyAt)}else{e=VerifyNotify(a.AlipayKey,v)};if e!=nil{return contract.Result{},e}
 if v.Get("app_id")!=a.AppID||v.Get("seller_id")!=a.SellerID{return contract.Result{},errors.New("Alipay identity mismatch")}
 return fact(o,v.Get("out_trade_no"),v.Get("trade_no"),v.Get("trade_status"),v.Get("total_amount"),v.Get("gmt_payment"))
}
func fact(o contract.ScanOrder,payNo,tradeNo,state,amount,paidAt string)(contract.Result,error){
 cents,e:=money.ParseYuan(amount)
 if e!=nil||!provider.ValidOrder(o)||payNo!=o.PayNo||cents!=o.Amount{return contract.Result{},errors.New("Alipay fact does not match order")}
 r:=contract.Result{Amount:o.Amount,Currency:o.Currency,ChannelTradeNo:tradeNo}
 switch state{
 case "TRADE_SUCCESS","TRADE_FINISHED":
  t,e:=time.ParseInLocation("2006-01-02 15:04:05",paidAt,china);if e!=nil||tradeNo==""{return contract.Result{},errors.New("invalid success evidence")};r.Status=contract.Success;r.PaidAt=t
 case "WAIT_BUYER_PAY":r.Status=contract.Paying
 case "TRADE_CLOSED":
  // Alipay also uses TRADE_CLOSED after full refund. Without historical
  // evidence of no prior payment, preserve ambiguity rather than release.
  r.Status=contract.Unknown
 default:r.Status=contract.Unknown
 }
 return r,nil
}

func TestAlipaySandboxLifecycle(t *testing.T){
 app:=os.Getenv("GOPAY_ALIPAY_SANDBOX_APP_ID");seller:=os.Getenv("GOPAY_ALIPAY_SANDBOX_SELLER_ID")
 private:=os.Getenv("GOPAY_ALIPAY_SANDBOX_PRIVATE_KEY");public:=os.Getenv("GOPAY_ALIPAY_SANDBOX_PUBLIC_KEY")
 notify:=os.Getenv("GOPAY_ALIPAY_SANDBOX_NOTIFY_URL")
 if app==""||seller==""||private==""||public==""||notify==""{t.Skip("Alipay sandbox credentials not configured")}
 key,e:=provider.PrivatePEM(private);if e!=nil{t.Fatal(e)};pub,e:=provider.PublicPEM(public);if e!=nil{t.Fatal(e)}
 no:=fmt.Sprintf("GOPAYSBX%d",time.Now().UnixNano())
 a:=Scan{AppID:app,SellerID:seller,NotifyURL:notify,Endpoint:sandboxGateway,PrivateKey:key,AlipayKey:pub}
 order:=contract.ScanOrder{PayNo:no,Subject:"GoPay sandbox integration",Amount:1,Currency:"CNY",ExpiresAt:time.Now().Add(15*time.Minute)}
 created,e:=a.Precreate(t.Context(),order);if e!=nil{t.Fatal(e)};if created.Status!=contract.Paying||created.Presentation==""{t.Fatalf("invalid sandbox create: %+v",created)}
 queried,e:=a.QueryOrder(t.Context(),order);if e!=nil{t.Fatal(e)};if queried.Status==contract.Success{t.Fatal("unexpected sandbox payment success before buyer action")}
 if e=a.CloseOrder(t.Context(),order);e!=nil{t.Fatal(e)}
}
