package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
 "google.golang.org/grpc/codes"
 "google.golang.org/grpc/status"
)

var evidenceCaseNo = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
const maxEvidenceBytes = 50 << 20

func (g *Gateway) operator(r *http.Request, permission string) (system.Identity, error) {
	token,ok:=strings.CutPrefix(r.Header.Get("Authorization"),"Bearer ")
	if !ok||token==""||len(token)>4096{return system.Identity{},status.Error(codes.Unauthenticated,"authentication required")}
	ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
	var identity system.Identity
	if err:=g.Clients["system"].Call(ctx,"authorize",map[string]string{"token":token},&identity);err!=nil{return system.Identity{},err}
	if !permitted(identity,routes[permission]){return system.Identity{},status.Error(codes.PermissionDenied,"permission denied")}
	return identity,nil
}

func operatorPayload(i system.Identity) map[string]any {
	perms:=[]string{"ledger.reconcile.case.read"}
	if i.Root { perms=append(perms,"ledger.reconcile.case.admin") } else {
		for _,p:=range i.Permissions { switch p {
		case "ledger:reconcile:create":perms=append(perms,"ledger.reconcile.case.create")
		case "ledger:reconcile:manage":perms=append(perms,"ledger.reconcile.case.manage")
		case "ledger:reconcile:approve":perms=append(perms,"ledger.reconcile.case.approve")
		case "ledger:reconcile:evidence":perms=append(perms,"ledger.reconcile.case.evidence")
		} }
	}
	return map[string]any{"actor_id":fmt.Sprintf("admin_%d",i.ID),"permissions":perms}
}

func (g *Gateway) evidenceRoot() (string,error) {
	if g.EvidenceRoot=="" { return "",fmt.Errorf("evidence storage is not configured") }
	root,err:=filepath.Abs(g.EvidenceRoot);if err!=nil{return "",err}
	if err=os.MkdirAll(root,0700);err!=nil{return "",err}
	return root,nil
}

