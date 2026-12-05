package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var evidenceCaseNo = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

const maxEvidenceBytes = 50 << 20

func (g *Gateway) operator(r *http.Request, permission string) (system.Identity, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" || len(token) > 4096 {
		return system.Identity{}, status.Error(codes.Unauthenticated, "authentication required")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var identity system.Identity
	if err := g.Clients["system"].Call(ctx, "authorize", map[string]string{"token": token}, &identity); err != nil {
		return system.Identity{}, err
	}
	if !permitted(identity, routes[permission]) {
		return system.Identity{}, status.Error(codes.PermissionDenied, "permission denied")
	}
	return identity, nil
}

func operatorPayload(i system.Identity) map[string]any {
	perms := []string{"ledger.reconcile.case.read", "ledger.adjustment.read"}
	if i.Root {
		perms = append(perms, "ledger.reconcile.case.admin", "ledger.adjustment.admin")
	} else {
		for _, p := range i.Permissions {
			switch p {
			case "ledger:reconcile:create":
				perms = append(perms, "ledger.reconcile.case.create")
			case "ledger:reconcile:manage":
				perms = append(perms, "ledger.reconcile.case.manage")
			case "ledger:reconcile:approve":
				perms = append(perms, "ledger.reconcile.case.approve")
			case "ledger:reconcile:evidence":
				perms = append(perms, "ledger.reconcile.case.evidence")
			case "ledger:adjustment:read":
				perms = append(perms, "ledger.adjustment.read")
			case "ledger:adjustment:create":
				perms = append(perms, "ledger.adjustment.create")
			case "ledger:adjustment:approve":
				perms = append(perms, "ledger.adjustment.approve")
			case "ledger:adjustment:post":
				perms = append(perms, "ledger.adjustment.post")
			}
		}
	}
	return map[string]any{"actor_id": fmt.Sprintf("admin_%d", i.ID), "permissions": perms}
}

func (g *Gateway) uploadEvidence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respond(w, 405, nil, "method not allowed")
		return
	}
	identity, err := g.operator(r, "ledger.reconcile.case.add-evidence")
	if err != nil {
		fail(w, err)
		return
	}
	store, storeErr := g.currentEvidenceStore(r.Context())
	if storeErr != nil {
		respond(w, 503, nil, "object storage disabled or unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEvidenceBytes+(1<<20))
	if err = r.ParseMultipartForm(1 << 20); err != nil {
		respond(w, 400, nil, "invalid or oversized multipart upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	caseNo := r.FormValue("case_no")
	version, err := strconv.ParseUint(r.FormValue("expected_version"), 10, 64)
	if !evidenceCaseNo.MatchString(caseNo) || err != nil || version == 0 {
		respond(w, 400, nil, "case number and expected version required")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respond(w, 400, nil, "evidence file required")
		return
	}
	defer file.Close()
	filename := filepath.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	if filename == "" || filename == "." || filename == ".." || filename == string(filepath.Separator) || len(filename) > 255 || strings.ContainsAny(filename, "\r\n\x00") {
		respond(w, 400, nil, "invalid filename")
		return
	}
	if header.Size <= 0 || header.Size > maxEvidenceBytes {
		respond(w, 413, nil, "evidence file must be between 1 byte and 50 MiB")
		return
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(file, maxEvidenceBytes+1))
	if err != nil || n <= 0 || n > maxEvidenceBytes || n != header.Size {
		respond(w, 400, nil, "evidence upload size mismatch")
		return
	}
	sha := hex.EncodeToString(digest.Sum(nil))
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		respond(w, 500, nil, "unable to rewind evidence")
		return
	}
	var magic [512]byte
	readN, _ := file.Read(magic[:])
	detected := http.DetectContentType(magic[:readN])
	allowed := map[string]bool{"application/pdf": true, "image/png": true, "image/jpeg": true, "text/plain; charset=utf-8": true, "text/csv; charset=utf-8": true}
	if !allowed[detected] {
		respond(w, 415, nil, "unsupported evidence content type")
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		respond(w, 500, nil, "unable to rewind evidence")
		return
	}
	random, err := auth.Random(24)
	if err != nil {
		respond(w, 500, nil, "unable to allocate evidence key")
		return
	}
	objectKey := filepath.ToSlash(filepath.Join("reconciliation", caseNo, random))
	mimeType := strings.Split(detected, ";")[0]
	storeCtx, storeCancel := context.WithTimeout(r.Context(), 90*time.Second)
	err = store.Put(storeCtx, objectKey, mimeType, sha, n, file)
	storeCancel()
	if err != nil {
		respond(w, 503, nil, "evidence object storage or backup replication failed")
		return
	}
	payload := operatorPayload(identity)
	payload["case_no"] = caseNo
	payload["expected_version"] = version
	payload["request_key"] = "upload_" + random
	payload["object_key"] = objectKey
	payload["filename"] = filename
	payload["mime_type"] = mimeType
	payload["byte_size"] = n
	payload["sha256"] = sha
	body, _ := json.Marshal(payload)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	var out json.RawMessage
	if err = g.Clients["ledger"].Call(ctx, "ledger.reconcile.case.add-evidence", json.RawMessage(body), &out); err != nil {
		respond(w, 503, nil, "evidence registration not confirmed; check case before retrying")
		return
	}
	respond(w, 201, out, "uploaded")
}

func (g *Gateway) downloadEvidence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respond(w, 405, nil, "method not allowed")
		return
	}
	identity, err := g.operator(r, "ledger.reconcile.case.download")
	if err != nil {
		fail(w, err)
		return
	}
	store, storeErr := g.currentEvidenceStore(r.Context())
	if storeErr != nil {
		respond(w, 503, nil, "object storage disabled or unavailable")
		return
	}
	caseNo := r.URL.Query().Get("case_no")
	id, err := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
	if !evidenceCaseNo.MatchString(caseNo) || err != nil || id == 0 {
		respond(w, 400, nil, "case number and evidence id required")
		return
	}
	payload := operatorPayload(identity)
	payload["case_no"] = caseNo
	body, _ := json.Marshal(payload)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var out []struct {
		ID        uint64 `json:"id"`
		ObjectKey string `json:"object_key"`
		Filename  string `json:"filename"`
		MIME      string `json:"mime_type"`
		Size      uint64 `json:"byte_size"`
		SHA256    string `json:"sha256"`
	}
	if err = g.Clients["ledger"].Call(ctx, "ledger.reconcile.case.evidence", json.RawMessage(body), &out); err != nil {
		fail(w, err)
		return
	}
	var item *struct {
		ID        uint64 `json:"id"`
		ObjectKey string `json:"object_key"`
		Filename  string `json:"filename"`
		MIME      string `json:"mime_type"`
		Size      uint64 `json:"byte_size"`
		SHA256    string `json:"sha256"`
	}
	for i := range out {
		if out[i].ID == id {
			item = &out[i]
			break
		}
	}
	if item == nil {
		respond(w, 404, nil, "evidence not found")
		return
	}
	data, err := store.Get(ctx, item.ObjectKey, item.SHA256, int64(item.Size))
	if err != nil {
		respond(w, 503, nil, "evidence object unavailable")
		return
	}
	if uint64(len(data)) != item.Size || hex.EncodeToString(sha256Bytes(data)) != strings.ToLower(item.SHA256) {
		respond(w, 409, nil, "evidence integrity check failed")
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": item.Filename})
	w.Header().Set("Content-Type", item.MIME)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, item.Filename, time.Time{}, bytes.NewReader(data))
}
func sha256Bytes(data []byte) []byte { sum := sha256.Sum256(data); return sum[:] }
