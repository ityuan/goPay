package main
import("bytes";"encoding/base64";"context";"flag";"fmt";"log";"os";"strings";"bufio";"time"
 "github.com/ityuan/goPay/apps/rpc/system"
 "github.com/ityuan/goPay/pkg/bootstrap"
 "github.com/ityuan/goPay/pkg/rpcwire"
)
func main(){
 addr:=flag.String("listen","127.0.0.1:9101","loopback RPC address")
 internal:=flag.String("internal-key","./secrets/internal.key","private key file")
 runtimeAddr:=flag.String("storage-runtime","127.0.0.1:9115","dedicated storage runtime RPC")
 runtimeKeyPath:=flag.String("storage-runtime-key","./secrets/storage-runtime.key","dedicated runtime service key")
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
 configKey,e:=base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("GOPAY_CONFIG_ENCRYPTION_KEY")))
 if e!=nil||len(configKey)!=32||bytes.Equal(configKey,make([]byte,32)){log.Fatal("GOPAY_CONFIG_ENCRYPTION_KEY must contain 32 random bytes encoded as Base64")}
 runtimeKey,e:=bootstrap.Key(*runtimeKeyPath);if e!=nil{log.Fatal(e)}
 if bytes.Equal(runtimeKey,k)||bytes.Equal(runtimeKey,configKey)||bytes.Equal(configKey,key)||bytes.Equal(configKey,k){log.Fatal("configuration and runtime keys must be independent")}
 s.ConfigKey=configKey;s.StorageAllowed=os.Getenv("GOPAY_STORAGE_ALLOWED_ENDPOINTS")
 go func(){log.Fatal(rpcwire.Serve(*runtimeAddr,runtimeKey,s.RuntimeHandle))}()
 log.Fatal(rpcwire.Serve(*addr,k,s.Handle))
}
