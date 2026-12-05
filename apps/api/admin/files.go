package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/auth"
)

const maxCatalogBytes = 10 << 20

func (g *Gateway) uploadFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		respond(w, 405, nil, "method not allowed")
		return
	}
	i, e := g.operator(r, "file.upload")
	if e != nil {
		fail(w, e)
		return
	}
	store, storeErr := g.currentEvidenceStore(r.Context())
	if storeErr != nil {
		respond(w, 503, nil, "object storage disabled or unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCatalogBytes+(1<<20))
	if e = r.ParseMultipartForm(1 << 20); e != nil {
		respond(w, 400, nil, "invalid or oversized multipart upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, h, e := r.FormFile("file")
	if e != nil {
		respond(w, 400, nil, "file required")
		return
	}
	defer f.Close()
	name := path.Base(strings.ReplaceAll(h.Filename, "\\", "/"))
	if name == "" || name == "." || name == ".." || len(name) > 255 || strings.ContainsAny(name, "\r\n\x00") {
		respond(w, 400, nil, "invalid filename")
		return
	}
	if h.Size <= 0 || h.Size > maxCatalogBytes {
		respond(w, 413, nil, "file must be 1 byte to 10 MiB")
		return
	}
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, maxCatalogBytes+1))
	if e != nil || n != h.Size || n > maxCatalogBytes {
		respond(w, 400, nil, "invalid file size")
		return
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		respond(w, 500, nil, "cannot rewind file")
		return
	}
	magic := make([]byte, 512)
	read, _ := f.Read(magic)
	mimeType := strings.Split(http.DetectContentType(magic[:read]), ";")[0]
	switch mimeType {
	case "application/pdf", "image/png", "image/jpeg", "text/plain":
	default:
		respond(w, 415, nil, "unsupported file type")
		return
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		respond(w, 500, nil, "cannot rewind file")
		return
	}
	id, e := auth.Random(24)
	if e != nil {
		respond(w, 500, nil, "file allocation failed")
		return
	}
	item := system.CatalogFile{FileID: id, ObjectKey: "files/" + id, Filename: name, MIME: mimeType, Size: uint64(n), SHA: hex.EncodeToString(hash.Sum(nil)), ActorID: i.ID}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	e = store.Put(ctx, item.ObjectKey, item.MIME, item.SHA, n, f)
	cancel()
	if e != nil {
		respond(w, 503, nil, "primary or backup storage failed")
		return
	}
	// A transport timeout may conceal a successful metadata commit. Do not
	// delete the stored object on an ambiguous registration result.
	ctx, cancel = context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	var out map[string]string
	if e = g.Clients["system"].Call(ctx, "file.register", item, &out); e != nil {
		respond(w, 503, map[string]string{"file_id": id}, "file registration not confirmed; check catalog before retrying")
		return
	}
	respond(w, 201, out, "uploaded")
}

func (g *Gateway) downloadFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		respond(w, 405, nil, "method not allowed")
		return
	}
	if _, e := g.operator(r, "file.download"); e != nil {
		fail(w, e)
		return
	}
	store, storeErr := g.currentEvidenceStore(r.Context())
	if storeErr != nil {
		respond(w, 503, nil, "object storage disabled or unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	var f system.CatalogFile
	if e := g.Clients["system"].Call(ctx, "file.get", map[string]string{"file_id": r.URL.Query().Get("file_id")}, &f); e != nil {
		fail(w, e)
		return
	}
	if f.Size == 0 || f.Size > maxCatalogBytes || f.ObjectKey != "files/"+f.FileID {
		respond(w, 409, nil, "invalid catalog metadata")
		return
	}
	data, e := store.Get(ctx, f.ObjectKey, f.SHA, int64(f.Size))
	if e != nil {
		respond(w, 503, nil, "file unavailable")
		return
	}
	if uint64(len(data)) != f.Size || hex.EncodeToString(sha256Bytes(data)) != f.SHA {
		respond(w, 409, nil, "file integrity check failed")
		return
	}
	w.Header().Set("Content-Type", f.MIME)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Filename}))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, f.Filename, time.Time{}, bytes.NewReader(data))
}
