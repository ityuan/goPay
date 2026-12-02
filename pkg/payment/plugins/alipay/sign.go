package alipay
import("crypto/rsa";"errors";"sort";"strings";"net/url";"github.com/ityuan/goPay/pkg/payment/provider")
// Canonical creates sorted unescaped key=value pairs; URL encoding is
// applied only after signing. Notify verification excludes sign_type.
func Canonical(params map[string]string,notify bool)string{
 keys:=make([]string,0,len(params))
 for k,v:=range params{if k!="sign"&&(!notify||k!="sign_type")&&v!=""{keys=append(keys,k)}}
 sort.Strings(keys);parts:=make([]string,0,len(keys))
 for _,k:=range keys{parts=append(parts,k+"="+params[k])};return strings.Join(parts,"&")
}
func SignRequest(key *rsa.PrivateKey,params map[string]string)(string,error){
 if params["sign_type"]!="RSA2"{return "",errors.New("RSA2 required")}
 return provider.SignRSA2(key,[]byte(Canonical(params,false)))
}
func VerifyNotify(key *rsa.PublicKey,values url.Values)error{
 params:=map[string]string{}
 for k,v:=range values{if len(v)!=1{return errors.New("duplicate notification field")};params[k]=v[0]}
 if params["sign_type"]!="RSA2"||params["sign"]==""{return errors.New("RSA2 signature required")}
 return provider.VerifyRSA2(key,[]byte(Canonical(params,true)),params["sign"])
}
