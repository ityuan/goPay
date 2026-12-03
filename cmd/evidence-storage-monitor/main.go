package main

import (
 "context"
 "fmt"
 "log"
 "net/http"
 "os"
 "strings"
 "sync/atomic"
 "time"

 "github.com/ityuan/goPay/apps/api/admin"
)

var s3Healthy atomic.Bool
var clamHealthy atomic.Bool
var lastCheck atomic.Int64
var clamDBAge atomic.Int64

func metrics()http.Handler{
 mux:=http.NewServeMux()
 mux.HandleFunc("/healthz",func(w http.ResponseWriter,r *http.Request){
  if !s3Healthy.Load()||!clamHealthy.Load(){http.Error(w,"evidence dependencies unhealthy",http.StatusServiceUnavailable);return}
  w.Header().Set("Content-Type","text/plain");_,_=w.Write([]byte("ok\n"))
 })
 mux.HandleFunc("/metrics",func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","text/plain; version=0.0.4; charset=utf-8")
  _,_=fmt.Fprintf(w,"gopay_evidence_s3_healthy %d\n",boolInt(s3Healthy.Load()))
  _,_=fmt.Fprintf(w,"gopay_clamav_healthy %d\n",boolInt(clamHealthy.Load()))
  _,_=fmt.Fprintf(w,"gopay_clamav_database_age_seconds %d\n",clamDBAge.Load())
  _,_=fmt.Fprintf(w,"gopay_evidence_monitor_last_check_timestamp_seconds %d\n",lastCheck.Load())
 })
 return mux
}
func boolInt(v bool)int{if v{return 1};return 0}
func check(ctx context.Context,store interface{HealthCheck(context.Context)error},clamAddr string)error{
 if err:=store.HealthCheck(ctx);err!=nil{s3Healthy.Store(false);return fmt.Errorf("S3: %w",err)}
 s3Healthy.Store(true)
 version,updated,err:=admin.ClamAVVersion(ctx,clamAddr)
 if err!=nil{clamHealthy.Store(false);return fmt.Errorf("ClamAV version: %w",err)}
 age:=time.Since(updated);if age<0{age=0};clamDBAge.Store(int64(age.Seconds()))
 if age>72*time.Hour{clamHealthy.Store(false);return fmt.Errorf("ClamAV database is stale (%s; %s)",age.Round(time.Minute),version)}
 clamHealthy.Store(true);lastCheck.Store(time.Now().Unix());return nil
}
func main(){
 ctx:=context.Background()
 store,err:=admin.NewS3EvidenceStore(ctx);if err!=nil{log.Fatal(err)}
 clamAddr:=strings.TrimSpace(os.Getenv("GOPAY_CLAMAV_ADDR"));if clamAddr==""{log.Fatal("GOPAY_CLAMAV_ADDR is required")}
 interval:=5*time.Minute
 if v:=os.Getenv("GOPAY_EVIDENCE_MONITOR_INTERVAL_SECONDS");v!=""{if n,e:=time.ParseDuration(v+"s");e==nil&&n>=30*time.Second&&n<=time.Hour{interval=n}}
 addr:=os.Getenv("GOPAY_EVIDENCE_METRICS_ADDR");if addr==""{addr="127.0.0.1:9092"}
 srv:=&http.Server{Addr:addr,Handler:metrics(),ReadHeaderTimeout:3*time.Second}
 go func(){if e:=srv.ListenAndServe();e!=nil&&e!=http.ErrServerClosed{log.Printf("evidence metrics server: %v",e)}}()
 tick:=time.NewTicker(interval);defer tick.Stop()
 for{c,cancel:=context.WithTimeout(ctx,2*time.Minute);if err=check(c,store,clamAddr);err!=nil{log.Printf("evidence dependency health check failed: %v",err)}else{log.Printf("evidence dependencies healthy")};cancel();<-tick.C}
}
