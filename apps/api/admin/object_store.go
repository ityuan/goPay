package admin

import (
 "bufio"
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/url"
 "os"
 "strconv"
 "strings"
 "time"
)

type EvidenceObjectStore interface {
 Put(context.Context,string,string,string,int64,io.Reader) error
 Get(context.Context,string,string,int64)([]byte,error)
 Delete(context.Context,string) error
}
type s3EvidenceStore struct {
 endpoint *url.URL
 region,bucket,access,secret string
 encryption,kmsKeyID string
 backupStore *s3EvidenceStore
 client *http.Client
}
func envBool(k string)bool{return strings.EqualFold(os.Getenv(k),"true")||os.Getenv(k)=="1"}
func parseS3Endpoint(raw string,tls bool)(*url.URL,error){
 if raw==""{return nil,errors.New("S3 endpoint is required")}
 if !strings.Contains(raw,"://"){if tls{raw="https://"+raw}else{raw="http://"+raw}}
 u,err:=url.Parse(raw);if err!=nil||u.Host==""||(u.Scheme!="http"&&u.Scheme!="https"){return nil,errors.New("invalid S3 endpoint")}
 return u,nil
}
func NewS3EvidenceStore(ctx context.Context)(*s3EvidenceStore,error){
 raw:=strings.TrimSpace(os.Getenv("GOPAY_S3_ENDPOINT"))
 region:=os.Getenv("GOPAY_S3_REGION");if region==""{region="us-east-1"}
 bucket,backupBucket:=os.Getenv("GOPAY_S3_BUCKET"),os.Getenv("GOPAY_S3_BACKUP_BUCKET")
 access,secret:=os.Getenv("GOPAY_S3_ACCESS_KEY"),os.Getenv("GOPAY_S3_SECRET_KEY")
 if bucket==""||backupBucket==""||bucket==backupBucket||access==""||secret==""{return nil,errors.New("primary and backup S3 buckets and credentials are required")}
 tls:=envBool("GOPAY_S3_USE_TLS")
 endpoint,err:=parseS3Endpoint(raw,tls);if err!=nil{return nil,err}
 backupRaw:=strings.TrimSpace(os.Getenv("GOPAY_S3_BACKUP_ENDPOINT"));if backupRaw==""{backupRaw=raw}
 backupEndpoint,err:=parseS3Endpoint(backupRaw,envBool("GOPAY_S3_BACKUP_USE_TLS")||tls);if err!=nil{return nil,err}
 backupRegion:=os.Getenv("GOPAY_S3_BACKUP_REGION");if backupRegion==""{backupRegion=region}
 backupAccess:=os.Getenv("GOPAY_S3_BACKUP_ACCESS_KEY");if backupAccess==""{backupAccess=access}
 backupSecret:=os.Getenv("GOPAY_S3_BACKUP_SECRET_KEY");if backupSecret==""{backupSecret=secret}
 client:=&http.Client{Timeout:90*time.Second}
 encryption:=strings.TrimSpace(os.Getenv("GOPAY_S3_ENCRYPTION"));if encryption==""{encryption="AES256"}
 kmsKey:=strings.TrimSpace(os.Getenv("GOPAY_S3_KMS_KEY_ID"))
 if encryption!="AES256"&&encryption!="aws:kms"{return nil,errors.New("GOPAY_S3_ENCRYPTION must be AES256 or aws:kms")}
 if encryption=="aws:kms"&&kmsKey==""{return nil,errors.New("GOPAY_S3_KMS_KEY_ID is required for aws:kms")}
 backupEncryption:=strings.TrimSpace(os.Getenv("GOPAY_S3_BACKUP_ENCRYPTION"));if backupEncryption==""{backupEncryption=encryption}
 backupKMS:=strings.TrimSpace(os.Getenv("GOPAY_S3_BACKUP_KMS_KEY_ID"));if backupKMS==""&&backupEncryption=="aws:kms"{backupKMS=kmsKey}
 if backupEncryption!="AES256"&&backupEncryption!="aws:kms"{return nil,errors.New("GOPAY_S3_BACKUP_ENCRYPTION must be AES256 or aws:kms")}
 if backupEncryption=="aws:kms"&&backupKMS==""{return nil,errors.New("GOPAY_S3_BACKUP_KMS_KEY_ID is required for aws:kms")}
 s:=&s3EvidenceStore{endpoint:endpoint,region:region,bucket:bucket,access:access,secret:secret,encryption:encryption,kmsKeyID:kmsKey,client:client}
 s.backupStore=&s3EvidenceStore{endpoint:backupEndpoint,region:backupRegion,bucket:backupBucket,access:backupAccess,secret:backupSecret,encryption:backupEncryption,kmsKeyID:backupKMS,client:client}
 retention:=2555
 if v:=os.Getenv("GOPAY_EVIDENCE_RETENTION_DAYS");v!=""{n,e:=strconv.Atoi(v);if e!=nil||n<365||n>36500{return nil,errors.New("evidence retention must be 365..36500 days")};retention=n}
 if err=s.ensureBucket(ctx,bucket,retention);err!=nil{return nil,fmt.Errorf("configure primary S3 bucket: %w",err)}
 if err=s.backupStore.ensureBucket(ctx,backupBucket,retention);err!=nil{return nil,fmt.Errorf("configure backup S3 bucket: %w",err)}
 return s,nil
}
func hmacSHA(key []byte,data string)[]byte{h:=hmac.New(sha256.New,key);h.Write([]byte(data));return h.Sum(nil)}
func hexSHA(b []byte)string{h:=sha256.Sum256(b);return hex.EncodeToString(h[:])}
func (s *s3EvidenceStore) signed(ctx context.Context,method,bucket,key,query,contentType,payloadHash,metaHash string,body io.Reader,size int64)(*http.Response,error){
 u:=*s.endpoint
 path:=strings.TrimRight(u.Path,"/")+"/"+bucket
 if key!=""{path+="/"+key}
 u.Path=path
 u.RawPath=""
 u.RawQuery=query
 now:=time.Now().UTC();amzDate:=now.Format("20060102T150405Z");date:=now.Format("20060102")
 req,err:=http.NewRequestWithContext(ctx,method,u.String(),body);if err!=nil{return nil,err}
 req.ContentLength=size
 req.Header.Set("X-Amz-Date",amzDate);req.Header.Set("X-Amz-Content-Sha256",payloadHash)
 if contentType!=""{req.Header.Set("Content-Type",contentType)}
 if metaHash!=""{req.Header.Set("X-Amz-Meta-Sha256",metaHash)}
 host:=req.URL.Host
 signedHeaders:="host;x-amz-content-sha256;x-amz-date"
 canonicalHeaders:="host:"+host+"\n"+"x-amz-content-sha256:"+payloadHash+"\n"+"x-amz-date:"+amzDate+"\n"
 if contentType!=""{signedHeaders="content-type;"+signedHeaders;canonicalHeaders="content-type:"+contentType+"\n"+canonicalHeaders}
 if metaHash!=""{signedHeaders+=";x-amz-meta-sha256";canonicalHeaders+="x-amz-meta-sha256:"+metaHash+"\n"}
 if method==http.MethodPut&&key!=""&&s.encryption!=""{
  req.Header.Set("X-Amz-Server-Side-Encryption",s.encryption)
  signedHeaders+=";x-amz-server-side-encryption"
  canonicalHeaders+="x-amz-server-side-encryption:"+s.encryption+"\n"
  if s.encryption=="aws:kms"{
   req.Header.Set("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id",s.kmsKeyID)
   signedHeaders+=";x-amz-server-side-encryption-aws-kms-key-id"
   canonicalHeaders+="x-amz-server-side-encryption-aws-kms-key-id:"+s.kmsKeyID+"\n"
  }
 }
 canonicalQuery:=req.URL.Query().Encode()
 canonical:=method+"\n"+req.URL.EscapedPath()+"\n"+canonicalQuery+"\n"+canonicalHeaders+"\n"+signedHeaders+"\n"+payloadHash
 scope:=date+"/"+s.region+"/s3/aws4_request"
 toSign:="AWS4-HMAC-SHA256\n"+amzDate+"\n"+scope+"\n"+hexSHA([]byte(canonical))
 kDate:=hmacSHA([]byte("AWS4"+s.secret),date);kRegion:=hmacSHA(kDate,s.region);kService:=hmacSHA(kRegion,"s3");kSigning:=hmacSHA(kService,"aws4_request")
 sig:=hex.EncodeToString(hmacSHA(kSigning,toSign))
 req.Header.Set("Authorization","AWS4-HMAC-SHA256 Credential="+s.access+"/"+scope+", SignedHeaders="+signedHeaders+", Signature="+sig)
 return s.client.Do(req)
}
func (s *s3EvidenceStore) check(resp *http.Response,allowed ...int)error{
 defer resp.Body.Close()
 for _,v:=range allowed{if resp.StatusCode==v{io.Copy(io.Discard,io.LimitReader(resp.Body,4096));return nil}}
 b,_:=io.ReadAll(io.LimitReader(resp.Body,4096));return fmt.Errorf("S3 returned %s: %s",resp.Status,strings.TrimSpace(string(b)))
}
func (s *s3EvidenceStore) ensureBucket(ctx context.Context,bucket string,retention int)error{
 empty:=sha256.Sum256(nil);hash:=hex.EncodeToString(empty[:])
 r,err:=s.signed(ctx,http.MethodPut,bucket,"","","",hash,"",strings.NewReader(""),0);if err!=nil{return err}
 if err=s.check(r,200,201,204,409);err!=nil{return err}
 versionXML:=[]byte("<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>")
 vh:=hexSHA(versionXML);r,err=s.signed(ctx,http.MethodPut,bucket,"","versioning=","application/xml",vh,"",strings.NewReader(string(versionXML)),int64(len(versionXML)));if err!=nil{return err};if err=s.check(r,200,204);err!=nil{return err}
 life:=fmt.Sprintf("<LifecycleConfiguration><Rule><ID>evidence-retention</ID><Status>Enabled</Status><Filter><Prefix>reconciliation/</Prefix></Filter><Expiration><Days>%d</Days></Expiration><NoncurrentVersionExpiration><NoncurrentDays>%d</NoncurrentDays></NoncurrentVersionExpiration><AbortIncompleteMultipartUpload><DaysAfterInitiation>1</DaysAfterInitiation></AbortIncompleteMultipartUpload></Rule></LifecycleConfiguration>",retention,retention)
 lb:=[]byte(life);r,err=s.signed(ctx,http.MethodPut,bucket,"","lifecycle=","application/xml",hexSHA(lb),"",strings.NewReader(life),int64(len(lb)));if err!=nil{return err};return s.check(r,200,204)
}
func (s *s3EvidenceStore) verifyObject(ctx context.Context,bucket,key,digest string,size int64)error{
 emptyHash:="e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
 r,err:=s.signed(ctx,http.MethodHead,bucket,key,"","",emptyHash,"",nil,0);if err!=nil{return err}
 defer r.Body.Close()
 if r.StatusCode!=200{return fmt.Errorf("S3 verification HEAD returned %s",r.Status)}
 if r.ContentLength!=size||!strings.EqualFold(r.Header.Get("X-Amz-Meta-Sha256"),digest){return errors.New("S3 evidence object metadata verification failed")}
 return nil
}
func (s *s3EvidenceStore) Put(ctx context.Context,key,contentType,digest string,size int64,body io.Reader)error{
 raw,err:=hex.DecodeString(digest);if err!=nil||len(raw)!=sha256.Size{return errors.New("invalid evidence digest")}
 hash:=hex.EncodeToString(raw)
 cleanup:=func(cause error)error{_ = s.Delete(context.Background(),key);return cause}
 for _,target:=range []*s3EvidenceStore{s,s.backupStore}{
  r,e:=target.signed(ctx,http.MethodPut,target.bucket,key,"",contentType,hash,hash,body,size);if e!=nil{return cleanup(e)}
  if e=target.check(r,200,201);e!=nil{return cleanup(e)}
  if e=target.verifyObject(ctx,target.bucket,key,hash,size);e!=nil{return cleanup(e)}
  if seeker,ok:=body.(io.Seeker);ok{if _,e=seeker.Seek(0,io.SeekStart);e!=nil{return cleanup(e)}}
 }
 return nil
}
func (s *s3EvidenceStore) Get(ctx context.Context,key,expectedSHA string,expectedSize int64)([]byte,error){
 const emptyHash="e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
 const max=50<<20
 var last error
 for _,target:=range []*s3EvidenceStore{s,s.backupStore}{
  r,err:=target.signed(ctx,http.MethodGet,target.bucket,key,"","",emptyHash,"",nil,0)
  if err!=nil{last=err;continue}
  if r.StatusCode!=200{b,_:=io.ReadAll(io.LimitReader(r.Body,4096));r.Body.Close();last=fmt.Errorf("S3 get %s: %s",r.Status,strings.TrimSpace(string(b)));continue}
  b,err:=io.ReadAll(io.LimitReader(r.Body,max+1));r.Body.Close()
  if err!=nil{last=err;continue}
  if len(b)>max{return nil,errors.New("evidence object exceeds size limit")}
  if int64(len(b))!=expectedSize||!strings.EqualFold(hexSHA(b),expectedSHA){last=errors.New("evidence object integrity mismatch");continue}
  return b,nil
 }
 return nil,fmt.Errorf("primary and backup evidence objects unavailable: %w",last)
}
func (s *s3EvidenceStore) Delete(ctx context.Context,key string)error{
 for _,target:=range []*s3EvidenceStore{s,s.backupStore}{r,err:=target.signed(ctx,http.MethodDelete,target.bucket,key,"","","e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","",nil,0);if err!=nil{return err};if err=target.check(r,200,204,404);err!=nil{return err}}
 return nil
}
func (s *s3EvidenceStore) HealthCheck(ctx context.Context)error{
 payload:=[]byte("gopay-evidence-storage-healthcheck")
 key:=fmt.Sprintf("healthcheck/%d",time.Now().UTC().UnixNano())
 digest:=hexSHA(payload)
 if err:=s.Put(ctx,key,"text/plain",digest,int64(len(payload)),strings.NewReader(string(payload)));err!=nil{return fmt.Errorf("S3 primary/backup write check: %w",err)}
 got,err:=s.Get(ctx,key,digest,int64(len(payload)))
 if err!=nil{_ = s.Delete(context.Background(),key);return fmt.Errorf("S3 primary read check: %w",err)}
 if !strings.EqualFold(hexSHA(got),digest){_ = s.Delete(context.Background(),key);return errors.New("S3 primary healthcheck digest mismatch")}
 const emptyHash="e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
 response,err:=s.backupStore.signed(ctx,http.MethodGet,s.backupStore.bucket,key,"","",emptyHash,"",nil,0)
 if err!=nil{_ = s.Delete(context.Background(),key);return fmt.Errorf("S3 backup restore request: %w",err)}
 if response.StatusCode!=http.StatusOK{response.Body.Close();_ = s.Delete(context.Background(),key);return fmt.Errorf("S3 backup restore returned %s",response.Status)}
 restored,err:=io.ReadAll(io.LimitReader(response.Body,int64(len(payload))+1));response.Body.Close()
 if err!=nil{_ = s.Delete(context.Background(),key);return err}
 if int64(len(restored))!=int64(len(payload))||!strings.EqualFold(hexSHA(restored),digest){_ = s.Delete(context.Background(),key);return errors.New("S3 backup restore integrity mismatch")}
 if err=s.Delete(context.Background(),key);err!=nil{return fmt.Errorf("S3 healthcheck cleanup: %w",err)}
 return nil
}
func ClamAVVersion(ctx context.Context,address string)(string,time.Time,error){
 if address==""{return "",time.Time{},errors.New("ClamAV scanner is required")}
 d:=net.Dialer{Timeout:5*time.Second};conn,err:=d.DialContext(ctx,"tcp",address);if err!=nil{return "",time.Time{},err};defer conn.Close()
 if err=conn.SetDeadline(time.Now().Add(5*time.Second));err!=nil{return "",time.Time{},err}
 if _,err=io.WriteString(conn,"zVERSION\x00");err!=nil{return "",time.Time{},err}
 line,err:=bufio.NewReader(conn).ReadString('\n');if err!=nil{return "",time.Time{},err}
 value:=strings.TrimSpace(line);parts:=strings.SplitN(value,"/",3);if len(parts)!=3{return value,time.Time{},fmt.Errorf("unexpected ClamAV VERSION response: %s",value)}
 updated,err:=time.Parse("Mon Jan _2 15:04:05 2006",strings.TrimSpace(parts[2]));if err!=nil{return value,time.Time{},fmt.Errorf("cannot parse ClamAV database timestamp: %w",err)}
 return value,updated,nil
}
func ClamAVHealth(ctx context.Context,address string,maxAge time.Duration)(string,time.Duration,error){
 version,updated,err:=ClamAVVersion(ctx,address);if err!=nil{return "",0,err}
 age:=time.Since(updated);if age<0{age=0}
 if maxAge>0&&age>maxAge{return version,age,fmt.Errorf("ClamAV signature database is stale: %s",age.Round(time.Minute))}
 if err=scanClamAV(ctx,address,strings.NewReader("GoPay ClamAV health probe"));err!=nil{return version,age,err}
 return version,age,nil
}
func scanClamAV(ctx context.Context,address string,r io.Reader)error{
 if address==""{return errors.New("ClamAV scanner is required")}
 d:=net.Dialer{Timeout:5*time.Second};conn,err:=d.DialContext(ctx,"tcp",address);if err!=nil{return fmt.Errorf("connect ClamAV: %w",err)};defer conn.Close()
 conn.SetDeadline(time.Now().Add(30*time.Second))
 if _,err=io.WriteString(conn,"zINSTREAM\x00");err!=nil{return err}
 buf:=make([]byte,64*1024)
 for{n,e:=r.Read(buf);if n>0{var size [4]byte;size[0]=byte(n>>24);size[1]=byte(n>>16);size[2]=byte(n>>8);size[3]=byte(n);if _,err=conn.Write(size[:]);err!=nil{return err};if _,err=conn.Write(buf[:n]);err!=nil{return err}}
  if e==io.EOF{break};if e!=nil{return e}}
 if _,err=conn.Write([]byte{0,0,0,0});err!=nil{return err}
 result,err:=bufio.NewReader(conn).ReadString('\n');if err!=nil{return err}
 msg:=strings.TrimSpace(result);if !strings.HasSuffix(msg,"OK"){if strings.Contains(msg,"FOUND"){return fmt.Errorf("evidence malware detected: %s",msg)};return fmt.Errorf("ClamAV scan failed: %s",msg)}
 return nil
}

