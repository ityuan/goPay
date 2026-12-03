package trade
import(
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "net/http"
 "time"
 "github.com/ityuan/goPay/pkg/payment/contract"
)
func(rt *Runtime) workRefund(ctx context.Context)error{
 tx,e:=rt.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return e}
 var no,biz,pay,merchantRefund,idem,reason,currency,state,providerNo string
 var mid,cid uint64;var amount int64;var attempts int
 e=tx.QueryRowContext(ctx,`SELECT refund_no,biz_no,pay_no,merchant_id,channel_id,merchant_refund_no,idempotency_key,amount,currency,reason,status,provider_refund_no,attempts
 FROM refund_order WHERE status IN ('CREATED','PROCESSING','UNKNOWN','PROVIDER_SUCCESS') AND next_at<=UTC_TIMESTAMP(6)
 ORDER BY next_at,refund_no LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&no,&biz,&pay,&mid,&cid,&merchantRefund,&idem,&amount,&currency,&reason,&state,&providerNo,&attempts)
 if e==sql.ErrNoRows{tx.Rollback();return nil};if e!=nil{tx.Rollback();return e}
 if _,e=tx.ExecContext(ctx,"UPDATE refund_order SET next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)),attempts=attempts+1 WHERE refund_no=?",no);e!=nil{tx.Rollback();return e}
 if e=tx.Commit();e!=nil{return e}
 var successAt time.Time
 if state!="PROVIDER_SUCCESS"{
  a,e:=attempt(ctx,rt.DB,biz);if e!=nil{return e};if a.PayNo!=pay||a.State!=domain.Succeeded{return errors.New("refund original payment is not the successful current attempt")}
  var notifyURL string
  if e=rt.DB.QueryRowContext(ctx,"SELECT notify_url FROM biz_order_request WHERE biz_no=? AND merchant_id=?",biz,mid).Scan(&notifyURL);e!=nil{return e}
  action:="exec.refund.create";if state=="PROCESSING"||state=="UNKNOWN"{action="exec.refund.query"}
  ro:=contract.RefundOrder{RefundNo:no,Amount:amount,Currency:currency,Reason:reason,NotifyURL:notifyURL}
  var result contract.RefundResult
  call,cancel:=context.WithTimeout(ctx,15*time.Second)
  e=rt.Execution.Call(call,action,map[string]any{"pay_no":pay,"refund_no":no,"amount":amount,"reason":reason,"notify_url":notifyURL},&result);cancel()
  if e!=nil{return rt.retryRefund(ctx,no,"UNKNOWN",e)}
  if result.RefundNo!=no||result.Amount!=amount||result.Currency!=currency{return rt.retryRefund(ctx,no,"UNKNOWN",errors.New("provider refund fact mismatch"))}
  switch result.Status{
  case contract.RefundProcessing:return rt.retryRefund(ctx,no,"PROCESSING",nil)
  case contract.RefundUnknown:return rt.retryRefund(ctx,no,"UNKNOWN",nil)
  case contract.RefundFailed:
   _,e=rt.DB.ExecContext(ctx,"UPDATE refund_order SET status='FAILED',last_error='provider reported refund closed',next_at=UTC_TIMESTAMP(6) WHERE refund_no=?",no);return e
  case contract.RefundSuccess:
   if result.SuccessAt.IsZero()||result.ProviderRefundNo==""{return rt.retryRefund(ctx,no,"UNKNOWN",errors.New("provider success evidence incomplete"))}
   providerNo=result.ProviderRefundNo;successAt=result.SuccessAt
   if _,e=rt.DB.ExecContext(ctx,"UPDATE refund_order SET status='PROVIDER_SUCCESS',provider_refund_no=?,success_at=?,last_error='',next_at=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)) WHERE refund_no=?",providerNo,successAt,no);e!=nil{return e}
  default:return rt.retryRefund(ctx,no,"UNKNOWN",errors.New("unrecognized provider refund status"))
  }
 }else{
  if e=rt.DB.QueryRowContext(ctx,"SELECT success_at FROM refund_order WHERE refund_no=?",no).Scan(&successAt);e!=nil{return e}
 }
 if rt.Ledger.Conn==nil{return rt.retryRefund(ctx,no,"PROVIDER_SUCCESS",errors.New("ledger service unavailable"))}
 var posted struct{Status string}
 call,cancel:=context.WithTimeout(ctx,12*time.Second)
 e=rt.Ledger.Call(call,"ledger.post-refund",map[string]any{"refund_no":no,"idempotency_key":idem,"pay_no":pay,"biz_no":biz,"merchant_id":mid,"channel_id":cid,"amount":amount,"currency":currency,"provider_refund_no":providerNo,"occurred_at":successAt},&posted);cancel()
 if e!=nil||posted.Status!="POSTED"{if e==nil{e=errors.New("refund ledger posting not confirmed")};return rt.retryRefund(ctx,no,"PROVIDER_SUCCESS",e)}
 tx,e=rt.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return e};defer tx.Rollback()
 var notifyURL,merchantOrder string
 if e=tx.QueryRowContext(ctx,"SELECT notify_url,merchant_order_no FROM biz_order_request WHERE biz_no=? AND merchant_id=?",biz,mid).Scan(&notifyURL,&merchantOrder);e!=nil{return e}
 if _,e=tx.ExecContext(ctx,"UPDATE refund_order SET status='SUCCESS',last_error='',next_at=UTC_TIMESTAMP(6) WHERE refund_no=? AND status='PROVIDER_SUCCESS'",no);e!=nil{return e}
 eventID:=no+":refunded"
 payload,e:=json.Marshal(map[string]any{"event_id":eventID,"event_type":"payment.refunded","occurred_at":successAt,"data":map[string]any{"order_no":biz,"payment_no":pay,"merchant_order_no":merchantOrder,"merchant_refund_no":merchantRefund,"refund_no":no,"amount":amount,"currency":currency,"status":"SUCCESS"}});if e!=nil{return e}
 if _,e=tx.ExecContext(ctx,"INSERT INTO merchant_notify_delivery(event_id,merchant_id,biz_no,notify_url,payload,next_at) VALUES(?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE event_id=event_id",eventID,mid,biz,notifyURL,string(payload));e!=nil{return e}
 return tx.Commit()
}
func(rt *Runtime) retryRefund(ctx context.Context,no,state string,cause error)error{
 message:="";if cause!=nil{message=cause.Error();if len(message)>500{message=message[:500]}}
 _,e:=rt.DB.ExecContext(ctx,"UPDATE refund_order SET status=?,next_at=TIMESTAMPADD(SECOND,30,UTC_TIMESTAMP(6)),last_error=? WHERE refund_no=?",state,message,no)
 if e!=nil{return e};return cause
}
var _=http.MethodPost
var _=json.Valid
var _=fmt.Sprint
