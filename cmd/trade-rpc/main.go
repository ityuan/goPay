package main
import("flag";"log";"github.com/ityuan/goPay/apps/rpc/trade";"github.com/ityuan/goPay/pkg/bootstrap";"github.com/ityuan/goPay/pkg/rpcwire")
func main(){
 addr:=flag.String("listen","127.0.0.1:9104","loopback address")
 internal:=flag.String("internal-key","./secrets/internal.key","private RPC key")
 flag.Parse()
 db,e:=bootstrap.DB("mpay_trade");if e!=nil{log.Fatal(e)};defer db.Close()
 key,e:=bootstrap.Key(*internal);if e!=nil{log.Fatal(e)}
 s:=trade.Service{DB:db};log.Fatal(rpcwire.Serve(*addr,key,s.Handle))
}
