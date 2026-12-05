package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/storageconfig"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type memoryStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (s *memoryStorage) Put(_ context.Context, key, contentType, digest string, size int64, body io.Reader) error {
	data, e := io.ReadAll(body)
	if e != nil {
		return e
	}
	if int64(len(data)) != size || hexSHA(data) != digest {
		return errors.New("invalid data")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = data
	return nil
}

func (s *memoryStorage) Get(_ context.Context, key, digest string, size int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, errors.New("object missing")
	}
	return append([]byte(nil), data...), nil
}

func (s *memoryStorage) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}
func (s *memoryStorage) HealthCheck(context.Context) error { return nil }

func TestFileAndEvidenceUploadsWithoutScanner(t *testing.T) {
	key := bytes.Repeat([]byte{9}, 32)
	start := func(h rpcwire.Handler) rpcwire.Client {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		server := rpcwire.NewServer(key, h)
		go server.Serve(l)
		t.Cleanup(func() { server.Stop(); l.Close() })
		c, e := rpcwire.Dial(l.Addr().String(), key)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Conn.Close() })
		return c
	}
	var mu sync.Mutex
	var item system.CatalogFile
	var evidence map[string]any
	sys := start(func(_ context.Context, c rpcwire.Command) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch c.Action {
		case "authorize":
			var q struct {
				Token string `json:"token"`
			}
			if e := rpcwire.Decode(c.Body, &q); e != nil {
				return nil, e
			}
			if q.Token == "reader" {
				return system.Identity{ID: 2, Permissions: []string{"system:file:read", "ledger:reconcile:read"}}, nil
			}
			if q.Token == "writer" {
				return system.Identity{ID: 1, Root: true}, nil
			}
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		case "file.register":
			if e := rpcwire.Decode(c.Body, &item); e != nil {
				return nil, e
			}
			return map[string]string{"file_id": item.FileID}, nil
		case "file.get":
			return item, nil
		default:
			return nil, status.Error(codes.Unimplemented, "unexpected system action")
		}
	})
	ledger := start(func(_ context.Context, c rpcwire.Command) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		switch c.Action {
		case "ledger.reconcile.case.add-evidence":
			if e := json.Unmarshal(c.Body, &evidence); e != nil {
				return nil, e
			}
			if _, ok := evidence["scan_status"]; ok {
				return nil, status.Error(codes.InvalidArgument, "unexpected scan state")
			}
			evidence["id"] = uint64(42)
			return map[string]string{"case_no": "CASE1"}, nil
		case "ledger.reconcile.case.evidence":
			return []map[string]any{evidence}, nil
		default:
			return nil, status.Error(codes.Unimplemented, "unexpected ledger action")
		}
	})
	var enabled atomic.Bool
	store := &memoryStorage{objects: map[string][]byte{}}
	m := &StorageManager{load: func(context.Context) (storageconfig.Settings, error) {
		return storageconfig.Settings{Enabled: enabled.Load()}, nil
	}, build: func(context.Context, storageconfig.Settings) (StorageClient, error) { return store, nil }}
	g := &Gateway{Clients: map[string]rpcwire.Client{"system": sys, "ledger": ledger}, Storage: m}
	upload := func(action, token, content string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		if action == "ledger.reconcile.case.upload" {
			_ = w.WriteField("case_no", "CASE1")
			_ = w.WriteField("expected_version", "1")
		}
		p, e := w.CreateFormFile("file", "proof.pdf")
		if e != nil {
			t.Fatal(e)
		}
		_, _ = io.WriteString(p, content)
		if e = w.Close(); e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest(http.MethodPost, "/admin/v1/"+action, &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		g.ServeHTTP(resp, r)
		return resp
	}
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer reader")
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		return w
	}
	content := "%PDF-1.4\nlocal example\n"
	if r := upload("file.upload", "writer", content); r.Code != 503 {
		t.Fatalf("disabled upload: %d", r.Code)
	}
	enabled.Store(true)
	if r := upload("file.upload", "reader", content); r.Code != 403 {
		t.Fatalf("unauthorized upload: %d", r.Code)
	}
	if r := upload("file.upload", "writer", "<html>unsupported</html>"); r.Code != 415 {
		t.Fatalf("active content accepted: %d", r.Code)
	}
	if r := upload("file.upload", "writer", ""); r.Code != 413 {
		t.Fatalf("empty file accepted: %d", r.Code)
	}
	if r := upload("file.upload", "writer", content); r.Code != 201 {
		t.Fatalf("file upload: %d %s", r.Code, r.Body.String())
	}
	mu.Lock()
	fileID, objectKey := item.FileID, item.ObjectKey
	mu.Unlock()
	if r := get("/admin/v1/file.download?file_id=" + fileID); r.Code != 200 || r.Body.String() != content || r.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("catalog download failed", r.Code)
	}
	store.mu.Lock()
	store.objects[objectKey] = []byte("corrupt")
	store.mu.Unlock()
	if r := get("/admin/v1/file.download?file_id=" + fileID); r.Code != 409 {
		t.Fatal("corrupt file was not rejected", r.Code)
	}
	if r := upload("ledger.reconcile.case.upload", "writer", content); r.Code != 201 {
		t.Fatalf("evidence upload: %d %s", r.Code, r.Body.String())
	}
	if r := get("/admin/v1/ledger.reconcile.case.download?case_no=CASE1&id=42"); r.Code != 200 || r.Body.String() != content || r.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatal("evidence download failed", r.Code)
	}
	enabled.Store(false)
	if r := get("/admin/v1/ledger.reconcile.case.download?case_no=CASE1&id=42"); r.Code != 503 {
		t.Fatal("disabled storage still allowed downloads", r.Code)
	}
}
