package channel

import (
 "context"
 "time"

 "github.com/ityuan/goPay/pkg/rpcwire"
)

type ChannelStatsQuery struct {
 ChannelID uint64 `json:"channel_id"`
 MerchantID uint64 `json:"merchant_id"`
 FromDate string `json:"from_date"`
 ToDate string `json:"to_date"`
}
type ChannelDailyStats struct {
 Date time.Time `json:"stat_date"`
 ChannelID uint64 `json:"channel_id"`
 MerchantID uint64 `json:"merchant_id"`
 SuccessAmount int64 `json:"success_amount"`
 SuccessCount int64 `json:"success_count"`
 OrderCount int64 `json:"order_count"`
 PendingAmount int64 `json:"pending_amount"`
 PendingCount int64 `json:"pending_count"`
}
func parseChannelStatsRange(q ChannelStatsQuery,now time.Time)(time.Time,time.Time,error){
 from:=now.UTC().Truncate(24*time.Hour).AddDate(0,0,-29)
 to:=now.UTC().Truncate(24*time.Hour).AddDate(0,0,1)
 var err error
 if q.FromDate!=""{from,err=time.ParseInLocation("2006-01-02",q.FromDate,time.UTC);if err!=nil{return time.Time{},time.Time{},rpcwire.Bad("invalid from_date")}}
 if q.ToDate!=""{d,e:=time.ParseInLocation("2006-01-02",q.ToDate,time.UTC);if e!=nil{return time.Time{},time.Time{},rpcwire.Bad("invalid to_date")};to=d.AddDate(0,0,1)}
 if !to.After(from)||to.Sub(from)>90*24*time.Hour{return time.Time{},time.Time{},rpcwire.Bad("channel statistics range must be 1 to 90 days")}
 return from,to,nil
}
func(s Service) stats(ctx context.Context,raw []byte)(any,error){
 var q ChannelStatsQuery
 if err:=rpcwire.Decode(raw,&q);err!=nil{return nil,err}
 from,to,err:=parseChannelStatsRange(q,time.Now());if err!=nil{return nil,err}
 rows,err:=s.DB.QueryContext(ctx,`SELECT d.stat_date,d.channel_id,d.merchant_id,d.success_amount,d.success_count,d.order_count,
 COALESCE(p.pending_amount,0),COALESCE(p.pending_count,0)
 FROM channel_daily_quota d LEFT JOIN channel_pending_quota p ON p.channel_id=d.channel_id AND p.merchant_id=d.merchant_id
 WHERE d.stat_date>=? AND d.stat_date<? AND (?=0 OR d.channel_id=?) AND (?=0 OR d.merchant_id=?)
 ORDER BY d.stat_date DESC,d.channel_id,d.merchant_id LIMIT 10000`,
 from.Format("2006-01-02"),to.Format("2006-01-02"),q.ChannelID,q.ChannelID,q.MerchantID,q.MerchantID)
 if err!=nil{return nil,err};defer rows.Close()
 out:=[]ChannelDailyStats{}
 for rows.Next(){var v ChannelDailyStats;if err=rows.Scan(&v.Date,&v.ChannelID,&v.MerchantID,&v.SuccessAmount,&v.SuccessCount,&v.OrderCount,&v.PendingAmount,&v.PendingCount);err!=nil{return nil,err};out=append(out,v)}
 return out,rows.Err()
}
