package ledger

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "math"
 "math/big"
 "regexp"
 "time"

 "github.com/ityuan/goPay/pkg/auth"
 "github.com/ityuan/goPay/pkg/rpcwire"
 "google.golang.org/grpc/codes"
 "google.golang.org/grpc/status"
)
type Service struct{DB *sql.DB}
var code=regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
type PaymentPost struct {
 PayNo string `json:"pay_no"`
 BizNo string `json:"biz_no"`
 MerchantID uint64 `json:"merchant_id"`
 ChannelID uint64 `json:"channel_id"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
 FeeBP int `json:"fee_bp"`
 ProviderTradeNo string `json:"provider_trade_no"`
 PaidAt time.Time `json:"paid_at"`
}
type RefundPost struct {
 RefundNo string `json:"refund_no"`
 IdempotencyKey string `json:"idempotency_key"`
 PayNo string `json:"pay_no"`
 BizNo string `json:"biz_no"`
 MerchantID uint64 `json:"merchant_id"`
 ChannelID uint64 `json:"channel_id"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
 ProviderRefundNo string `json:"provider_refund_no"`
 OccurredAt time.Time `json:"occurred_at"`
}
type SettlementLine struct {
 TransactionType string `json:"transaction_type"`
 ProviderTradeNo string `json:"provider_trade_no"`
 ProviderRefundNo string `json:"provider_refund_no"`
 PayNo string `json:"pay_no"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
}
type SettlementImport struct {
 BatchNo string `json:"batch_no"`
 ChannelID uint64 `json:"channel_id"`
 Currency string `json:"currency"`
 StatementDate time.Time `json:"statement_date"`
 Lines []SettlementLine `json:"lines"`
}
type ReconciliationLine struct {
 EventType string `json:"event_type"`
 ExternalRef string `json:"external_ref"`
 PayNo string `json:"pay_no"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
}
type ReconciliationRun struct {
 RunNo string `json:"run_no"`
 Source string `json:"source"`
 ChannelID uint64 `json:"channel_id"`
 StatementDate time.Time `json:"statement_date"`
 Lines []ReconciliationLine `json:"lines"`
}
func fee(amount int64,bp int)int64{return amount/10000*int64(bp)+(amount%10000)*int64(bp)/10000}
func proRata(part,total,feeTotal int64)int64{
 if part<=0||total<=0||feeTotal<=0{return 0}
 n:=new(big.Int).Mul(big.NewInt(part),big.NewInt(feeTotal));n.Quo(n,big.NewInt(total));return n.Int64()
}
func randomNo(prefix string)(string,error){v,e:=auth.Random(18);return prefix+v,e}
func(s Service) Handle(ctx context.Context,c rpcwire.Command)(any,error){
 switch c.Action{
 case "ledger.post-payment":var v PaymentPost;if e:=rpcwire.Decode(c.Body,&v);e!=nil{return nil,e};return s.postPayment(ctx,v)
 case "ledger.post-refund":var v RefundPost;if e:=rpcwire.Decode(c.Body,&v);e!=nil{return nil,e};return s.postRefund(ctx,v)
 case "ledger.balance":return s.balance(ctx,c.Body)
 case "ledger.journal.list":return s.journals(ctx,c.Body)
 case "ledger.settlement.import":var v SettlementImport;if e:=rpcwire.Decode(c.Body,&v);e!=nil{return nil,e};return s.importSettlement(ctx,v)
 case "ledger.settlement.import-csv":
  var v SettlementCSVImport
  if e:=rpcwire.Decode(c.Body,&v);e!=nil{return nil,e}
  lines,e:=parseSettlementCSV(v.CSVContent);if e!=nil{return nil,e}
  return s.importSettlement(ctx,SettlementImport{BatchNo:v.BatchNo,ChannelID:v.ChannelID,Currency:v.Currency,StatementDate:v.StatementDate,Lines:lines})
 case "ledger.settlement.post":return s.postSettlement(ctx,c.Body)
 case "ledger.reconcile.run":var v ReconciliationRun;if e:=rpcwire.Decode(c.Body,&v);e!=nil{return nil,e};return s.reconcile(ctx,v)
 case "ledger.reconcile.list":return s.reconciliationRuns(ctx,c.Body)
 case "ledger.reconcile.items":return s.reconciliationItems(ctx,c.Body)
 case "ledger.merchant-payout.prepare":return s.preparePayout(ctx,c.Body)
 case "ledger.merchant-payout.confirm":return s.confirmPayout(ctx,c.Body)
 case "ledger.merchant-payout.fail":return s.failPayout(ctx,c.Body)
 case "ledger.merchant-payout.list":return s.listPayouts(ctx,c.Body)
 default:return nil,status.Error(codes.Unimplemented,"unknown ledger action")
 }
}
func(s Service) account(tx *sql.Tx,key,kind,currency string,mid,cid uint64)(uint64,error){
 if _,e:=tx.Exec("INSERT IGNORE INTO ledger_account(account_key,account_type,currency,merchant_id,channel_id) VALUES(?,?,?,?,?)",key,kind,currency,mid,cid);e!=nil{return 0,e}
 var id uint64;var state int
 if e:=tx.QueryRow("SELECT id,status FROM ledger_account WHERE account_key=? FOR UPDATE",key).Scan(&id,&state);e!=nil{return 0,e}
 if state!=1{return 0,errors.New("ledger account disabled")};return id,nil
}
func(s Service) existing(tx *sql.Tx,key,event,biz,pay,trade,currency string,merchant,channel uint64,amount,feeAmount int64)(bool,error){
 var id uint64;var oldEvent,oldBiz,oldPay,oldTrade,oldCurrency string;var oldMerchant,oldChannel uint64;var oldAmount,oldFee int64
 e:=tx.QueryRow("SELECT id,event_type,biz_no,pay_no,provider_trade_no,currency,merchant_id,channel_id,amount,fee_amount FROM ledger_journal WHERE idempotency_key=? FOR UPDATE",key).Scan(&id,&oldEvent,&oldBiz,&oldPay,&oldTrade,&oldCurrency,&oldMerchant,&oldChannel,&oldAmount,&oldFee)
 if e==sql.ErrNoRows{return false,nil};if e!=nil{return false,e}
 if oldEvent!=event||oldBiz!=biz||oldPay!=pay||oldTrade!=trade||oldCurrency!=currency||oldMerchant!=merchant||oldChannel!=channel||oldAmount!=amount||oldFee!=feeAmount{return false,status.Error(codes.AlreadyExists,"ledger idempotency conflict")}
 return true,nil
}
type entry struct{account uint64;direction string;amount int64}
func(s Service) journal(tx *sql.Tx,idempotency,event,biz,pay string,merchant uint64,trade,currency string,channel uint64,amount,feeAmount int64,occurred time.Time,entries []entry)(string,error){
 var debit,credit int64
 for _,v:=range entries{
  if v.amount<=0{continue}
  if v.direction=="DEBIT"{if debit>math.MaxInt64-v.amount{return "",errors.New("debit overflow")};debit+=v.amount
  }else if v.direction=="CREDIT"{if credit>math.MaxInt64-v.amount{return "",errors.New("credit overflow")};credit+=v.amount
  }else{return "",errors.New("invalid journal direction")}
 }
 if debit==0||debit!=credit{return "",errors.New("unbalanced journal")}
 no,e:=randomNo("J");if e!=nil{return "",e}
 res,e:=tx.Exec("INSERT INTO ledger_journal(journal_no,idempotency_key,event_type,biz_no,pay_no,merchant_id,channel_id,provider_trade_no,currency,amount,fee_amount,occurred_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",no,idempotency,event,biz,pay,merchant,channel,trade,currency,amount,feeAmount,occurred.UTC());if e!=nil{return "",e}
 jid,e:=res.LastInsertId();if e!=nil{return "",e}
 for _,v:=range entries{
  if v.amount==0{continue}
  if _,e=tx.Exec("INSERT INTO ledger_entry(journal_id,account_id,direction,amount,currency) VALUES(?,?,?,?,?)",jid,v.account,v.direction,v.amount,currency);e!=nil{return "",e}
  column:="debit_total";if v.direction=="CREDIT"{column="credit_total"}
  q:="UPDATE ledger_account SET "+column+"="+column+"+? WHERE id=? AND status=1 AND "+column+"<=?"
  res,e=tx.Exec(q,v.amount,v.account,int64(math.MaxInt64)-v.amount);if e!=nil{return "",e}
  n,e:=res.RowsAffected();if e!=nil{return "",e};if n!=1{return "",errors.New("ledger account total overflow or disabled")}
 }
 return no,nil
}
func(s Service) postPayment(ctx context.Context,v PaymentPost)(any,error){
 if !code.MatchString(v.PayNo)||!code.MatchString(v.BizNo)||v.MerchantID==0||v.ChannelID==0||v.Amount<=0||v.Amount>9007199254740991||v.Currency!="CNY"||v.FeeBP<0||v.FeeBP>10000||v.ProviderTradeNo==""||len(v.ProviderTradeNo)>128||v.PaidAt.IsZero(){return nil,rpcwire.Bad("invalid payment posting")}
 feeAmount:=fee(v.Amount,v.FeeBP);net:=v.Amount-feeAmount;idem:="payment:"+v.PayNo
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 exists,e:=s.existing(tx,idem,"payment.success",v.BizNo,v.PayNo,v.ProviderTradeNo,v.Currency,v.MerchantID,v.ChannelID,v.Amount,feeAmount);if e!=nil{return nil,e};if exists{return map[string]string{"status":"POSTED"},tx.Commit()}
 channel,e:=s.account(tx,fmt.Sprintf("channel:receivable:%d:%s",v.ChannelID,v.Currency),"ASSET",v.Currency,0,v.ChannelID);if e!=nil{return nil,e}
 merchant,e:=s.account(tx,fmt.Sprintf("merchant:payable:%d:%s",v.MerchantID,v.Currency),"LIABILITY",v.Currency,v.MerchantID,0);if e!=nil{return nil,e}
 revenue,e:=s.account(tx,"platform:fee-revenue:"+v.Currency,"REVENUE",v.Currency,0,0);if e!=nil{return nil,e}
 entries:=[]entry{{channel,"DEBIT",v.Amount},{merchant,"CREDIT",net}};if feeAmount>0{entries=append(entries,entry{revenue,"CREDIT",feeAmount})}
 if _,e=s.journal(tx,idem,"payment.success",v.BizNo,v.PayNo,v.MerchantID,v.ProviderTradeNo,v.Currency,v.ChannelID,v.Amount,feeAmount,v.PaidAt,entries);e!=nil{return nil,e}
 return map[string]string{"status":"POSTED"},tx.Commit()
}
func(s Service) postRefund(ctx context.Context,v RefundPost)(any,error){
 if !code.MatchString(v.RefundNo)||!code.MatchString(v.IdempotencyKey)||!code.MatchString(v.PayNo)||!code.MatchString(v.BizNo)||v.MerchantID==0||v.ChannelID==0||v.Amount<=0||v.Currency!="CNY"||v.ProviderRefundNo==""||v.OccurredAt.IsZero(){return nil,rpcwire.Bad("invalid refund posting")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var oldRefund,oldIdem,oldPay,oldBiz,oldCurrency,oldProvider string;var oldMerchant,oldChannel uint64;var oldAmount,oldFee int64
 e=tx.QueryRow("SELECT refund_no,idempotency_key,pay_no,biz_no,merchant_id,channel_id,amount,fee_reversed,currency,provider_refund_no FROM ledger_refund WHERE refund_no=? FOR UPDATE",v.RefundNo).Scan(&oldRefund,&oldIdem,&oldPay,&oldBiz,&oldMerchant,&oldChannel,&oldAmount,&oldFee,&oldCurrency,&oldProvider)
 if e==sql.ErrNoRows{
  e=tx.QueryRow("SELECT refund_no,idempotency_key,pay_no,biz_no,merchant_id,channel_id,amount,fee_reversed,currency,provider_refund_no FROM ledger_refund WHERE idempotency_key=? FOR UPDATE",v.IdempotencyKey).Scan(&oldRefund,&oldIdem,&oldPay,&oldBiz,&oldMerchant,&oldChannel,&oldAmount,&oldFee,&oldCurrency,&oldProvider)
  if e==nil{return nil,status.Error(codes.AlreadyExists,"refund idempotency key already used")}
 }
 if e==nil{
  if oldRefund!=v.RefundNo||oldIdem!=v.IdempotencyKey||oldPay!=v.PayNo||oldBiz!=v.BizNo||oldMerchant!=v.MerchantID||oldChannel!=v.ChannelID||oldAmount!=v.Amount||oldCurrency!=v.Currency||oldProvider!=v.ProviderRefundNo{return nil,status.Error(codes.AlreadyExists,"refund idempotency conflict")}
  return map[string]string{"status":"POSTED","fee_reversed":fmt.Sprint(oldFee)},tx.Commit()
 }
 if e!=sql.ErrNoRows{return nil,e}
 idem:="refund:"+v.RefundNo
 var original,originalFee int64;var channelID,merchantID uint64;var currency string
 if e=tx.QueryRow("SELECT amount,fee_amount,channel_id,currency,merchant_id FROM ledger_journal WHERE pay_no=? AND event_type='payment.success' FOR UPDATE",v.PayNo).Scan(&original,&originalFee,&channelID,&currency,&merchantID);e!=nil{return nil,e}
 // Backward compatibility for journals created before merchant_id was stored
 // on the journal header. New journals never depend on an optional entry.
 if merchantID==0{
  var legacy sql.NullInt64
  e=tx.QueryRow("SELECT MIN(a.merchant_id) FROM ledger_journal j JOIN ledger_entry le ON le.journal_id=j.id JOIN ledger_account a ON a.id=le.account_id WHERE j.pay_no=? AND j.event_type='payment.success' AND a.account_type='LIABILITY' AND le.direction='CREDIT' GROUP BY j.id HAVING COUNT(DISTINCT a.merchant_id)=1",v.PayNo).Scan(&legacy)
  if e==nil&&legacy.Valid{merchantID=uint64(legacy.Int64)}else if e!=nil&&e!=sql.ErrNoRows{return nil,e}
 }
 if original<=0||channelID!=v.ChannelID||merchantID!=v.MerchantID||currency!=v.Currency{return nil,status.Error(codes.FailedPrecondition,"refund does not match original payment")}
 var prior,priorFee int64
 if e=tx.QueryRow("SELECT COALESCE(SUM(amount),0),COALESCE(SUM(fee_reversed),0) FROM ledger_refund WHERE pay_no=? AND status='SUCCESS'",v.PayNo).Scan(&prior,&priorFee);e!=nil{return nil,e}
 if prior>original-v.Amount{return nil,status.Error(codes.FailedPrecondition,"refund amount exceeds remaining paid amount")}
 cumulative:=prior+v.Amount;targetFee:=proRata(cumulative,original,originalFee);feeReverse:=targetFee-priorFee
 if feeReverse<0||feeReverse>v.Amount{return nil,errors.New("invalid refund fee allocation")}
 net:=v.Amount-feeReverse
 channel,e:=s.account(tx,fmt.Sprintf("channel:receivable:%d:%s",channelID,currency),"ASSET",currency,0,channelID);if e!=nil{return nil,e}
 merchant,e:=s.account(tx,fmt.Sprintf("merchant:payable:%d:%s",merchantID,currency),"LIABILITY",currency,merchantID,0);if e!=nil{return nil,e}
 revenue,e:=s.account(tx,"platform:fee-revenue:"+currency,"REVENUE",currency,0,0);if e!=nil{return nil,e}
 entries:=[]entry{{channel,"CREDIT",v.Amount}};if net>0{entries=append(entries,entry{merchant,"DEBIT",net})};if feeReverse>0{entries=append(entries,entry{revenue,"DEBIT",feeReverse})}
 if _,e=s.journal(tx,idem,"refund.success",v.BizNo,v.PayNo,v.MerchantID,v.ProviderRefundNo,v.Currency,v.ChannelID,v.Amount,feeReverse,v.OccurredAt,entries);e!=nil{return nil,e}
 if _,e=tx.Exec("INSERT INTO ledger_refund(refund_no,idempotency_key,pay_no,biz_no,merchant_id,channel_id,amount,fee_reversed,currency,status,provider_refund_no) VALUES(?,?,?,?,?,?,?,?,?,'SUCCESS',?)",v.RefundNo,v.IdempotencyKey,v.PayNo,v.BizNo,v.MerchantID,v.ChannelID,v.Amount,feeReverse,v.Currency,v.ProviderRefundNo);e!=nil{return nil,e}
 return map[string]string{"status":"POSTED","fee_reversed":fmt.Sprint(feeReverse)},tx.Commit()
}
func(s Service) balance(ctx context.Context,raw []byte)(any,error){
 var q struct{Currency string `json:"currency"`;MerchantID uint64 `json:"merchant_id"`;ChannelID uint64 `json:"channel_id"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.Currency!=""&&q.Currency!="CNY"{return nil,rpcwire.Bad("unsupported currency")}
 rows,e:=s.DB.QueryContext(ctx,"SELECT account_key,account_type,currency,merchant_id,channel_id,debit_total,credit_total,debit_total-credit_total AS balance_minor FROM ledger_account WHERE status=1 AND (?='' OR currency=?) AND (?=0 OR merchant_id=?) AND (?=0 OR channel_id=?) ORDER BY account_key LIMIT 1000",q.Currency,q.Currency,q.MerchantID,q.MerchantID,q.ChannelID,q.ChannelID);if e!=nil{return nil,e};defer rows.Close()
 out:=[]map[string]any{};for rows.Next(){var k,t,c string;var m,ch uint64;var d,cr,b int64;if e=rows.Scan(&k,&t,&c,&m,&ch,&d,&cr,&b);e!=nil{return nil,e};out=append(out,map[string]any{"account_key":k,"account_type":t,"currency":c,"merchant_id":m,"channel_id":ch,"debit_total":d,"credit_total":cr,"balance_minor":b})};return out,rows.Err()
}
func(s Service) journals(ctx context.Context,raw []byte)(any,error){
 var q struct{BizNo string `json:"biz_no"`;PayNo string `json:"pay_no"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e}
 rows,e:=s.DB.QueryContext(ctx,"SELECT journal_no,idempotency_key,event_type,biz_no,pay_no,merchant_id,provider_trade_no,channel_id,currency,amount,fee_amount,state,occurred_at,created_at FROM ledger_journal WHERE (?='' OR biz_no=?) AND (?='' OR pay_no=?) ORDER BY id DESC LIMIT 500",q.BizNo,q.BizNo,q.PayNo,q.PayNo);if e!=nil{return nil,e};defer rows.Close()
 type item struct{No,Idempotency,Type,Biz,Pay,Trade,Currency,State string;MerchantID uint64 `json:"merchant_id"`;Channel uint64;Amount,Fee int64;Occurred,Created time.Time}
 out:=[]item{};for rows.Next(){var v item;if e=rows.Scan(&v.No,&v.Idempotency,&v.Type,&v.Biz,&v.Pay,&v.MerchantID,&v.Trade,&v.Channel,&v.Currency,&v.Amount,&v.Fee,&v.State,&v.Occurred,&v.Created);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
}
func(s Service) importSettlement(ctx context.Context,v SettlementImport)(any,error){
 if !code.MatchString(v.BatchNo)||v.ChannelID==0||v.Currency!="CNY"||v.StatementDate.IsZero()||len(v.Lines)==0||len(v.Lines)>10000{return nil,rpcwire.Bad("invalid settlement statement")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var exists string;e=tx.QueryRow("SELECT state FROM ledger_settlement_batch WHERE batch_no=? FOR UPDATE",v.BatchNo).Scan(&exists)
 if e==nil{return map[string]string{"status":exists},tx.Commit()};if e!=sql.ErrNoRows{return nil,e}
 total,matched:=int64(0),int64(0);seen:=map[string]bool{}
 type lineState struct{line SettlementLine;state string;hash []byte};items:=make([]lineState,0,len(v.Lines))
 for _,line:=range v.Lines{
  if !code.MatchString(line.ProviderTradeNo)||!code.MatchString(line.PayNo)||line.Amount<=0||line.Currency!=v.Currency{return nil,rpcwire.Bad("invalid settlement line")}
  if seen[line.ProviderTradeNo]{return nil,rpcwire.Bad("duplicate provider trade number in statement")};seen[line.ProviderTradeNo]=true
  if total>math.MaxInt64-line.Amount{return nil,rpcwire.Bad("statement total overflow")};total+=line.Amount
  raw,_:=json.Marshal(line);sum:=sha256.Sum256(raw);state:="MISSING"
  var expected int64;var cur,trade string;var channel uint64
  qe:=tx.QueryRow("SELECT amount,currency,provider_trade_no,channel_id FROM ledger_journal WHERE pay_no=? AND event_type='payment.success' FOR UPDATE",line.PayNo).Scan(&expected,&cur,&trade,&channel)
  if qe==nil{if expected==line.Amount&&cur==line.Currency&&trade==line.ProviderTradeNo&&channel==v.ChannelID{state="MATCHED";matched+=line.Amount}else{state="AMOUNT_MISMATCH"}}else if qe!=sql.ErrNoRows{return nil,qe}
  items=append(items,lineState{line,state,sum[:]})
 }
 state:="MATCHED";if matched!=total{state="MISMATCH"}
 if _,e=tx.Exec("INSERT INTO ledger_settlement_batch(batch_no,channel_id,currency,statement_date,total_amount,matched_amount,state) VALUES(?,?,?,?,?,?,?)",v.BatchNo,v.ChannelID,v.Currency,v.StatementDate.Format("2006-01-02"),total,matched,state);e!=nil{return nil,e}
 for _,it:=range items{if _,e=tx.Exec("INSERT INTO ledger_settlement_line(batch_no,provider_trade_no,pay_no,amount,currency,state,raw_hash) VALUES(?,?,?,?,?,?,?)",v.BatchNo,it.line.ProviderTradeNo,it.line.PayNo,it.line.Amount,it.line.Currency,it.state,it.hash);e!=nil{return nil,e}}
 return map[string]any{"status":state,"total_amount":total,"matched_amount":matched,"line_count":len(items)},tx.Commit()
}
func(s Service) postSettlement(ctx context.Context,raw []byte)(any,error){
 var q struct{BatchNo string `json:"batch_no"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if !code.MatchString(q.BatchNo){return nil,rpcwire.Bad("invalid batch number")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var channel uint64;var currency,state string;var amount int64
 if e=tx.QueryRow("SELECT channel_id,currency,state,matched_amount FROM ledger_settlement_batch WHERE batch_no=? FOR UPDATE",q.BatchNo).Scan(&channel,&currency,&state,&amount);e!=nil{return nil,e}
 if state=="SETTLED"{return map[string]string{"status":"SETTLED"},tx.Commit()}
 if state!="MATCHED"||amount<=0{return nil,status.Error(codes.FailedPrecondition,"settlement batch is not fully matched")}
 idem:="settlement:"+q.BatchNo
 exists,e:=s.existing(tx,idem,"channel.settlement",q.BatchNo,"","",currency,0,channel,amount,0);if e!=nil{return nil,e}
 if !exists{
  bank,e:=s.account(tx,"platform:bank-cash:"+currency,"ASSET",currency,0,0);if e!=nil{return nil,e}
  clearing,e:=s.account(tx,fmt.Sprintf("channel:receivable:%d:%s",channel,currency),"ASSET",currency,0,channel);if e!=nil{return nil,e}
  var debit,credit int64
  if e=tx.QueryRow("SELECT debit_total,credit_total FROM ledger_account WHERE id=? FOR UPDATE",clearing).Scan(&debit,&credit);e!=nil{return nil,e}
  if debit-credit<amount{return nil,status.Error(codes.FailedPrecondition,"settlement exceeds channel receivable balance")}
  if _,e=s.journal(tx,idem,"channel.settlement",q.BatchNo,"",0,"",currency,channel,amount,0,time.Now(),[]entry{{bank,"DEBIT",amount},{clearing,"CREDIT",amount}});e!=nil{return nil,e}
 }
 if _,e=tx.Exec("UPDATE ledger_settlement_batch SET state='SETTLED' WHERE batch_no=? AND state='MATCHED'",q.BatchNo);e!=nil{return nil,e}
 return map[string]string{"status":"SETTLED"},tx.Commit()
}
func(s Service) reconcile(ctx context.Context,v ReconciliationRun)(any,error){
 if !code.MatchString(v.RunNo)||!code.MatchString(v.Source)||v.StatementDate.IsZero()||len(v.Lines)==0||len(v.Lines)>10000{return nil,rpcwire.Bad("invalid reconciliation run")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var old string;e=tx.QueryRow("SELECT state FROM ledger_reconciliation_run WHERE run_no=? FOR UPDATE",v.RunNo).Scan(&old);if e==nil{return map[string]string{"status":old},tx.Commit()};if e!=sql.ErrNoRows{return nil,e}
 seen:=map[string]bool{};matched,mismatch:=0,0
 type reconItem struct{line ReconciliationLine;expected int64;state string};items:=make([]reconItem,0,len(v.Lines))
 for _,line:=range v.Lines{
  if !code.MatchString(line.ExternalRef)||(line.PayNo!=""&&!code.MatchString(line.PayNo))||line.Amount<0||line.Currency!="CNY"{return nil,rpcwire.Bad("invalid reconciliation line")}
  state:="MISSING";expected:=int64(0)
  if seen[line.ExternalRef]{state="DUPLICATE"}else{
   seen[line.ExternalRef]=true
   var cur string
   var qe error
   if line.PayNo!=""{qe=tx.QueryRow("SELECT amount,currency FROM ledger_journal WHERE pay_no=? AND event_type='payment.success'",line.PayNo).Scan(&expected,&cur)}else{qe=tx.QueryRow("SELECT amount,currency FROM ledger_journal WHERE provider_trade_no=? AND event_type='merchant.payout'",line.ExternalRef).Scan(&expected,&cur)}
   if qe==nil{if expected==line.Amount&&cur==line.Currency{state="MATCHED"}else{state="AMOUNT_MISMATCH"}}else if qe!=sql.ErrNoRows{return nil,qe}
  }
  if state=="MATCHED"{matched++}else{mismatch++}
  items=append(items,reconItem{line,expected,state})
 }
 state:="COMPLETED";if mismatch>0{state="MISMATCH"}
 if _,e=tx.Exec("INSERT INTO ledger_reconciliation_run(run_no,source,statement_date,total_lines,matched_lines,mismatch_lines,state) VALUES(?,?,?,?,?,?,?)",v.RunNo,v.Source,v.StatementDate.Format("2006-01-02"),len(v.Lines),matched,mismatch,state);e!=nil{return nil,e}
 for _,it:=range items{if _,e=tx.Exec("INSERT INTO ledger_reconciliation_item(run_no,external_ref,pay_no,expected_amount,actual_amount,state) VALUES(?,?,?,?,?,?)",v.RunNo,it.line.ExternalRef,it.line.PayNo,it.expected,it.line.Amount,it.state);e!=nil{return nil,e}}
 return map[string]any{"status":state,"matched_lines":matched,"mismatch_lines":mismatch},tx.Commit()
}
func(s Service) reconciliationRuns(ctx context.Context,raw []byte)(any,error){
 var q struct{Source string `json:"source"`};if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e}
 rows,e:=s.DB.QueryContext(ctx,"SELECT run_no,source,statement_date,total_lines,matched_lines,mismatch_lines,state,created_at FROM ledger_reconciliation_run WHERE (?='' OR source=?) ORDER BY created_at DESC LIMIT 200",q.Source,q.Source);if e!=nil{return nil,e};defer rows.Close()
 type item struct{RunNo,Source,State string;Date time.Time;Total,Matched,Mismatch uint32;Created time.Time}
 out:=[]item{};for rows.Next(){var v item;if e=rows.Scan(&v.RunNo,&v.Source,&v.Date,&v.Total,&v.Matched,&v.Mismatch,&v.State,&v.Created);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
}

type PayoutPrepare struct{
 BatchNo string `json:"batch_no"`
 IdempotencyKey string `json:"idempotency_key"`
 MerchantID uint64 `json:"merchant_id"`
 Amount int64 `json:"amount"`
 Currency string `json:"currency"`
}
type PayoutConfirm struct{
 BatchNo string `json:"batch_no"`
 BankReference string `json:"bank_reference"`
 PaidAt time.Time `json:"paid_at"`
}
func(s Service) preparePayout(ctx context.Context,raw []byte)(any,error){
 var v PayoutPrepare
 if e:=rpcwire.Decode(raw,&v);e!=nil{return nil,e}
 if !code.MatchString(v.BatchNo)||!code.MatchString(v.IdempotencyKey)||v.MerchantID==0||v.Amount<=0||v.Currency!="CNY"{return nil,rpcwire.Bad("invalid merchant payout")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var oldNo,oldCurrency,oldState string;var oldAmount int64
 e=tx.QueryRow("SELECT batch_no,amount,currency,state FROM ledger_merchant_payout_batch WHERE merchant_id=? AND idempotency_key=? FOR UPDATE",v.MerchantID,v.IdempotencyKey).Scan(&oldNo,&oldAmount,&oldCurrency,&oldState)
 if e==nil{if oldNo!=v.BatchNo||oldAmount!=v.Amount||oldCurrency!=v.Currency{return nil,status.Error(codes.AlreadyExists,"payout idempotency conflict")};return map[string]string{"status":oldState,"batch_no":oldNo},tx.Commit()}
 if e!=sql.ErrNoRows{return nil,e}
 accountKey:=fmt.Sprintf("merchant:payable:%d:%s",v.MerchantID,v.Currency)
 var accountID uint64;var debit,credit int64
 if e=tx.QueryRow("SELECT id,debit_total,credit_total FROM ledger_account WHERE account_key=? AND status=1 FOR UPDATE",accountKey).Scan(&accountID,&debit,&credit);e!=nil{return nil,status.Error(codes.FailedPrecondition,"merchant payable balance not available")}
 var reserved int64
 if e=tx.QueryRow("SELECT COALESCE(SUM(amount),0) FROM ledger_merchant_payout_batch WHERE merchant_id=? AND currency=? AND state='PREPARED'",v.MerchantID,v.Currency).Scan(&reserved);e!=nil{return nil,e}
 available:=credit-debit
 if available<0||reserved>available||v.Amount>available-reserved{return nil,status.Error(codes.FailedPrecondition,"insufficient merchant payable balance")}
 if _,e=tx.Exec("INSERT INTO ledger_merchant_payout_batch(batch_no,idempotency_key,merchant_id,amount,currency,state) VALUES(?,?,?,?,?,'PREPARED')",v.BatchNo,v.IdempotencyKey,v.MerchantID,v.Amount,v.Currency);e!=nil{return nil,e}
 return map[string]string{"status":"PREPARED","batch_no":v.BatchNo},tx.Commit()
}
func(s Service) confirmPayout(ctx context.Context,raw []byte)(any,error){
 var v PayoutConfirm
 if e:=rpcwire.Decode(raw,&v);e!=nil{return nil,e}
 if !code.MatchString(v.BatchNo)||!code.MatchString(v.BankReference)||v.PaidAt.IsZero(){return nil,rpcwire.Bad("invalid payout confirmation")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var mid uint64;var amount int64;var currency,state string;var oldReference sql.NullString;var oldPaidAt sql.NullTime
 if e=tx.QueryRow("SELECT merchant_id,amount,currency,state,bank_reference,paid_at FROM ledger_merchant_payout_batch WHERE batch_no=? FOR UPDATE",v.BatchNo).Scan(&mid,&amount,&currency,&state,&oldReference,&oldPaidAt);e!=nil{return nil,e}
 // MySQL DATETIME(6) rounds fractional seconds to microsecond precision.
// Normalize before persistence to match the DATETIME(6) column precision.
paidAt:=v.PaidAt.UTC().Truncate(time.Microsecond)
if state=="PAID"{
  if oldReference.Valid&&oldReference.String==v.BankReference&&oldPaidAt.Valid{return map[string]string{"status":"PAID"},tx.Commit()}
  return nil,status.Error(codes.AlreadyExists,"payout already confirmed with different bank details")
 }
 if state!="PREPARED"{return nil,status.Error(codes.FailedPrecondition,"payout is not prepared")}
 merchant,e:=s.account(tx,fmt.Sprintf("merchant:payable:%d:%s",mid,currency),"LIABILITY",currency,mid,0);if e!=nil{return nil,e}
 bank,e:=s.account(tx,"platform:bank-cash:"+currency,"ASSET",currency,0,0);if e!=nil{return nil,e}
 idem:="merchant-payout:"+v.BatchNo
 exists,e:=s.existing(tx,idem,"merchant.payout",v.BatchNo,"",v.BankReference,currency,mid,0,amount,0);if e!=nil{return nil,e}
 if !exists{if _,e=s.journal(tx,idem,"merchant.payout",v.BatchNo,"",mid,v.BankReference,currency,0,amount,0,paidAt,[]entry{{merchant,"DEBIT",amount},{bank,"CREDIT",amount}});e!=nil{return nil,e}}
 if _,e=tx.Exec("UPDATE ledger_merchant_payout_batch SET state='PAID',bank_reference=?,paid_at=? WHERE batch_no=? AND state='PREPARED'",v.BankReference,paidAt,v.BatchNo);e!=nil{return nil,e}
 return map[string]string{"status":"PAID"},tx.Commit()
}
func(s Service) failPayout(ctx context.Context,raw []byte)(any,error){
 var v struct{BatchNo string `json:"batch_no"`;Reason string `json:"reason"`}
 if e:=rpcwire.Decode(raw,&v);e!=nil{return nil,e}
 if !code.MatchString(v.BatchNo)||len(v.Reason)>256{return nil,rpcwire.Bad("invalid payout failure")}
 res,e:=s.DB.ExecContext(ctx,"UPDATE ledger_merchant_payout_batch SET state='FAILED',last_error=? WHERE batch_no=? AND state='PREPARED'",v.Reason,v.BatchNo);if e!=nil{return nil,e}
 n,e:=res.RowsAffected();if e!=nil{return nil,e};if n!=1{return nil,status.Error(codes.FailedPrecondition,"payout is not prepared")}
 return map[string]string{"status":"FAILED"},nil
}
func(s Service) listPayouts(ctx context.Context,raw []byte)(any,error){
 var q struct{MerchantID uint64 `json:"merchant_id"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.MerchantID==0{return nil,rpcwire.Bad("merchant required")}
 rows,e:=s.DB.QueryContext(ctx,"SELECT batch_no,idempotency_key,merchant_id,amount,currency,state,COALESCE(bank_reference,''),created_at,paid_at FROM ledger_merchant_payout_batch WHERE merchant_id=? ORDER BY created_at DESC LIMIT 200",q.MerchantID);if e!=nil{return nil,e};defer rows.Close()
 type item struct{BatchNo,IdempotencyKey,Currency,State,BankReference string;MerchantID uint64;Amount int64;CreatedAt time.Time;PaidAt sql.NullTime}
 out:=[]item{}
 for rows.Next(){var v item;if e=rows.Scan(&v.BatchNo,&v.IdempotencyKey,&v.MerchantID,&v.Amount,&v.Currency,&v.State,&v.BankReference,&v.CreatedAt,&v.PaidAt);e!=nil{return nil,e};out=append(out,v)}
 return out,rows.Err()
}
