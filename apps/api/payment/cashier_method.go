package payment
import("context";"encoding/json";"io";"mime";"net/http";"strings";"time";"github.com/ityuan/goPay/apps/rpc/trade";"github.com/ityuan/goPay/pkg/rpcwire")
func(g Gateway) cashierMethod(w http.ResponseWriter,r *http.Request){
 selectMethod:=r.URL.Path=="/cashier/v1/select"
 if r.URL.RawQuery!=""||(selectMethod&&r.Method!="POST")||(!selectMethod&&r.Method!="GET"){write(w,404,nil,"not found");return}
 tok,ok:=strings.CutPrefix(header(r,"Authorization"),"Cashier ");if !ok{write(w,401,nil,"invalid cashier token");return};claim,e:=VerifyCashier(g.CashierKey,tok,time.Now());if e!=nil{write(w,401,nil,"cashier link expired");return}
 ctx,cancel:=context.WithTimeout(r.Context(),12*time.Second);defer cancel()
 var order trade.PaymentView;if e=g.Trade.Call(ctx,"open.query",map[string]any{"merchant_id":claim.MerchantID,"order_no":claim.OrderNo},&order);e!=nil{fail(w,e);return}
 var q struct{Method string `json:"payment_method"`}
 if selectMethod{ct,_,e:=mime.ParseMediaType(r.Header.Get("Content-Type"));if e!=nil||ct!="application/json"{write(w,415,nil,"JSON required");return};raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,1024));if e!=nil||rpcwire.Decode(raw,&q)!=nil||q.Method!="alipay"&&q.Method!="wechat"{write(w,400,nil,"invalid payment method");return};if order.Method==q.Method{write(w,200,order,"success");return}}
 if order.Method!="cashier"||order.Status!="CREATED"||!order.ExpiresAt.After(time.Now())||order.PaymentNo!=""{write(w,409,nil,"payment method locked or expired");return}
 if g.Channel.Conn==nil{write(w,503,nil,"channel unavailable");return}
 var methods []struct{Code string `json:"code"`;Name string `json:"name"`}
 if e=g.Channel.Call(ctx,"cashier.methods",map[string]any{"merchant_id":claim.MerchantID,"amount":order.Amount},&methods);e!=nil{fail(w,e);return}
 if !selectMethod{write(w,200,methods,"success");return}
 allowed:=false;for _,m:=range methods{if m.Code==q.Method{allowed=true;break}};if !allowed{write(w,409,nil,"payment method not currently available");return}
 var out json.RawMessage;if e=g.Trade.Call(ctx,"cashier.select",map[string]any{"merchant_id":claim.MerchantID,"order_no":claim.OrderNo,"payment_method":q.Method},&out);e!=nil{fail(w,e);return};write(w,200,out,"success")
}
