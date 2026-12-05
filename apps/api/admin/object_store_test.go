package admin

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestS3EvidenceReplicationAndBackupFailover(t *testing.T) {
	data := []byte("private-evidence-object")
	digest := hexSHA(data)
	objects := map[string][]byte{}
	failPrimaryGet := false
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=test-access/") {
			t.Errorf("missing SigV4 authorization")
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		bucket := parts[0]
		key := ""
		if len(parts) > 1 {
			key = strings.Join(parts[1:], "/")
		}
		switch r.Method {
		case http.MethodPut:
			if key == "" {
				w.WriteHeader(200)
				return
			}
			b, e := io.ReadAll(r.Body)
			if e != nil {
				t.Error(e)
			}
			mu.Lock()
			objects[bucket+"/"+key] = b
			mu.Unlock()
			w.WriteHeader(200)
		case http.MethodHead:
			mu.Lock()
			b, ok := objects[bucket+"/"+key]
			mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.Header().Set("X-Amz-Meta-Sha256", digest)
			w.WriteHeader(200)
		case http.MethodGet:
			if bucket == "primary" && failPrimaryGet {
				http.Error(w, "primary unavailable", 503)
				return
			}
			mu.Lock()
			b, ok := objects[bucket+"/"+key]
			mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write(b)
		case http.MethodDelete:
			mu.Lock()
			delete(objects, bucket+"/"+key)
			mu.Unlock()
			w.WriteHeader(204)
		default:
			http.Error(w, "unexpected", 405)
		}
	}))
	defer server.Close()
	s := &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "primary", access: "test-access", secret: "test-secret", client: server.Client()}
	s.backupStore = &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "backup", access: "test-access", secret: "test-secret", client: server.Client()}
	if err := s.Put(context.Background(), "reconciliation/CASE1/object", "application/pdf", digest, int64(len(data)), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if !bytes.Equal(objects["primary/reconciliation/CASE1/object"], data) || !bytes.Equal(objects["backup/reconciliation/CASE1/object"], data) {
		t.Fatal("evidence was not synchronously replicated")
	}
	mu.Unlock()
	failPrimaryGet = true
	got, err := s.Get(context.Background(), "reconciliation/CASE1/object", digest, int64(len(data)))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("backup failover failed", err)
	}
	if err = s.Delete(context.Background(), "reconciliation/CASE1/object"); err != nil {
		t.Fatal(err)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, e := url.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	return u
}