func (g *Gateway) uploadEvidence(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodPost { respond(w,405,nil,"method not allowed");return }
	identity,err:=g.operator(r,"ledger.reconcile.case.add-evidence");if err!=nil{fail(w,err);return}
	r.Body=http.MaxBytesReader(w,r.Body,maxEvidenceBytes+(1<<20))
	if err=r.ParseMultipartForm(1<<20);err!=nil{respond(w,400,nil,"invalid multipart upload");return}
	caseNo:=r.FormValue("case_no")
	version,err:=strconv.ParseUint(r.FormValue("expected_version"),10,64)
	if !evidenceCaseNo.MatchString(caseNo)||err!=nil||version==0{respond(w,400,nil,"case number and expected version required");return}
	file,header,err:=r.FormFile("file");if err!=nil{respond(w,400,nil,"evidence file required");return};defer file.Close()
	if header.Size<=0||header.Size>maxEvidenceBytes{respond(w,413,nil,"evidence file must be between 1 byte and 50 MiB");return}
	root,err:=g.evidenceRoot();if err!=nil{respond(w,503,nil,"evidence storage unavailable");return}
	random,err:=auth.Random(24);if err!=nil{respond(w,500,nil,"unable to allocate evidence key");return}
	objectKey:=filepath.ToSlash(filepath.Join("reconciliation",caseNo,random))
	target:=filepath.Join(root,filepath.FromSlash(objectKey))
	dir:=filepath.Dir(target)
	if err=os.MkdirAll(dir,0700);err!=nil{respond(w,500,nil,"unable to create evidence directory");return}
	dst,err:=os.OpenFile(target,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if err!=nil{respond(w,500,nil,"unable to store evidence");return}
	hash:=sha256.New()
	n,copyErr:=io.Copy(io.MultiWriter(dst,hash),io.LimitReader(file,maxEvidenceBytes+1))
	closeErr:=dst.Close()
	if copyErr!=nil||closeErr!=nil||n<=0||n>maxEvidenceBytes||header.Size!=n{_ = os.Remove(target);respond(w,400,nil,"evidence upload size mismatch");return}
	f,err:=os.Open(target);if err!=nil{_ = os.Remove(target);respond(w,500,nil,"unable to verify evidence");return}
	var magic [512]byte
	readN,_:=f.Read(magic[:]);_ = f.Close()
	detected:=http.DetectContentType(magic[:readN])
	allowed:=map[string]bool{"application/pdf":true,"image/png":true,"image/jpeg":true,"text/plain; charset=utf-8":true,"text/csv; charset=utf-8":true}
	if !allowed[detected] { _ = os.Remove(target);respond(w,415,nil,"unsupported evidence content type");return }
	filename:=filepath.Base(header.Filename)
	if len(filename)>255||filename=="."||filename==string(filepath.Separator){_ = os.Remove(target);respond(w,400,nil,"invalid filename");return}
	payload:=operatorPayload(identity)
	payload["case_no"]=caseNo
	payload["expected_version"]=version
	payload["request_key"]="upload_"+random
	payload["object_key"]=objectKey
	payload["filename"]=filename
	payload["mime_type"]=strings.Split(detected,";")[0]
	payload["byte_size"]=n
	payload["sha256"]=hex.EncodeToString(hash.Sum(nil))
	body,_:=json.Marshal(payload)
	ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
	var out json.RawMessage
	if err=g.Clients["ledger"].Call(ctx,"ledger.reconcile.case.add-evidence",body,&out);err!=nil{_ = os.Remove(target);fail(w,err);return}
	respond(w,201,out,"uploaded")
}

func (g *Gateway) downloadEvidence(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodGet { respond(w,405,nil,"method not allowed");return }
	identity,err:=g.operator(r,"ledger.reconcile.case.download");if err!=nil{fail(w,err);return}
	caseNo:=r.URL.Query().Get("case_no")
	id,err:=strconv.ParseUint(r.URL.Query().Get("id"),10,64)
	if !evidenceCaseNo.MatchString(caseNo)||err!=nil||id==0{respond(w,400,nil,"case number and evidence id required");return}
	payload:=operatorPayload(identity);payload["case_no"]=caseNo
	body,_:=json.Marshal(payload)
	ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
	var out []struct{ID uint64 `json:"id"`;ObjectKey string `json:"object_key"`;Filename string `json:"filename"`;MIME string `json:"mime_type"`;Size uint64 `json:"byte_size"`;SHA256 string `json:"sha256"`}
	if err=g.Clients["ledger"].Call(ctx,"ledger.reconcile.case.evidence",body,&out);err!=nil{fail(w,err);return}
	var item *struct{ID uint64 `json:"id"`;ObjectKey string `json:"object_key"`;Filename string `json:"filename"`;MIME string `json:"mime_type"`;Size uint64 `json:"byte_size"`;SHA256 string `json:"sha256"`}
	for i:=range out { if out[i].ID==id { item=&out[i];break } }
	if item==nil{respond(w,404,nil,"evidence not found");return}
	root,err:=g.evidenceRoot();if err!=nil{respond(w,503,nil,"evidence storage unavailable");return}
	if !filepath.IsLocal(filepath.FromSlash(item.ObjectKey)){respond(w,404,nil,"evidence not found");return}
	path:=filepath.Join(root,filepath.FromSlash(item.ObjectKey))
	rel,err:=filepath.Rel(root,path);if err!=nil||strings.HasPrefix(rel,".."){respond(w,404,nil,"evidence not found");return}
	file,err:=os.Open(path);if err!=nil{respond(w,404,nil,"evidence object missing");return};defer file.Close()
	info,err:=file.Stat();if err!=nil||!info.Mode().IsRegular()||info.Size()>maxEvidenceBytes||uint64(info.Size())!=item.Size{respond(w,409,nil,"evidence integrity metadata mismatch");return}
	h:=sha256.New();if _,err=io.Copy(h,file);err!=nil{respond(w,500,nil,"evidence read failed");return}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)),item.SHA256){respond(w,409,nil,"evidence integrity check failed");return}
	if _,err=file.Seek(0,io.SeekStart);err!=nil{respond(w,500,nil,"evidence read failed");return}
	disposition,_:=mime.FormatMediaType("attachment",map[string]string{"filename":item.Filename})
	w.Header().Set("Content-Type",item.MIME);w.Header().Set("Content-Disposition",disposition);w.Header().Set("Cache-Control","no-store");w.Header().Set("X-Content-Type-Options","nosniff")
	http.ServeContent(w,r,item.Filename,info.ModTime(),file)
}
