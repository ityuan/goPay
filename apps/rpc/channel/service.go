package channel
import(
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "regexp"
 "net/http"
 "strings"
 "time"

 "github.com/ityuan/goPay/apps/rpc/channel/internal/domain/tradelimit"
 "github.com/ityuan/goPay/apps/rpc/channel/internal/repository"
 "github.com/ityuan/goPay/pkg/rpcwire"
 "github.com/ityuan/goPay/pkg/secret"
 "google.golang.org/grpc/codes"
 "google.golang.org/grpc/status"
)
type Service struct{DB *sql.DB; Key []byte; Merchant rpcwire.Client; System rpcwire.Client; testTransport http.RoundTripper}
var codePattern=regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
type Method struct{ID uint64 `json:"id"`;Code string `json:"code"`;Name string `json:"name"`;Status int `json:"status"`}
type Channel struct{
 ID uint64 `json:"id"`;Code string `json:"code"`;Name string `json:"name"`;MethodID uint64 `json:"method_id"`;PluginCode string `json:"plugin_code"`;Status int `json:"status"`
 Limit tradelimit.Config `json:"trade_limit"`;Version uint64 `json:"version"`;Configured bool `json:"configured"`
}
type ChannelSave struct{Channel;Config map[string]string `json:"plugin_config,omitempty"`}
func validStatus(v int)bool{return v==0||v==1}
func notFound(e error,what string)error{if errors.Is(e,sql.ErrNoRows){return status.Error(codes.NotFound,what+" not found")};return e}
func (s Service) Handle(ctx context.Context,c rpcwire.Command)(any,error){
 switch c.Action{
 case "route.select":return s.selectRoute(ctx,c.Body)
 case "plugin.list":return plugins,nil
 case "method.list":return s.methods(ctx)
 case "method.save":return s.methodSave(ctx,c.Body)
 case "channel.list":return s.channels(ctx)
 case "channel.save":return s.channelSave(ctx,c.Body)
 case "group.list":return s.groups(ctx)
 case "group.save":return s.groupSave(ctx,c.Body)
 case "authorization.list":return s.authorizations(ctx,c.Body)
 case "authorization.save":return s.authorizationSave(ctx,c.Body)
 case "paymentconfig.list":return s.paymentConfigs(ctx,c.Body)
 case "paymentconfig.save":return s.paymentConfigSave(ctx,c.Body)
 case "quota.get":return s.quota(ctx,c.Body)
 // Internal trade integration remains gated; never registered in admin-api.
 case "quota.reserve","quota.confirm","quota.release":return nil,status.Error(codes.FailedPrecondition,"payment execution not enabled")
 default:return nil,status.Error(codes.Unimplemented,"unknown channel action")
 }
}
func(s Service) methods(ctx context.Context)(any,error){
 rows,e:=s.DB.QueryContext(ctx,"SELECT id,code,name,status FROM payment_method ORDER BY id LIMIT 500");if e!=nil{return nil,e};defer rows.Close()
 out:=[]Method{};for rows.Next(){var v Method;if e=rows.Scan(&v.ID,&v.Code,&v.Name,&v.Status);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
}
func(s Service) methodSave(ctx context.Context,raw []byte)(any,error){
 var v Method;if e:=rpcwire.Decode(raw,&v);e!=nil{return nil,e};v.Name=strings.TrimSpace(v.Name)
 if !codePattern.MatchString(v.Code)||v.Name==""||len(v.Name)>128||!validStatus(v.Status){return nil,rpcwire.Bad("invalid method")}
 if v.ID==0{r,e:=s.DB.ExecContext(ctx,"INSERT INTO payment_method(code,name,status) VALUES(?,?,?)",v.Code,v.Name,v.Status);if e!=nil{return nil,e};id,e:=r.LastInsertId();return map[string]int64{"id":id},e}
 tx,e:=s.DB.BeginTx(ctx,nil);if e!=nil{return nil,e};defer tx.Rollback()
 var code string
 if e=tx.QueryRowContext(ctx,"SELECT code FROM payment_method WHERE id=? FOR UPDATE",v.ID).Scan(&code);e!=nil{return nil,notFound(e,"payment method")}
 if code!=v.Code{return nil,rpcwire.Bad("method code is immutable")}
 if _,e=tx.ExecContext(ctx,"UPDATE payment_method SET name=?,status=? WHERE id=?",v.Name,v.Status,v.ID);e!=nil{return nil,e}
 return map[string]uint64{"id":v.ID},tx.Commit()
}
func(s Service) channels(ctx context.Context)(any,error){
 rows,e:=s.DB.QueryContext(ctx,"SELECT id,channel_code,channel_name,payment_method_id,plugin_code,status,trade_limit,config_version,JSON_CONTAINS_PATH(plugin_config,'one','$.cipher') FROM payment_channel ORDER BY id DESC LIMIT 500");if e!=nil{return nil,e};defer rows.Close()
 out:=[]Channel{};for rows.Next(){var v Channel;var raw []byte;if e=rows.Scan(&v.ID,&v.Code,&v.Name,&v.MethodID,&v.PluginCode,&v.Status,&raw,&v.Version,&v.Configured);e!=nil{return nil,e};if e=json.Unmarshal(raw,&v.Limit);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
}
func(s Service) channelSave(ctx context.Context,raw []byte)(any,error){
 var v ChannelSave;if e:=rpcwire.Decode(raw,&v);e!=nil{return nil,e}
 v.Name=strings.TrimSpace(v.Name)
 if !codePattern.MatchString(v.Code)||v.Name==""||len(v.Name)>128||v.MethodID==0||!validStatus(v.Status){return nil,rpcwire.Bad("invalid channel")}
 if e:=v.Limit.Validate();e!=nil{return nil,rpcwire.Bad(e.Error())}
 plugin,ok:=pluginByCode(v.PluginCode);if !ok{return nil,rpcwire.Bad("unknown compiled plugin")}
 var method string
 if e:=s.DB.QueryRowContext(ctx,"SELECT code FROM payment_method WHERE id=?",v.MethodID).Scan(&method);e!=nil{return nil,notFound(e,"payment method")}
 if plugin.Method!=method{return nil,rpcwire.Bad("plugin and method mismatch")}
 // Admin may configure an inactive channel; no adapter may become active
 // until an implemented plugin exists.
 if v.Status==1&&!plugin.Implemented{return nil,status.Error(codes.FailedPrecondition,"official adapter not implemented; channel must stay disabled")}
 config:="{}"
 if v.Config!=nil{
  for _,f:=range plugin.Fields{if strings.TrimSpace(v.Config[f.Key])==""{return nil,rpcwire.Bad("all plugin fields required on replacement")}}
  if len(v.Config)!=len(plugin.Fields){return nil,rpcwire.Bad("unknown plugin parameter")}
  b,e:=json.Marshal(v.Config);if e!=nil{return nil,e}
  cipher,e:=secret.Seal(s.Key,b,[]byte(v.Code+":"+v.PluginCode));if e!=nil{return nil,e}
  enc,e:=json.Marshal(map[string]string{"cipher":cipher});if e!=nil{return nil,e};config=string(enc)
 }
 limit,e:=json.Marshal(v.Limit);if e!=nil{return nil,e}
 if v.ID==0{
  res,e:=s.DB.ExecContext(ctx,"INSERT INTO payment_channel(channel_code,channel_name,payment_method_id,plugin_code,plugin_config,trade_limit,status) VALUES(?,?,?,?,?,?,?)",v.Code,v.Name,v.MethodID,v.PluginCode,config,string(limit),v.Status);if e!=nil{return nil,e};id,e:=res.LastInsertId();return map[string]int64{"id":id},e
 }
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var code,oldPlugin string;var mid,ver uint64;var oldConfig string
 if e=tx.QueryRowContext(ctx,"SELECT channel_code,payment_method_id,plugin_code,config_version,plugin_config FROM payment_channel WHERE id=? FOR UPDATE",v.ID).Scan(&code,&mid,&oldPlugin,&ver,&oldConfig);e!=nil{return nil,notFound(e,"channel")}
 if code!=v.Code||mid!=v.MethodID||oldPlugin!=v.PluginCode{return nil,rpcwire.Bad("channel identity is immutable")}
 if ver!=v.Version{return nil,status.Error(codes.Aborted,"channel changed; reload")}
 if v.Config==nil{config=oldConfig}
 if _,e=tx.ExecContext(ctx,"UPDATE payment_channel SET channel_name=?,plugin_config=?,trade_limit=?,status=?,config_version=config_version+1 WHERE id=?",v.Name,config,string(limit),v.Status,v.ID);e!=nil{return nil,e}
 return map[string]uint64{"id":v.ID},tx.Commit()
}
func(s Service) businessZone(ctx context.Context)(*time.Location,error){
 var items []struct{Key string `json:"key"`;Value json.RawMessage `json:"value"`}
 if e:=s.System.Call(ctx,"config.list",struct{}{},&items);e!=nil{return nil,e}
 for _,item:=range items{if item.Key=="business.timezone"{var name string;if e:=json.Unmarshal(item.Value,&name);e!=nil{return nil,e};return time.LoadLocation(name)}}
 return nil,errors.New("business timezone missing")
}
func(s Service) quota(ctx context.Context,raw []byte)(any,error){
 var r struct{ChannelID uint64 `json:"channel_id"`;MerchantID uint64 `json:"merchant_id"`}
 if e:=rpcwire.Decode(raw,&r);e!=nil{return nil,e}
 if r.ChannelID==0{return nil,rpcwire.Bad("channel required")}
 zone,e:=s.businessZone(ctx);if e!=nil{return nil,e}
 return (repository.QuotaStore{DB:s.DB,Zone:zone}).Snapshot(ctx,r.ChannelID,r.MerchantID)
}
