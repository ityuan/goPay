package trade
import(
 "context";"database/sql";"os";"sync";"sync/atomic";"testing";"time"
 "github.com/go-sql-driver/mysql"
 "github.com/ityuan/goPay/apps/rpc/channel/routing"
 "github.com/ityuan/goPay/apps/rpc/trade/domain"
 "github.com/ityuan/goPay/pkg/payment/contract"
)
func TestPersistBeforeDispatchAndOutbox(t *testing.T){
 dsn:=os.Getenv("GOPAY_TEST_ADMIN_DSN");if dsn==""{t.Skip("disposable MySQL required")}
 cfg,e:=mysql.ParseDSN(dsn);if e!=nil{t.Fatal(e)};cfg.DBName="mpay_trade"
 db,e:=sql.Open("mysql",cfg.FormatDSN());if e!=nil{t.Fatal(e)};defer db.Close()
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
 v,e:=(Service{DB:db}).Create(ctx,CreateRequest{MerchantID:99902,IdempotencyKey:"ci_execution_1234",Payment:CreatePayment{MerchantOrderNo:"CI_EXECUTION",Subject:"Test",Amount:100,Currency:"CNY",PaymentMethod:"alipay",NotifyURL:"https://example.com/notify",ExpireSeconds:900}});if e!=nil{t.Fatal(e)}
 var calls atomic.Int32
 x:=Executor{DB:db,Select:func(context.Context,uint64,string,int64)(routing.Candidate,error){return routing.Candidate{ChannelID:999,ConfigVersion:1,PluginCode:"test",FeeBP:60},nil},
 Reserve:func(context.Context,Attempt)error{return nil},
 Pay:func(ctx context.Context,a Attempt)(contract.Result,error){
  calls.Add(1)
  var state string;if e:=db.QueryRowContext(ctx,"SELECT status FROM pay_order WHERE pay_no=?",a.PayNo).Scan(&state);e!=nil||state!="DISPATCHING"{t.Errorf("dispatch not persisted: %s %v",state,e)}
  return contract.Result{Status:contract.Paying,PresentationType:"qr",Presentation:"test:nonpayable"},nil
 }}
 a,e:=x.Prepare(ctx,99902,v.OrderNo);if e!=nil{t.Fatal(e)}
 b,e:=x.Prepare(ctx,99902,v.OrderNo);if e!=nil||b.PayNo!=a.PayNo{t.Fatal(b,e)}
 var wg sync.WaitGroup
 for range 6{wg.Add(1);go func(){defer wg.Done();if e:=x.Dispatch(ctx,v.OrderNo);e!=nil{t.Error(e)}}()};wg.Wait()
 if calls.Load()!=1{t.Fatalf("upstream calls: %d",calls.Load())}
 fact:=VerifiedFact{PayNo:a.PayNo,ChannelID:a.ChannelID,Amount:100,Currency:"CNY",TradeNo:"ci_trade_999",PaidAt:time.Now().UTC().Truncate(time.Microsecond),Event:domain.VerifiedSuccess}
 if e=x.RecordFact(ctx,fact);e!=nil{t.Fatal(e)}
 if e=x.RecordFact(ctx,fact);e!=nil{t.Fatal(e)}
 var count int;if e=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM outbox_event WHERE event_id=? AND event_type='quota.confirm'",a.PayNo+":SUCCESS").Scan(&count);e!=nil||count!=1{t.Fatal(count,e)}
 fact.Amount=101;if e=x.RecordFact(ctx,fact);e==nil{t.Fatal("mismatched amount accepted")}
}
