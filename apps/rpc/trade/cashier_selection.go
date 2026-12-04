package trade
import("context";"database/sql";"time";"github.com/ityuan/goPay/pkg/rpcwire";"google.golang.org/grpc/codes";"google.golang.org/grpc/status")
func(s Service) cashierSelect(ctx context.Context,raw []byte)(any,error){
 var q struct{MerchantID uint64 `json:"merchant_id"`;OrderNo string `json:"order_no"`;Method string `json:"payment_method"`}
 if e:=rpcwire.Decode(raw,&q);e!=nil{return nil,e};if q.MerchantID==0||!orderCode.MatchString(q.OrderNo)||len(q.OrderNo)>64||(q.Method!="alipay"&&q.Method!="wechat"){return nil,rpcwire.Bad("invalid cashier selection")}
 tx,e:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelReadCommitted});if e!=nil{return nil,e};defer tx.Rollback()
 var state,method string;var expiry time.Time
 e=tx.QueryRowContext(ctx,"SELECT b.status,r.payment_method,r.expires_at FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no WHERE b.biz_no=? AND b.merchant_id=? FOR UPDATE",q.OrderNo,q.MerchantID).Scan(&state,&method,&expiry)
 if e==sql.ErrNoRows{return nil,status.Error(codes.NotFound,"payment not found")};if e!=nil{return nil,e}
 // Same selection is safe to retry; a different selection is never accepted.
 if method==q.Method{v,e:=view(ctx,tx,q.MerchantID,q.OrderNo);if e!=nil{return nil,e};return v,tx.Commit()}
 if method!="cashier"||state!="CREATED"||!expiry.After(time.Now().UTC()){return nil,status.Error(codes.FailedPrecondition,"payment method already locked or expired")}
 var count int;if e=tx.QueryRowContext(ctx,"SELECT COUNT(*) FROM pay_order WHERE biz_no=?",q.OrderNo).Scan(&count);e!=nil{return nil,e};if count!=0{return nil,status.Error(codes.FailedPrecondition,"payment already attempted")}
 if _,e=tx.ExecContext(ctx,"UPDATE biz_order_request SET payment_method=? WHERE biz_no=? AND payment_method='cashier'",q.Method,q.OrderNo);e!=nil{return nil,e}
 v,e:=view(ctx,tx,q.MerchantID,q.OrderNo);if e!=nil{return nil,e};return v,tx.Commit()
}
