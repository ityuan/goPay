package trade
import("context";"database/sql";"encoding/json";"time";"errors")
type QuotaEvent struct{
 PayNo string `json:"pay_no"`
 ChannelID uint64 `json:"channel_id"`
 FeeBP int `json:"fee_bp"`
 TradeNo string `json:"trade_no"`
 OrderNo string `json:"order_no"`
 MerchantID uint64 `json:"merchant_id"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
 PaidAt time.Time `json:"paid_at"`
 State string `json:"state"`
}
func(rt *Runtime) workOutbox(ctx context.Context)error{
 tx,e:=rt.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return e};defer tx.Rollback()
 var id,kind string;var raw []byte
 e=tx.QueryRowContext(ctx,`SELECT o.event_id,o.event_type,o.payload FROM outbox_event o
 LEFT JOIN outbox_retry r ON r.event_id=o.event_id
 WHERE o.published_at IS NULL AND o.event_type IN ('quota.confirm','quota.release') AND (r.next_at IS NULL OR r.next_at<=UTC_TIMESTAMP(6))
 ORDER BY o.created_at,o.event_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id,&kind,&raw)
 if e==sql.ErrNoRows{return nil};if e!=nil{return e}
 var v QuotaEvent;if e=json.Unmarshal(raw,&v);e!=nil{return e}
 if v.PayNo==""||v.OrderNo==""||v.MerchantID==0||v.Amount<=0{return errors.New("invalid outbox event")}
 action:="exec.release";body:=map[string]any{"pay_no":v.PayNo,"reason":"verified terminal payment fact"}
 if kind=="quota.confirm"{action="exec.confirm";body=map[string]any{"pay_no":v.PayNo,"paid_at":v.PaidAt}}
 var result struct{Status string}
 callCtx,cancel:=context.WithTimeout(ctx,8*time.Second)
 if kind=="quota.confirm"{
  if rt.Ledger.Conn==nil{e=errors.New("ledger service unavailable")}else{
   var posted struct{Status string}
   e=rt.Ledger.Call(callCtx,"ledger.post-payment",map[string]any{"pay_no":v.PayNo,"biz_no":v.OrderNo,"merchant_id":v.MerchantID,"channel_id":v.ChannelID,"amount":v.Amount,"currency":v.Currency,"fee_bp":v.FeeBP,"provider_trade_no":v.TradeNo,"paid_at":v.PaidAt},&posted)
   if e==nil&&posted.Status!="POSTED"{e=errors.New("ledger posting not confirmed")}
  }
 }
 if e==nil{e=rt.Execution.Call(callCtx,action,body,&result)};cancel()
 if e==nil&&kind=="quota.confirm"&&result.Status!="CONFIRMED"{e=errors.New("quota not confirmed")}
 if e==nil&&kind=="quota.release"&&result.Status!="RELEASED"&&result.Status!="CONFIRMED"{e=errors.New("quota not released")}
 if e!=nil{
  if _,x:=tx.ExecContext(ctx,"INSERT INTO outbox_retry(event_id,next_at,attempts) VALUES(?,TIMESTAMPADD(SECOND,30,UTC_TIMESTAMP(6)),1) ON DUPLICATE KEY UPDATE next_at=TIMESTAMPADD(SECOND,30,UTC_TIMESTAMP(6)),attempts=attempts+1",id);x!=nil{return x}
  if x:=tx.Commit();x!=nil{return x};return e
 }
 if kind=="quota.confirm"{
  var notifyURL,merchantNo string
  if e=tx.QueryRowContext(ctx,"SELECT notify_url,merchant_order_no FROM biz_order_request WHERE biz_no=? AND merchant_id=?",v.OrderNo,v.MerchantID).Scan(&notifyURL,&merchantNo);e!=nil{return e}
  eventID:=v.OrderNo+":paid"
  payload,e:=json.Marshal(map[string]any{"event_id":eventID,"event_type":"payment.succeeded","occurred_at":v.PaidAt,"data":map[string]any{"order_no":v.OrderNo,"payment_no":v.PayNo,"merchant_order_no":merchantNo,"amount":v.Amount,"currency":v.Currency,"status":"SUCCESS"}});if e!=nil{return e}
  if _,e=tx.ExecContext(ctx,"INSERT INTO merchant_notify_delivery(event_id,merchant_id,biz_no,notify_url,payload,next_at) VALUES(?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE event_id=event_id",eventID,v.MerchantID,v.OrderNo,notifyURL,string(payload));e!=nil{return e}
 }
 if _,e=tx.ExecContext(ctx,"UPDATE outbox_event SET published_at=UTC_TIMESTAMP(6) WHERE event_id=?",id);e!=nil{return e}
 return tx.Commit()
}
