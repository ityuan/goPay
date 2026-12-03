package trade
import("context";"database/sql";"time"
 "github.com/ityuan/goPay/pkg/rpcwire"
 "google.golang.org/grpc/codes"
 "google.golang.org/grpc/status"
)
type Service struct{DB *sql.DB; Runtime *Runtime}
type BizRow struct{BizNo string `json:"biz_no"`;MerchantID uint64 `json:"merchant_id"`;MerchantOrderNo string `json:"merchant_order_no"`;Amount int64 `json:"amount"`;Currency string `json:"currency"`;Status string `json:"status"`;CreatedAt time.Time `json:"created_at"`}
type PayRow struct{PayNo string `json:"pay_no"`;BizNo string `json:"biz_no"`;MerchantID uint64 `json:"merchant_id"`;ChannelID uint64 `json:"channel_id"`;Attempt int `json:"attempt_no"`;Amount int64 `json:"amount"`;Currency string `json:"currency"`;Status string `json:"status"`;ChannelTradeNo *string `json:"channel_trade_no"`;CreatedAt time.Time `json:"created_at"`}
func(s Service)Handle(ctx context.Context,c rpcwire.Command)(any,error){
 switch c.Action{
 case "provider.callback":
  if s.Runtime==nil{return nil,status.Error(codes.Unavailable,"execution unavailable")};return s.Runtime.Callback(ctx,c.Body)
 case "open.create":return s.create(ctx,c.Body)
 case "open.query":return s.query(ctx,c.Body)
 case "refund.create":return s.createRefund(ctx,c.Body)
 case "refund.query":return s.queryRefund(ctx,c.Body)
 case "bizorder.list":
  rows,e:=s.DB.QueryContext(ctx,"SELECT biz_no,merchant_id,merchant_order_no,amount,currency,status,created_at FROM biz_order ORDER BY created_at DESC,biz_no DESC LIMIT 500");if e!=nil{return nil,e};defer rows.Close()
  out:=[]BizRow{};for rows.Next(){var v BizRow;if e=rows.Scan(&v.BizNo,&v.MerchantID,&v.MerchantOrderNo,&v.Amount,&v.Currency,&v.Status,&v.CreatedAt);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
 case "trade.stats.overview":return s.operationsOverview(ctx,c.Body)
 case "bizorder.get":return s.businessOrderDetail(ctx,c.Body)
 case "payorder.get":return s.paymentOrderDetail(ctx,c.Body)
 case "refund.list":return s.refundList(ctx,c.Body)
 case "notify.list":return s.notifyList(ctx,c.Body)
 case "notify.retry":return s.retryNotification(ctx,c.Body)
 case "notify.retry.history":return s.notificationRetryHistory(ctx,c.Body)
 case "payorder.list":
  rows,e:=s.DB.QueryContext(ctx,"SELECT pay_no,biz_no,merchant_id,channel_id,attempt_no,amount,currency,status,channel_trade_no,created_at FROM pay_order ORDER BY created_at DESC,pay_no DESC LIMIT 500");if e!=nil{return nil,e};defer rows.Close()
  out:=[]PayRow{};for rows.Next(){var v PayRow;if e=rows.Scan(&v.PayNo,&v.BizNo,&v.MerchantID,&v.ChannelID,&v.Attempt,&v.Amount,&v.Currency,&v.Status,&v.ChannelTradeNo,&v.CreatedAt);e!=nil{return nil,e};out=append(out,v)};return out,rows.Err()
 default:return nil,status.Error(codes.Unimplemented,"trade execution not enabled")
 }
}
