package main
import("context";"flag";"fmt";"log";"os";"strings";"bufio";"time"
 "github.com/ityuan/goPay/apps/rpc/system"
 "github.com/ityuan/goPay/pkg/bootstrap"
 "github.com/ityuan/goPay/pkg/rpcwire"
)
func main(){
 addr:=flag.String("listen","127.0.0.1:9101","loopback RPC address")
 internal:=flag.String("internal-key","./secrets/internal.key","private key file")
 jwt:=flag.String("jwt-key","./secrets/jwt.key","private JWT key file")
 install:=flag.String("install","","initial administrator username (CLI only)")
 flag.Parse()
 db,e:=bootstrap.DB("mpay_system");if e!=nil{log.Fatal(e)};defer db.Close()
 key,e:=bootstrap.Key(*jwt);if e!=nil{log.Fatal(e)}
 s:=system.Service{DB:db,JWTKey:key}
 if *install!=""{
  // Read password from stdin; use a silent terminal prompt or secret pipe.
  fmt.Fprintln(os.Stderr,"Read initial administrator password from stdin")
  scan:=bufio.NewScanner(os.Stdin);if !scan.Scan(){log.Fatal("password required")}
  ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
  if e=s.Install(ctx,*install,strings.TrimSuffix(scan.Text(),"\r"));e!=nil{log.Fatal(e)}
  fmt.Println("Installation complete");return
 }
 k,e:=bootstrap.Key(*internal);if e!=nil{log.Fatal(e)}
 log.Fatal(rpcwire.Serve(*addr,k,s.Handle))
}
