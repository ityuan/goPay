package main

import (
 "context"
 "fmt"
 "log"
 "net/http"
 "os"
 "sync/atomic"
 "time"

 "github.com/ityuan/goPay/apps/api/admin"
)

var s3Healthy atomic.Bool
var lastCheck atomic.Int64

func metrics()http.Handler{
 mux:=http.NewServeMux()
 mux.HandleFunc("/healthz",func(w http.ResponseWriter,r *http.Request){
  if !s3Healthy.Load(){http.Error(w,"evidence dependencies unhealthy",http.StatusServiceUnavailable);return}
  w.Header().Set("Content-Type","text/plain");_,_=w.Write([]byte("ok\n"))
 })
 mux.HandleFunc("/metrics",func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","text/plain; version=0.0.4; charset=utf-8")
  _,_=fmt.Fprintf(w,"gopay_evidence_s3_healthy %d\n",boolInt(s3Healthy.Load()))
  _,_=fmt.Fprintf(w,"gopay_evidence_monitor_last_check_timestamp_seconds %d\n",lastCheck.Load())
 })
 return mux
}
func boolInt(v bool)int{if v{return 1};return 0}
func check(ctx context.Context,store interface{HealthCheck(context.Context)error})error{
 if err:=store.HealthCheck(ctx);err!=nil{s3Healthy.Store(false);return fmt.Errorf("S3: %w",err)}
 s3Healthy.Store(true);lastCheck.Store(time.Now().Unix());return nil
}
func main(){
 ctx:=context.Background()
 store,err:=admin.NewS3EvidenceStore(ctx);if err!=nil{log.Fatal(err)}
 interval:=5*time.Minute
 if v:=os.Getenv("GOPAY_EVIDENCE_MONITOR_INTERVAL_SECONDS");v!=""{if n,e:=time.ParseDuration(v+"s");e==nil&&n>=30*time.Second&&n<=time.Hour{interval=n}}
 addr:=os.Getenv("GOPAY_EVIDENCE_METRICS_ADDR");if addr==""{addr="127.0.0.1:9092"}
 srv:=&http.Server{Addr:addr,Handler:metrics(),ReadHeaderTimeout:3*time.Second}
 go func(){if e:=srv.ListenAndServe();e!=nil&&e!=http.ErrServerClosed{log.Printf("evidence metrics server: %v",e)}}()
 tick:=time.NewTicker(interval);defer tick.Stop()
 for{c,cancel:=context.WithTimeout(ctx,2*time.Minute);if err=check(c,store);err!=nil{log.Printf("evidence dependency health check failed: %v",err)}else{log.Printf("evidence dependencies healthy")};cancel();<-tick.C}
}