func TestS3PutSignsServerSideEncryptionHeaders(t *testing.T) {
	data := []byte("kms-protected-evidence")
	digest := hexSHA(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/evidence/object") {
			if r.Header.Get("X-Amz-Server-Side-Encryption") != "aws:kms" {
				t.Errorf("missing SSE-KMS header")
			}
			if r.Header.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") != "arn:aws:kms:us-east-1:111122223333:key/test-key" {
				t.Errorf("wrong KMS key header")
			}
			if !strings.Contains(r.Header.Get("Authorization"), "SignedHeaders=") || !strings.Contains(r.Header.Get("Authorization"), "x-amz-server-side-encryption-aws-kms-key-id") {
				t.Errorf("KMS headers were not included in SigV4 signature")
			}
			w.WriteHeader(200)
			return
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("X-Amz-Meta-Sha256", digest)
			w.WriteHeader(200)
			return
		}
		http.Error(w, "unexpected request", 400)
	}))
	defer server.Close()
	s := &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "primary", access: "test-access", secret: "test-secret", encryption: "aws:kms", kmsKeyID: "arn:aws:kms:us-east-1:111122223333:key/test-key", client: server.Client()}
	s.backupStore = &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "backup", access: "test-access", secret: "test-secret", encryption: "aws:kms", kmsKeyID: "arn:aws:kms:us-east-1:111122223333:key/test-key", client: server.Client()}
	if err := s.Put(context.Background(), "evidence/object", "application/pdf", digest, int64(len(data)), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureBucketLifecyclePreservesExistingRules(t *testing.T) {
	var lifecycle string
	createCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && strings.Trim(r.URL.Path, "/") == "primary" {
			w.WriteHeader(200)
			return
		}
		if r.Method == http.MethodGet && r.URL.RawQuery == "lifecycle=" {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><TransitionDefaultMinimumObjectSize>varies_by_storage_class</TransitionDefaultMinimumObjectSize><Rule><ID>operator-backup-expiration</ID><Filter><Prefix>operator-backups/</Prefix></Filter><Status>Enabled</Status><Expiration><Days>30</Days></Expiration><Transition><Days>7</Days><StorageClass>STANDARD_IA</StorageClass></Transition></Rule><Rule><ID>evidence-retention</ID><Status>Enabled</Status><Filter><Prefix>old-prefix/</Prefix></Filter><Expiration><Days>99</Days></Expiration></Rule></LifecycleConfiguration>`)
			return
		}
		if r.Method != http.MethodPut {
			http.Error(w, "unexpected method", 405)
			return
		}
		switch r.URL.RawQuery {
		case "":
			createCalls++
			w.WriteHeader(200)
		case "versioning=":
			w.WriteHeader(200)
		case "lifecycle=":
			body, e := io.ReadAll(r.Body)
			if e != nil {
				t.Error(e)
			}
			lifecycle = string(body)
			w.WriteHeader(200)
		default:
			http.Error(w, "unexpected bucket query", 400)
		}
	}))
	defer server.Close()
	s := &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "primary", access: "test-access", secret: "test-secret", client: server.Client()}
	if err := s.ensureBucket(context.Background(), "primary", 2555); err != nil {
		t.Fatal(err)
	}
	if createCalls != 0 {
		t.Fatalf("pre-provisioned bucket should not require CreateBucket permission, calls=%d", createCalls)
	}
	for _, want := range []string{
		"varies_by_storage_class", "TransitionDefaultMinimumObjectSize", "operator-backup-expiration", "<Prefix>operator-backups/</Prefix>", "<Days>30</Days>",
		"<Transition><Days>7</Days><StorageClass>STANDARD_IA</StorageClass></Transition>",
		"<Prefix>reconciliation/</Prefix>", "<Days>2555</Days>", "<NoncurrentDays>2555</NoncurrentDays>",
		"<Prefix>healthcheck/</Prefix>", "<Days>1</Days>", "<NoncurrentDays>1</NoncurrentDays>",
		"<ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker>",
	} {
		if !strings.Contains(lifecycle, want) {
			t.Errorf("lifecycle policy missing or unrelated rule lost %q: %s", want, lifecycle)
		}
	}
	if strings.Contains(lifecycle, "<ID>evidence-retention</ID><Status>Enabled</Status><Filter><Prefix>old-prefix/</Prefix>") {
		t.Error("stale GoPay rule was not replaced")
	}
}

func TestEnsureBucketCreatesOnlyWhenMissing(t *testing.T) {
	exists := false
	createCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && strings.Trim(r.URL.Path, "/") == "new-bucket" {
			if exists {
				w.WriteHeader(200)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		if r.Method == http.MethodGet && r.URL.RawQuery == "lifecycle=" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut && r.URL.RawQuery == "" {
			createCalls++
			exists = true
			w.WriteHeader(200)
			return
		}
		if r.Method == http.MethodPut && (r.URL.RawQuery == "versioning=" || r.URL.RawQuery == "lifecycle=") {
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(200)
			return
		}
		http.Error(w, "unexpected request", 400)
	}))
	defer server.Close()
	s := &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "new-bucket", access: "test-access", secret: "test-secret", client: server.Client()}
	if err := s.ensureBucket(context.Background(), "new-bucket", 2555); err != nil {
		t.Fatal(err)
	}
	if !exists || createCalls != 1 {
		t.Fatalf("missing bucket must be created once, exists=%v calls=%d", exists, createCalls)
	}
}

func TestEnsureBucketRejectsOverlappingLifecycleRules(t *testing.T) {
	lifecyclePuts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(200)
			return
		}
		if r.Method == http.MethodGet && r.URL.RawQuery == "lifecycle=" {
			io.WriteString(w, `<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Rule><ID>operator-tag-only-expiration</ID><Filter><Tag><Key>retention</Key><Value>short</Value></Tag></Filter><Status>Enabled</Status><Expiration><Days>30</Days></Expiration></Rule></LifecycleConfiguration>`)
			return
		}
		if r.Method == http.MethodPut && r.URL.RawQuery == "versioning=" {
			w.WriteHeader(200)
			return
		}
		if r.Method == http.MethodPut && r.URL.RawQuery == "lifecycle=" {
			lifecyclePuts++
			w.WriteHeader(200)
			return
		}
		http.Error(w, "unexpected request", 400)
	}))
	defer server.Close()
	s := &s3EvidenceStore{endpoint: mustURL(t, server.URL), region: "us-east-1", bucket: "primary", access: "test-access", secret: "test-secret", client: server.Client()}
	if err := s.ensureBucket(context.Background(), "primary", 2555); err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Fatal("global lifecycle rule should be rejected", err)
	}
	if lifecyclePuts != 0 {
		t.Fatal("overlapping policy must not be overwritten")
	}
}
