package system

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	fileIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)
	fileSHA       = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type CatalogFile struct {
	FileID    string    `json:"file_id"`
	ObjectKey string    `json:"object_key,omitempty"`
	Filename  string    `json:"filename"`
	MIME      string    `json:"mime_type"`
	Size      uint64    `json:"byte_size"`
	SHA       string    `json:"sha256"`
	ActorID   uint64    `json:"actor_id"`
	CreatedAt time.Time `json:"created_at"`
}

const catalogColumns = "file_id,object_key,filename,mime_type,byte_size,sha256,actor_id,created_at"

func scanCatalog(r interface{ Scan(...any) error }) (CatalogFile, error) {
	var f CatalogFile
	e := r.Scan(&f.FileID, &f.ObjectKey, &f.Filename, &f.MIME, &f.Size, &f.SHA, &f.ActorID, &f.CreatedAt)
	return f, e
}

func validCatalog(f CatalogFile) bool {
	if !fileIDPattern.MatchString(f.FileID) || f.ObjectKey != "files/"+f.FileID || f.Filename == "" || len(f.Filename) > 255 || strings.ContainsAny(f.Filename, "/\\\r\n\x00") || f.Filename == "." || f.Filename == ".." || f.Size == 0 || f.Size > 10<<20 || !fileSHA.MatchString(f.SHA) || f.ActorID == 0 {
		return false
	}
	switch f.MIME {
	case "application/pdf", "image/png", "image/jpeg", "text/plain":
		return true
	}
	return false
}

func (s Service) fileCatalog(ctx context.Context, action string, raw []byte) (any, error) {
	switch action {
	case "file.list":
		var q struct {
			Filename string `json:"filename"`
			BeforeID string `json:"before_id"`
		}
		if e := rpcwire.Decode(raw, &q); e != nil {
			return nil, e
		}
		if len(q.Filename) > 255 || q.BeforeID != "" && !fileIDPattern.MatchString(q.BeforeID) {
			return nil, rpcwire.Bad("invalid file filter")
		}
		// A stable chronological cursor uses the persisted timestamp and id.
		query := "SELECT " + catalogColumns + " FROM sys_file_catalog WHERE (?='' OR LOCATE(?,filename)>0)"
		args := []any{q.Filename, q.Filename}
		if q.BeforeID != "" {
			query += " AND (created_at,file_id)<(SELECT created_at,file_id FROM sys_file_catalog WHERE file_id=?)"
			args = append(args, q.BeforeID)
		}
		rows, e := s.DB.QueryContext(ctx, query+" ORDER BY created_at DESC,file_id DESC LIMIT 101", args...)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		out := []CatalogFile{}
		for rows.Next() {
			f, e := scanCatalog(rows)
			if e != nil {
				return nil, e
			}
			f.ObjectKey = ""
			out = append(out, f)
		}
		if e = rows.Err(); e != nil {
			return nil, e
		}
		more := len(out) > 100
		if more {
			out = out[:100]
		}
		next := ""
		if more {
			next = out[len(out)-1].FileID
		}
		return map[string]any{"items": out, "next_id": next}, nil
	case "file.get":
		var q struct {
			FileID string `json:"file_id"`
		}
		if e := rpcwire.Decode(raw, &q); e != nil {
			return nil, e
		}
		if !fileIDPattern.MatchString(q.FileID) {
			return nil, rpcwire.Bad("invalid file id")
		}
		f, e := scanCatalog(s.DB.QueryRowContext(ctx, "SELECT "+catalogColumns+" FROM sys_file_catalog WHERE file_id=?", q.FileID))
		if e == sql.ErrNoRows {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return f, e
	case "file.register":
		var f CatalogFile
		if e := rpcwire.Decode(raw, &f); e != nil {
			return nil, e
		}
		if !validCatalog(f) {
			return nil, rpcwire.Bad("invalid file metadata")
		}
		_, e := s.DB.ExecContext(ctx, "INSERT INTO sys_file_catalog(file_id,object_key,filename,mime_type,byte_size,sha256,actor_id) VALUES(?,?,?,?,?,?,?)", f.FileID, f.ObjectKey, f.Filename, f.MIME, f.Size, f.SHA, f.ActorID)
		if e != nil {
			return nil, e
		}
		return map[string]string{"file_id": f.FileID}, nil
	}
	return nil, rpcwire.Bad("unknown file action")
}
