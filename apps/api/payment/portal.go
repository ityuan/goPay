package payment

import(
 "context"
 "encoding/json"
 "io"
 "mime"
 "net/http"
 "strings"
 "time"
 "github.com/ityuan/goPay/apps/rpc/merchant"
)
func(g Gateway) portal(w http.ResponseWriter,r *http.Request){
 if r.Method!="POST"||r.URL.RawQuery!=""||r.URL.EscapedPath()!=r.URL.Path{write(w,404,nil,"not found");return}
 ct,_,e:=mime.ParseMediaType(r.Header.Get("Content-Type"));if e!=nil||ct!="application/json"{write(w,415,nil,"JSON required");return}
 b,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,64*1024));if e!=nil{write(w,400,nil,"invalid body");return}
 var args map[string]json.RawMessage;if e=json.Unmarshal(b,&args);e!=nil||args==nil{write(w,400,nil,"JSON object required");return}
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 action:=strings.TrimPrefix(r.URL.Path,"/portal/v1/")
 var out json.RawMessage
 if action=="login"{if e=g.Merchant.Call(ctx,"portal.login",args,&out);e!=nil{fail(w,e);return};write(w,200,out,"success");return}
 token,ok:=strings.CutPrefix(header(r,"Authorization"),"Bearer ");if !ok||len(token)!=43{write(w,401,nil,"merchant session required");return}
 tokenRaw,_:=json.Marshal(token)
 switch action{
 case "mfa.status","mfa.begin","mfa.confirm","mfa.disable","authorize","logout","password","users","user.save","credentials","credential.create","credential.revoke":
  args["token"]=tokenRaw
  if e=g.Merchant.Call(ctx,"portal."+action,args,&out);e!=nil{fail(w,e);return};write(w,200,out,"success");return
 }
 var who merchant.PortalIdentity
 if e=g.Merchant.Call(ctx,"portal.authorize",map[string]string{"token":token},&who);e!=nil{fail(w,e);return}
 if who.MerchantID==0{write(w,401,nil,"merchant session required");return}
 if !who.Allows(portalScope(action)){write(w,403,nil,"merchant scope denied");return}
 if action=="payment-detail"||action=="refund-detail"{
  var field,rpc string;if action=="payment-detail"{field="order_no";rpc="open.query"}else{field="merchant_refund_no";rpc="refund.query"}
  if len(args)!=1||args[field]==nil{write(w,400,nil,"invalid query");return};mid,_:=json.Marshal(who.MerchantID);args["merchant_id"]=mid
  if e=g.Trade.Call(ctx,rpc,args,&out);e!=nil{fail(w,e);return};write(w,200,out,"success");return
 }
 if action=="collection-channels"{if len(args)!=0{write(w,400,nil,"invalid query");return};if g.Channel.Conn==nil{write(w,503,nil,"channel service unavailable");return};if e=g.Channel.Call(ctx,"collection.list",map[string]uint64{"merchant_id":who.MerchantID},&out);e!=nil{fail(w,e);return};write(w,200,out,"success");return}
 // Only the fixed read-only allowlist can reach trade and ledger services.
 // No arbitrary RPC action, merchant_id, actor or permission is forwarded.
 route,ok:=merchantReadRoutes["/open/v1/"+action]
 if !ok{write(w,404,nil,"not found");return}
 for k:=range args{if !route.allowed[k]{write(w,400,nil,"unsupported query field");return}}
 mid,_:=json.Marshal(who.MerchantID);args["merchant_id"]=mid
 client:=g.Trade;if route.service=="ledger"{client=g.Ledger}
 if client.Conn==nil{write(w,503,nil,"service unavailable");return}
 if e=client.Call(ctx,route.action,args,&out);e!=nil{fail(w,e);return};write(w,200,out,"success")
}
