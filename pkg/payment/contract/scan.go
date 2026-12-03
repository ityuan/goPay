package contract
import("context";"net/http";"time")
// ScanOrder binds provider facts to the local immutable attempt.
type ScanOrder struct{
 PayNo string
 Subject string
 Amount int64
 Currency string
 ExpiresAt time.Time
}
type ScanAdapter interface{
 Precreate(context.Context,ScanOrder)(Result,error)
 QueryOrder(context.Context,ScanOrder)(Result,error)
 CloseOrder(context.Context,ScanOrder)error
 Callback(ScanOrder,http.Header,[]byte)(Result,error)
}
