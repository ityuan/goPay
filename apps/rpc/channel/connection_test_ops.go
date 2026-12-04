package channel
import("context";"database/sql";"time";"github.com/ityuan/goPay/pkg/rpcwire";"google.golang.org/grpc/codes";"google.golang.org/grpc/status")
func(s Service) connectionTest(ctx context.Context,raw []byte)(any,error){
 var q struct{ChannelID uint64 `json:"channel_id"`;PayNo string `json:"pay_no"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.ChannelID==0||!execNo.MatchString(q.PayNo){return nil,rpcwire.Bad("saved channel and existing payment attempt required")}
 var version,attemptVersion uint64;var plugin string
 if e:=s.DB.QueryRowContext(ctx,"SELECT config_version,plugin_code FROM payment_channel WHERE id=?",q.ChannelID).Scan(&version,&plugin);e!=nil{return nil,notFound(e,"channel")}
 if e:=s.DB.QueryRowContext(ctx,"SELECT config_version FROM channel_payment_execution WHERE pay_no=? AND channel_id=? AND pay_started=1",q.PayNo,q.ChannelID).Scan(&attemptVersion);e==sql.ErrNoRows{return nil,status.Error(codes.FailedPrecondition,"no previously dispatched attempt on this channel")}else if e!=nil{return nil,e}
 if version!=attemptVersion{return nil,status.Error(codes.FailedPrecondition,"attempt configuration version differs from current channel")}
 v,e:=s.loadExecution(ctx,q.PayNo);if e!=nil{return nil,e};if v.Plugin!=plugin||v.ChannelID!=q.ChannelID{return nil,status.Error(codes.FailedPrecondition,"snapshot mismatch")}
 a,e:=s.adapter(v);if e!=nil{return map[string]any{"outcome":"CONFIG_INVALID","channel_id":q.ChannelID,"config_version":version},nil}
 started:=time.Now();call,cancel:=context.WithTimeout(ctx,7*time.Second);defer cancel()
 result,e:=a.QueryOrder(call,v.Order)
 out:=map[string]any{"outcome":"UNCONFIRMED","channel_id":q.ChannelID,"config_version":version,"duration_ms":time.Since(started).Milliseconds(),"checked_at":time.Now().UTC(),"scope":"SAVED_EXECUTION_SNAPSHOT"}
 if e==nil{out["outcome"]="VERIFIED_RESPONSE";out["provider_status"]=result.Status};return out,nil
}
