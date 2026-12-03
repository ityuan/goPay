package channel

import(
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "regexp"
 "strings"
 "time"

 "github.com/ityuan/goPay/apps/rpc/channel/internal/repository"
 "github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
 "github.com/ityuan/goPay/pkg/payment/contract"
 "github.com/ityuan/goPay/pkg/payment/plugins/alipay"
 "github.com/ityuan/goPay/pkg/payment/plugins/wechat"
 "github.com/ityuan/goPay/pkg/payment/provider"
 "github.com/ityuan/goPay/pkg/rpcwire"
 "github.com/ityuan/goPay/pkg/secret"
 "google.golang.org/grpc/codes"
 "google.golang.org/grpc/status"
)
type ExecRequest struct{
 PayNo string `json:"pay_no"`
 MerchantID uint64 `json:"merchant_id"`
 ChannelID uint64 `json:"channel_id"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
 Version uint64 `json:"version"`
 PluginCode string `json:"plugin_code"`
 Method string `json:"method"`
 FeeBP int `json:"fee_bp"`
 Subject string `json:"subject"`
 ExpiresAt time.Time `json:"expires_at"`
}
var execNo=regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
type executionSnapshot struct{
 Order contract.ScanOrder
 Code,Plugin,Cipher,Callback string
 Phase int
}
func(s Service) paymentSettings(ctx context.Context)(bool,string,error){
 var items []struct{Key string `json:"key"`;Value json.RawMessage `json:"value"`}
 if e:=s.System.Call(ctx,"config.list",struct{}{},&items);e!=nil{return false,"",e}
 var enabled bool;var base string
 for _,v:=range items{switch v.Key{case "payment.enabled":if e:=json.Unmarshal(v.Value,&enabled);e!=nil{return false,"",e};case "payment.callback_base":if e:=json.Unmarshal(v.Value,&base);e!=nil{return false,"",e}}}
 return enabled,strings.TrimRight(base,"/"),nil
}
func(s Service) reserveExecution(ctx context.Context,r ExecRequest)(any,error){
 o:=contract.ScanOrder{PayNo:r.PayNo,Subject:r.Subject,Amount:r.Amount,Currency:r.Currency,ExpiresAt:r.ExpiresAt}
 if !provider.ValidOrder(o)||r.MerchantID==0||r.ChannelID==0||r.Version==0||r.Subject==""||len(r.Subject)>128{return nil,rpcwire.Bad("invalid payment attempt")}
 enabled,base,e:=s.paymentSettings(ctx);if e!=nil{return nil,e}
 if !enabled{return nil,status.Error(codes.FailedPrecondition,"payment disabled")}
 u,e:=url.Parse(base);if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""||len(base)>1800{return nil,status.Error(codes.FailedPrecondition,"invalid callback base")}
 var mer map[string]int
 if e=s.Merchant.Call(ctx,"merchant.exists",map[string]uint64{"id":r.MerchantID},&mer);e!=nil{return nil,e}
 if mer["status"]!=1{return nil,status.Error(codes.FailedPrecondition,"merchant disabled")}
 zone,e:=s.businessZone(ctx);if e!=nil{return nil,e}
 store:=repository.QuotaStore{DB:s.DB,Zone:zone}
 result,e:=store.ReserveWith(ctx,repository.Request{PayNo:r.PayNo,MerchantID:r.MerchantID,ChannelID:r.ChannelID,Amount:r.Amount},func(tx *sql.Tx)error{
  if !r.ExpiresAt.After(time.Now()){return status.Error(codes.FailedPrecondition,"payment expired")}
  // The physical channel is already locked by ReserveWith. Recheck route
  // membership, method, fee, config version, and compiled plugin.
  var code,plugin,method,strategy,cipher string;var version uint64;var fee int;var fixed sql.NullInt64
  e:=tx.QueryRowContext(ctx,`SELECT c.channel_code,c.plugin_code,c.config_version,pm.code,mc.fee_bp,g.strategy,g.fixed_channel_id,JSON_UNQUOTE(JSON_EXTRACT(c.plugin_config,'$.cipher'))
  FROM payment_channel c JOIN payment_method pm ON pm.id=c.payment_method_id AND pm.status=1
  JOIN merchant_payment_config mc ON mc.merchant_id=? AND mc.payment_method_id=pm.id AND mc.status=1
  JOIN channel_group g ON g.id=mc.channel_group_id AND g.status=1 AND g.payment_method_id=pm.id
  JOIN channel_group_item i ON i.group_id=g.id AND i.channel_id=c.id
  WHERE c.id=? FOR SHARE`,r.MerchantID,r.ChannelID).Scan(&code,&plugin,&version,&method,&fee,&strategy,&fixed,&cipher)
  if errors.Is(e,sql.ErrNoRows){return status.Error(codes.Aborted,"reservation rejected before hold")};if e!=nil{return e}
  p,ok:=pluginByCode(plugin)
  if !ok||!p.Implemented||plugin!=r.PluginCode||version!=r.Version||method!=r.Method||fee!=r.FeeBP||strategy=="FIXED"&&(!fixed.Valid||uint64(fixed.Int64)!=r.ChannelID){return status.Error(codes.Aborted,"reservation rejected before hold")}
  snap:=executionSnapshot{Order:o,Code:code,Plugin:plugin,Cipher:cipher,Callback:base+"/callback/v1/"+r.PayNo}
  if _,e=s.adapter(snap);e!=nil{return status.Error(codes.Aborted,"reservation rejected before hold")}
  _,e=tx.ExecContext(ctx,"INSERT INTO channel_payment_execution(pay_no,channel_id,merchant_id,amount,currency,channel_code,plugin_code,config_version,config_cipher,subject,expires_at,callback_url) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",r.PayNo,r.ChannelID,r.MerchantID,r.Amount,r.Currency,code,plugin,version,cipher,r.Subject,r.ExpiresAt.UTC().Truncate(time.Microsecond),snap.Callback)
  return e
 })
 if e!=nil{
  if errors.Is(e,repository.ErrUnavailable)||errors.Is(e,tradelimit.ErrLimit){return nil,status.Error(codes.Aborted,"reservation rejected before hold")}
  return nil,e
 }
 if result.Status!=repository.Reserved{return nil,status.Error(codes.FailedPrecondition,"reservation is terminal")}
 var mid,cid,ver uint64;var amt int64;var currency,plugin,subject string;var expires time.Time
 if e=s.DB.QueryRowContext(ctx,"SELECT merchant_id,channel_id,config_version,amount,currency,plugin_code,subject,expires_at FROM channel_payment_execution WHERE pay_no=?",r.PayNo).Scan(&mid,&cid,&ver,&amt,&currency,&plugin,&subject,&expires);e!=nil{return nil,e}
 if mid!=r.MerchantID||cid!=r.ChannelID||ver!=r.Version||amt!=r.Amount||currency!=r.Currency||plugin!=r.PluginCode||subject!=r.Subject||!expires.Equal(r.ExpiresAt.UTC().Truncate(time.Microsecond)){return nil,status.Error(codes.AlreadyExists,"execution snapshot conflict")}
 return map[string]string{"status":"RESERVED"},nil
}
func(s Service) loadExecution(ctx context.Context,no string)(executionSnapshot,error){
 var v executionSnapshot;v.Order.PayNo=no
 e:=s.DB.QueryRowContext(ctx,"SELECT amount,currency,subject,expires_at,channel_code,plugin_code,config_cipher,callback_url,pay_started FROM channel_payment_execution WHERE pay_no=?",no).Scan(&v.Order.Amount,&v.Order.Currency,&v.Order.Subject,&v.Order.ExpiresAt,&v.Code,&v.Plugin,&v.Cipher,&v.Callback,&v.Phase)
 return v,notFound(e,"execution")
}
func(s Service) adapter(v executionSnapshot)(contract.ScanAdapter,error){
 plain,e:=secret.Open(s.Key,v.Cipher,[]byte(v.Code+":"+v.Plugin));if e!=nil{return nil,e};defer clear(plain)
 var c map[string]string;if e=json.Unmarshal(plain,&c);e!=nil{return nil,e}
 key,e:=provider.PrivatePEM(c["private_key"]);if e!=nil{return nil,e}
 switch v.Plugin{
 case "alipay_api":
  pub,e:=provider.PublicPEM(c["alipay_public_key"]);if e!=nil{return nil,e}
  if c["app_id"]==""||c["seller_id"]==""{return nil,errors.New("missing Alipay identity")}
  return alipay.Scan{AppID:c["app_id"],SellerID:c["seller_id"],NotifyURL:v.Callback,PrivateKey:key,AlipayKey:pub,Transport:s.testTransport},nil
 case "wechat_api":
  pub,e:=provider.PublicPEM(c["platform_public_key"]);if e!=nil{return nil,e}
  if len(c["api_v3_key"])!=32||c["app_id"]==""||c["mch_id"]==""||c["serial_no"]==""||c["platform_key_id"]==""{return nil,errors.New("missing WeChat identity or API v3 key")}
  return wechat.Native{AppID:c["app_id"],MchID:c["mch_id"],MerchantSerial:c["serial_no"],PlatformKeyID:c["platform_key_id"],NotifyURL:v.Callback,PrivateKey:key,PlatformKey:pub,APIv3Key:[]byte(c["api_v3_key"]),Transport:s.testTransport},nil
 }
 return nil,errors.New("unknown provider")
}
// Execute is registered ONLY on the separate trade-execution listener.
// The management listener never dispatches these commands.
func(s Service) Execute(ctx context.Context,c rpcwire.Command)(any,error){
 if c.Action=="exec.reserve"{var r ExecRequest;if e:=rpcwire.Decode(c.Body,&r);e!=nil{return nil,e};return s.reserveExecution(ctx,r)}
 if c.Action=="exec.recover"{
  var reservation,snapshot int
  if e:=s.DB.QueryRowContext(ctx,"SELECT COUNT(*) FROM channel_quota_reservation WHERE pay_no=(SELECT pay_no FROM channel_quota_reservation WHERE pay_no=?)",func()string{var q struct{PayNo string `json:"pay_no"`};_ = rpcwire.Decode(c.Body,&q);return q.PayNo}()).Scan(&reservation);e!=nil{return nil,e}
  var q struct{PayNo string `json:"pay_no"`};if e:=rpcwire.Decode(c.Body,&q);e!=nil{return nil,e};if !execNo.MatchString(q.PayNo){return nil,rpcwire.Bad("invalid pay number")}
  if e:=s.DB.QueryRowContext(ctx,"SELECT COUNT(*) FROM channel_payment_execution WHERE pay_no=?",q.PayNo).Scan(&snapshot);e!=nil{return nil,e}
  if reservation==0&&snapshot==0{return map[string]string{"status":"NO_RESERVATION"},nil}
  if reservation!=1||snapshot!=1{return nil,status.Error(codes.Internal,"reservation snapshot invariant violated")}
  c.Action="exec.close"
 }
 var r struct{PayNo string `json:"pay_no"`;Headers http.Header `json:"headers,omitempty"`;Body []byte `json:"body,omitempty"`;PaidAt time.Time `json:"paid_at,omitempty"`;Reason string `json:"reason,omitempty"`}
 if e:=rpcwire.Decode(c.Body,&r);e!=nil{return nil,e}
 if !execNo.MatchString(r.PayNo){return nil,rpcwire.Bad("invalid pay number")}
 v,e:=s.loadExecution(ctx,r.PayNo);if e!=nil{return nil,e}
 if c.Action=="exec.confirm"||c.Action=="exec.release"{
  zone,e:=s.businessZone(ctx);if e!=nil{return nil,e};store:=repository.QuotaStore{DB:s.DB,Zone:zone}
  if c.Action=="exec.confirm"{return store.Confirm(ctx,r.PayNo,r.PaidAt)}
  result,e:=store.Release(ctx,r.PayNo,r.Reason)
  if e!=nil&&errors.Is(e,repository.ErrConflict){
   var state string
   if x:=s.DB.QueryRowContext(ctx,"SELECT status FROM channel_quota_reservation WHERE pay_no=?",r.PayNo).Scan(&state);x==nil&&state=="CONFIRMED"{return map[string]string{"Status":"CONFIRMED"},nil}
  }
  return result,e
 }
 if c.Action=="exec.close"&&v.Phase!=1{
  // Fence any future send atomically. This is definitive evidence of no
  // upstream call only when the channel-side dispatch CAS never succeeded.
  res,e:=s.DB.ExecContext(ctx,"UPDATE channel_payment_execution SET pay_started=2 WHERE pay_no=? AND pay_started=0",r.PayNo)
  if e!=nil{return nil,e};n,e:=res.RowsAffected();if e!=nil{return nil,e}
  if n==1||v.Phase==2{return contract.Result{Status:contract.Closed,Amount:v.Order.Amount,Currency:v.Order.Currency},nil}
  v,e=s.loadExecution(ctx,r.PayNo);if e!=nil{return nil,e}
 }
 a,e:=s.adapter(v);if e!=nil{return nil,e}
 switch c.Action{
 case "exec.pay":
  enabled,_,e:=s.paymentSettings(ctx);if e!=nil{return nil,e}
  p,ok:=pluginByCode(v.Plugin);if !enabled||!ok||!p.Implemented||!v.Order.ExpiresAt.After(time.Now()){return nil,status.Error(codes.FailedPrecondition,"payment disabled or expired")}
  res,e:=s.DB.ExecContext(ctx,`UPDATE channel_payment_execution x JOIN channel_quota_reservation q ON q.pay_no=x.pay_no AND q.status='RESERVED' SET x.pay_started=1 WHERE x.pay_no=? AND x.pay_started=0`,r.PayNo)
  if e!=nil{return nil,e};count,e:=res.RowsAffected();if e!=nil{return nil,e};if count!=1{return nil,status.Error(codes.FailedPrecondition,"dispatch already attempted; query original payment")}
  return a.Precreate(ctx,v.Order)
 case "exec.query":
  if v.Phase!=1{return nil,status.Error(codes.FailedPrecondition,"upstream dispatch not started")}
  return a.QueryOrder(ctx,v.Order)
 case "exec.close":
  if v.Phase!=1{return nil,status.Error(codes.FailedPrecondition,"upstream dispatch not started")}
  if e=a.CloseOrder(ctx,v.Order);e!=nil{return nil,e}
  return a.QueryOrder(ctx,v.Order) // acknowledgement alone is not terminal evidence
 case "exec.callback":
  if v.Phase!=1{return nil,status.Error(codes.FailedPrecondition,"upstream dispatch not started")}
  return a.Callback(v.Order,r.Headers,r.Body)
 default:return nil,status.Error(codes.Unimplemented,"unknown execution action")
 }
}
