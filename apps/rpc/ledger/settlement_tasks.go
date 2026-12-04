package ledger
import("context";"database/sql";"encoding/json";"strings";"time";"github.com/ityuan/goPay/pkg/auth";"github.com/ityuan/goPay/pkg/rpcwire";"google.golang.org/grpc/codes";"google.golang.org/grpc/status")
type settlementTaskRow struct{
 BatchNo string `json:"batch_no"`; ActorID string `json:"actor_id"`; Reason string `json:"reason"`; DueAt time.Time `json:"due_at"`; State string `json:"state"`; Attempts uint32 `json:"attempts"`; NextAt time.Time `json:"next_at"`; LastResult string `json:"last_result"`; UpdatedAt time.Time `json:"updated_at"`
}
const taskCols="batch_no,actor_id,reason,due_at,state,attempts,next_at,last_result,updated_at"
func scanTask(r interface{Scan(...any)error})(settlementTaskRow,error){var v settlementTaskRow;e:=r.Scan(&v.BatchNo,&v.ActorID,&v.Reason,&v.DueAt,&v.State,&v.Attempts,&v.NextAt,&v.LastResult,&v.UpdatedAt);return v,e}
func(s Service) settlementTask(ctx context.Context,action string,raw []byte)(any,error){
 if action=="ledger.settlement-task.list"{
  var q struct{BatchNo string `json:"batch_no"`};if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.BatchNo!=""&&(!code.MatchString(q.BatchNo)||len(q.BatchNo)>64){return nil,rpcwire.Bad("invalid batch")}
  rows,e:=s.DB.QueryContext(ctx,"SELECT "+taskCols+" FROM ledger_settlement_task WHERE (?='' OR batch_no=?) ORDER BY updated_at DESC,batch_no DESC LIMIT 200",q.BatchNo,q.BatchNo);if e!=nil{return nil,e};defer rows.Close();out:=[]settlementTaskRow{};for rows.Next(){v,e:=scanTask(rows);if e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
 }
 var q struct{BatchNo string `json:"batch_no"`;ActorID string `json:"actor_id"`;Reason string `json:"reason"`;DueAt time.Time `json:"due_at"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};q.Reason=strings.TrimSpace(q.Reason);q.DueAt=q.DueAt.UTC().Truncate(time.Microsecond)
 if !code.MatchString(q.BatchNo)||len(q.BatchNo)>64||!code.MatchString(q.ActorID)||q.Reason==""||len(q.Reason)>256||q.DueAt.IsZero()||q.DueAt.After(time.Now().AddDate(0,0,90)){return nil,rpcwire.Bad("invalid settlement task")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var state string;var total,matched uint32
 e=tx.QueryRowContext(ctx,"SELECT state,total_lines,matched_lines FROM ledger_settlement_batch WHERE batch_no=? FOR UPDATE",q.BatchNo).Scan(&state,&total,&matched);if e==sql.ErrNoRows{return nil,status.Error(codes.NotFound,"batch not found")};if e!=nil{return nil,e}
 old,e:=scanTask(tx.QueryRowContext(ctx,"SELECT "+taskCols+" FROM ledger_settlement_task WHERE batch_no=?",q.BatchNo))
 if e==nil{if old.ActorID!=q.ActorID||old.Reason!=q.Reason||!old.DueAt.Equal(q.DueAt){return nil,status.Error(codes.AlreadyExists,"task already exists with different request")};return old,tx.Commit()};if e!=sql.ErrNoRows{return nil,e}
 if state!="MATCHED"||total==0||total!=matched{return nil,status.Error(codes.FailedPrecondition,"fully matched standard statement required")}
 if q.DueAt.Before(time.Now().Add(-24*time.Hour)){return nil,rpcwire.Bad("task date too old")}
 if _,e=tx.ExecContext(ctx,"INSERT INTO ledger_settlement_task(batch_no,actor_id,reason,due_at,next_at) VALUES(?,?,?,?,?)",q.BatchNo,q.ActorID,q.Reason,q.DueAt,q.DueAt);e!=nil{return nil,e}
 v,e:=scanTask(tx.QueryRowContext(ctx,"SELECT "+taskCols+" FROM ledger_settlement_task WHERE batch_no=?",q.BatchNo));if e!=nil{return nil,e};return v,tx.Commit()
}
// Run at most one explicitly authorized, fully matched standard statement.
// Idempotent postSettlement is the sole source of accounting entries.
func(s Service) RunSettlementTask(ctx context.Context)error{
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return e};defer tx.Rollback()
 var batch string;var attempts uint32
 e=tx.QueryRowContext(ctx,"SELECT batch_no,attempts FROM ledger_settlement_task WHERE ((state IN ('QUEUED','RETRY') AND next_at<=UTC_TIMESTAMP(6)) OR (state='RUNNING' AND lease_until<=UTC_TIMESTAMP(6))) ORDER BY next_at,batch_no LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&batch,&attempts)
 if e==sql.ErrNoRows{return nil};if e!=nil{return e}
 token,e:=auth.Random(24);if e!=nil{return e}
 if _,e=tx.ExecContext(ctx,"UPDATE ledger_settlement_task SET state='RUNNING',attempts=attempts+1,lease_token=?,lease_until=TIMESTAMPADD(SECOND,90,UTC_TIMESTAMP(6)) WHERE batch_no=?",token,batch);e!=nil{return e};if e=tx.Commit();e!=nil{return e}
 body,_:=json.Marshal(map[string]string{"batch_no":batch});call,cancel:=context.WithTimeout(ctx,30*time.Second);_,postErr:=s.postSettlement(call,body);cancel()
 state,result:="SETTLED","SETTLED";if postErr!=nil{state="RETRY";result="POST_UNCONFIRMED";if attempts>=9{state="REVIEW_REQUIRED"}}
 finish,stop:=context.WithTimeout(context.WithoutCancel(ctx),5*time.Second);defer stop()
 _,e=s.DB.ExecContext(finish,"UPDATE ledger_settlement_task SET state=?,last_result=?,next_at=TIMESTAMPADD(SECOND,60,UTC_TIMESTAMP(6)),lease_token='',lease_until=NULL WHERE batch_no=? AND lease_token=? AND state='RUNNING'",state,result,batch,token)
 if e!=nil{return e};return postErr
}
type SettlementPolicySnapshot struct{
 MerchantID uint64 `json:"merchant_id"`; Version uint64 `json:"version"`; Cycle int `json:"settlement_cycle_days"`; Minimum int64 `json:"minimum_payout_minor"`; UpdatedAt time.Time `json:"updated_at"`
}
func planDue(p SettlementPolicySnapshot,now time.Time)(time.Time,bool){
 if p.MerchantID==0||p.Version==0||p.Cycle<1||p.Cycle>90||p.Minimum<0||p.UpdatedAt.IsZero(){return time.Time{},false}
 period:=time.Duration(p.Cycle)*24*time.Hour;elapsed:=now.Sub(p.UpdatedAt);if elapsed<period{return time.Time{},false};return p.UpdatedAt.UTC().Add((elapsed/period)*period).Truncate(time.Microsecond),true
}
// Periodic snapshot, not a hold, transfer or bank instruction. Historical
// cycles are deliberately not replayed from today's balance.
func(s Service) SnapshotMerchantPlan(ctx context.Context,p SettlementPolicySnapshot,now time.Time)error{
 due,ok:=planDue(p,now);if !ok{return nil}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelRepeatableRead,ReadOnly:false});if e!=nil{return e};defer tx.Rollback()
 var payable,reserved int64
 if e=tx.QueryRowContext(ctx,"SELECT COALESCE(SUM(credit_total-debit_total),0) FROM ledger_account WHERE merchant_id=? AND account_key=CONCAT('merchant:payable:',? ,':CNY') AND status=1",p.MerchantID,p.MerchantID).Scan(&payable);e!=nil{return e}
 if e=tx.QueryRowContext(ctx,"SELECT COALESCE(SUM(amount),0) FROM ledger_merchant_payout_batch WHERE merchant_id=? AND currency='CNY' AND state='PREPARED'",p.MerchantID).Scan(&reserved);e!=nil{return e}
 suggested:=int64(0);state:="BELOW_MINIMUM";if payable>reserved&&payable-reserved>=p.Minimum{suggested=payable-reserved;state="REVIEW_REQUIRED"}
 if _,e=tx.ExecContext(ctx,"INSERT IGNORE INTO ledger_merchant_settlement_plan(merchant_id,policy_version,due_at,cycle_days,minimum_minor,payable_minor,reserved_minor,suggested_minor,state) VALUES(?,?,?,?,?,?,?,?,?)",p.MerchantID,p.Version,due,p.Cycle,p.Minimum,payable,reserved,suggested,state);e!=nil{return e};return tx.Commit()
}
func(s Service) settlementPlanList(ctx context.Context,raw []byte)(any,error){
 var q struct{MerchantID uint64 `json:"merchant_id"`};if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.MerchantID==0{return nil,rpcwire.Bad("merchant required")}
 rows,e:=s.DB.QueryContext(ctx,"SELECT policy_version,due_at,cycle_days,minimum_minor,payable_minor,reserved_minor,suggested_minor,state,created_at FROM ledger_merchant_settlement_plan WHERE merchant_id=? ORDER BY due_at DESC,policy_version DESC LIMIT 100",q.MerchantID);if e!=nil{return nil,e};defer rows.Close()
 out:=[]map[string]any{};for rows.Next(){var version uint64;var due,at time.Time;var cycle int;var min,payable,reserved,suggested int64;var state string;if e=rows.Scan(&version,&due,&cycle,&min,&payable,&reserved,&suggested,&state,&at);e!=nil{return nil,e};out=append(out,map[string]any{"policy_version":version,"due_at":due,"cycle_days":cycle,"minimum_minor":min,"payable_minor":payable,"reserved_minor":reserved,"suggested_minor":suggested,"state":state,"created_at":at})};return out,rows.Err()
}
