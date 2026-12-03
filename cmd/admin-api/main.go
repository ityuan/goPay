package main
import("context";"flag";"log";"net";"net/http";"os";"time"
 "github.com/ityuan/goPay/apps/api/admin"
 "github.com/ityuan/goPay/pkg/bootstrap"
 "github.com/ityuan/goPay/pkg/rpcwire"
)
func main(){
 addr:=flag.String("listen","127.0.0.1:8080","loopback HTTP address")
 system:=flag.String("system","127.0.0.1:9101","system RPC")
 merchant:=flag.String("merchant","127.0.0.1:9102","merchant RPC")
 channel:=flag.String("channel","127.0.0.1:9103","channel RPC")
 trade:=flag.String("trade","127.0.0.1:9104","trade RPC")
 ledger:=flag.String("ledger","127.0.0.1:9105","ledger RPC")
 ledgerKeyPath:=flag.String("ledger-key","./secrets/ledger.key","private ledger RPC key")

 internal:=flag.String("internal-key","./secrets/internal.key","private RPC key")
 flag.Parse()
 host,_,e:=net.SplitHostPort(*addr);if e!=nil||net.ParseIP(host)==nil||!net.ParseIP(host).IsLoopback(){log.Fatal("development API must bind to loopback")}
 k,e:=bootstrap.Key(*internal);if e!=nil{log.Fatal(e)}
 clients:=map[string]rpcwire.Client{}
 for name,address:=range map[string]string{"system":*system,"merchant":*merchant,"channel":*channel,"trade":*trade}{
  c,e:=rpcwire.Dial(address,k);if e!=nil{log.Fatal(e)};defer c.Conn.Close();clients[name]=c
 }
 ledgerKey,e:=bootstrap.Key(*ledgerKeyPath);if e!=nil{log.Fatal(e)}
 ledgerClient,e:=rpcwire.Dial(*ledger,ledgerKey);if e!=nil{log.Fatal(e)};defer ledgerClient.Conn.Close();clients["ledger"]=ledgerClient
 evidenceStore,e:=admin.NewS3EvidenceStore(context.Background());if e!=nil{log.Fatal(e)}
 clamAV:=os.Getenv("GOPAY_CLAMAV_ADDR");if clamAV==""{log.Fatal("GOPAY_CLAMAV_ADDR is required; evidence uploads fail closed without malware scanning")}
 // Explicit HTTP limits and no request-body logging (credentials).
 s:=http.Server{Addr:*addr,Handler:&admin.Gateway{Clients:clients,EvidenceStore:evidenceStore,ClamAVAddress:clamAV},ReadHeaderTimeout:5*time.Second,ReadTimeout:90*time.Second,WriteTimeout:90*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:16*1024}
 log.Fatal(s.ListenAndServe())
}
