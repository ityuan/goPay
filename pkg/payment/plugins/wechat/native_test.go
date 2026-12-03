package wechat
import("crypto/aes";"crypto/cipher";"encoding/base64";"testing";"github.com/ityuan/goPay/pkg/payment/contract")
func TestResourceAndFact(t *testing.T){
 key:=[]byte("0123456789abcdef0123456789abcdef")
 block,_:=aes.NewCipher(key);g,_:=cipher.NewGCM(block)
 nonce:="abcdefghijkl";aad:="transaction";plain:=[]byte("test")
 r:=resource{Algorithm:"AEAD_AES_256_GCM",Nonce:nonce,AAD:aad,Ciphertext:base64.StdEncoding.EncodeToString(g.Seal(nil,[]byte(nonce),plain,[]byte(aad)))}
 b,e:=decrypt(key,r);if e!=nil||string(b)!="test"{t.Fatal(e)}
 r.AAD="changed";if _,e=decrypt(key,r);e==nil{t.Fatal("tampered accepted")}
 n:=Native{AppID:"app",MchID:"mch"};o:=contract.ScanOrder{PayNo:"P1",Amount:100,Currency:"CNY"}
 b=[]byte(`{"appid":"app","mchid":"mch","out_trade_no":"P1","transaction_id":"WX1","trade_state":"SUCCESS","trade_type":"NATIVE","success_time":"2026-12-03T08:00:00+08:00","amount":{"total":100,"currency":"CNY"}}`)
 if v,e:=n.fact(o,b);e!=nil||v.Status!=contract.Success{t.Fatal(v,e)}
 o.Amount=101;if _,e=n.fact(o,b);e==nil{t.Fatal("amount mismatch")}
}
