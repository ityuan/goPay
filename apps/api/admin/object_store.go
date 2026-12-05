package admin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/storageconfig"
)

type EvidenceObjectStore interface {
	Put(context.Context, string, string, string, int64, io.Reader) error
	Get(context.Context, string, string, int64) ([]byte, error)
	Delete(context.Context, string) error
}
type s3EvidenceStore struct {
	endpoint                       *url.URL
	region, bucket, access, secret string
	encryption, kmsKeyID           string
	backupStore                    *s3EvidenceStore
	client                         *http.Client
}

// Build from the complete runtime snapshot; environment variables are not a
// fallback for credentials. A preview test never changes bucket policies.
func newS3EvidenceStore(ctx context.Context, cfg storageconfig.Settings, allowed string, initialize bool) (*s3EvidenceStore, error) {
	if !cfg.Enabled {
		return nil, ErrStorageDisabled
	}
	if err := cfg.Validate(allowed); err != nil {
		return nil, err
	}
	cfg = cfg.Effective()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Timeout: 90 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	build := func(t storageconfig.Target) (*s3EvidenceStore, error) {
		origin, err := storageconfig.Origin(t.Endpoint)
		if err != nil {
			return nil, err
		}
		endpoint, err := url.Parse(origin)
		if err != nil {
			return nil, err
		}
		return &s3EvidenceStore{endpoint: endpoint, region: t.Region, bucket: t.Bucket, access: t.AccessKey, secret: t.SecretKey, encryption: t.Encryption, kmsKeyID: t.KMSKeyID, client: client}, nil
	}
	s, err := build(cfg.Primary)
	if err != nil {
		return nil, err
	}
	s.backupStore, err = build(cfg.Backup)
	if err != nil {
		return nil, err
	}
	if initialize {
		if err = s.ensureBucket(ctx, s.bucket, cfg.RetentionDays); err != nil {
			client.CloseIdleConnections()
			return nil, errors.New("configure primary storage bucket failed")
		}
		if err = s.backupStore.ensureBucket(ctx, s.backupStore.bucket, cfg.RetentionDays); err != nil {
			client.CloseIdleConnections()
			return nil, errors.New("configure backup storage bucket failed")
		}
	}
	return s, nil
}

func hmacSHA(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
func hexSHA(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func (s *s3EvidenceStore) signed(ctx context.Context, method, bucket, key, query, contentType, payloadHash, metaHash string, body io.Reader, size int64) (*http.Response, error) {
	u := *s.endpoint
	path := strings.TrimRight(u.Path, "/") + "/" + bucket
	if key != "" {
		path += "/" + key
	}
	u.Path = path
	u.RawPath = ""
	u.RawQuery = query
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if metaHash != "" {
		req.Header.Set("X-Amz-Meta-Sha256", metaHash)
	}
	host := req.URL.Host
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := "host:" + host + "\n" + "x-amz-content-sha256:" + payloadHash + "\n" + "x-amz-date:" + amzDate + "\n"
	if contentType != "" {
		signedHeaders = "content-type;" + signedHeaders
		canonicalHeaders = "content-type:" + contentType + "\n" + canonicalHeaders
	}
	if metaHash != "" {
		signedHeaders += ";x-amz-meta-sha256"
		canonicalHeaders += "x-amz-meta-sha256:" + metaHash + "\n"
	}
	if method == http.MethodPut && key != "" && s.encryption != "" {
		req.Header.Set("X-Amz-Server-Side-Encryption", s.encryption)
		signedHeaders += ";x-amz-server-side-encryption"
		canonicalHeaders += "x-amz-server-side-encryption:" + s.encryption + "\n"
		if s.encryption == "aws:kms" {
			req.Header.Set("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id", s.kmsKeyID)
			signedHeaders += ";x-amz-server-side-encryption-aws-kms-key-id"
			canonicalHeaders += "x-amz-server-side-encryption-aws-kms-key-id:" + s.kmsKeyID + "\n"
		}
	}
	canonicalQuery := req.URL.Query().Encode()
	canonical := method + "\n" + req.URL.EscapedPath() + "\n" + canonicalQuery + "\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash
	scope := date + "/" + s.region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hexSHA([]byte(canonical))
	kDate := hmacSHA([]byte("AWS4"+s.secret), date)
	kRegion := hmacSHA(kDate, s.region)
	kService := hmacSHA(kRegion, "s3")
	kSigning := hmacSHA(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSHA(kSigning, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.access+"/"+scope+", SignedHeaders="+signedHeaders+", Signature="+sig)
	return s.client.Do(req)
}

func (s *s3EvidenceStore) check(resp *http.Response, allowed ...int) error {
	defer resp.Body.Close()
	for _, v := range allowed {
		if resp.StatusCode == v {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return nil
		}
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return fmt.Errorf("S3 returned %s: %s", resp.Status, strings.TrimSpace(string(b)))
}

type lifecycleRuleRaw struct {
	Inner string `xml:",innerxml"`
}
type lifecycleOtherRaw struct {
	XMLName xml.Name
	Inner   string     `xml:",innerxml"`
	Attrs   []xml.Attr `xml:",any,attr"`
}
type lifecycleConfigRaw struct {
	XMLName xml.Name
	Rules   []lifecycleRuleRaw  `xml:"Rule"`
	Other   []lifecycleOtherRaw `xml:",any"`
}

func lifecycleRuleDetails(inner string) (id, prefix string, err error) {
	var rule struct {
		ID     string `xml:"ID"`
		Prefix string `xml:"Prefix"`
		Filter struct {
			Prefix string `xml:"Prefix"`
			And    struct {
				Prefix string `xml:"Prefix"`
			} `xml:"And"`
		} `xml:"Filter"`
	}
	if err = xml.Unmarshal([]byte("<Rule>"+inner+"</Rule>"), &rule); err != nil {
		return
	}
	id = rule.ID
	prefix = rule.Filter.Prefix
	if prefix == "" {
		prefix = rule.Filter.And.Prefix
	}
	if prefix == "" {
		prefix = rule.Prefix
	}
	return
}

func lifecyclePrefixesOverlap(existing, managed string) bool {
	return existing == "" || strings.HasPrefix(existing, managed) || strings.HasPrefix(managed, existing)
}

// Merge GoPay's lifecycle rules with the existing bucket configuration. S3's
// PutBucketLifecycleConfiguration replaces the entire document, so sending
// only our rules would silently remove unrelated operator-managed policies.
func (s *s3EvidenceStore) lifecycleConfiguration(ctx context.Context, bucket string, retention int) ([]byte, error) {
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	resp, err := s.signed(ctx, http.MethodGet, bucket, "", "lifecycle=", "", emptyHash, "", nil, 0)
	if err != nil {
		return nil, err
	}
	existing := lifecycleConfigRaw{}
	switch resp.StatusCode {
	case http.StatusOK:
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(raw) > 2<<20 {
			return nil, errors.New("existing S3 lifecycle configuration is too large")
		}
		if err = xml.Unmarshal(raw, &existing); err != nil {
			return nil, fmt.Errorf("parse existing S3 lifecycle configuration: %w", err)
		}
		if existing.XMLName.Local != "LifecycleConfiguration" {
			return nil, errors.New("invalid existing S3 lifecycle configuration")
		}
	case http.StatusNotFound:
		resp.Body.Close()
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, fmt.Errorf("read existing S3 lifecycle configuration: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var out strings.Builder
	out.WriteString(`<LifecycleConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	for _, rule := range existing.Rules {
		id, prefix, parseErr := lifecycleRuleDetails(rule.Inner)
		if parseErr != nil {
			return nil, fmt.Errorf("parse existing S3 lifecycle rule: %w", parseErr)
		}
		switch id {
		case "evidence-retention", "healthcheck-retention", "healthcheck-expired-delete-markers":
			continue
		}
		// Tag filters are not an exemption: an operator can tag an evidence object
		// later, so any rule with an empty or overlapping prefix must fail closed.
		if lifecyclePrefixesOverlap(prefix, "reconciliation/") || lifecyclePrefixesOverlap(prefix, "healthcheck/") {
			return nil, fmt.Errorf("existing S3 lifecycle rule %q overlaps GoPay-managed object prefixes", id)
		}
		out.WriteString("<Rule>")
		out.WriteString(rule.Inner)
		out.WriteString("</Rule>")
	}
	fmt.Fprintf(&out, "<Rule><ID>evidence-retention</ID><Status>Enabled</Status><Filter><Prefix>reconciliation/</Prefix></Filter><Expiration><Days>%d</Days></Expiration><NoncurrentVersionExpiration><NoncurrentDays>%d</NoncurrentDays></NoncurrentVersionExpiration></Rule>", retention, retention)
	out.WriteString("<Rule><ID>healthcheck-retention</ID><Status>Enabled</Status><Filter><Prefix>healthcheck/</Prefix></Filter><Expiration><Days>1</Days></Expiration><NoncurrentVersionExpiration><NoncurrentDays>1</NoncurrentDays></NoncurrentVersionExpiration><AbortIncompleteMultipartUpload><DaysAfterInitiation>1</DaysAfterInitiation></AbortIncompleteMultipartUpload></Rule>")
	out.WriteString("<Rule><ID>healthcheck-expired-delete-markers</ID><Status>Enabled</Status><Filter><Prefix>healthcheck/</Prefix></Filter><Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration></Rule>")
	// Preserve top-level S3 lifecycle extensions as well (for example
	// TransitionDefaultMinimumObjectSize), rather than silently dropping them.
	for _, element := range existing.Other {
		var raw bytes.Buffer
		encoder := xml.NewEncoder(&raw)
		start := xml.StartElement{Name: element.XMLName, Attr: element.Attrs}
		if err := encoder.EncodeToken(start); err != nil {
			return nil, err
		}
		if err := encoder.Flush(); err != nil {
			return nil, err
		}
		raw.WriteString(element.Inner)
		if err := encoder.EncodeToken(start.End()); err != nil {
			return nil, err
		}
		if err := encoder.Flush(); err != nil {
			return nil, err
		}
		out.Write(raw.Bytes())
	}
	out.WriteString("</LifecycleConfiguration>")
	return []byte(out.String()), nil
}

func (s *s3EvidenceStore) ensureBucket(ctx context.Context, bucket string, retention int) error {
	empty := sha256.Sum256(nil)
	hash := hex.EncodeToString(empty[:])
	// Prefer pre-provisioned buckets so the runtime application role does not
	// need the account-wide s3:CreateBucket permission. Create only on 404.
	r, err := s.signed(ctx, http.MethodHead, bucket, "", "", "", hash, "", nil, 0)
	if err != nil {
		return err
	}
	if r.StatusCode == http.StatusNotFound {
		r.Body.Close()
		var createBody []byte
		contentType := ""
		if s.region != "us-east-1" {
			createBody = []byte("<CreateBucketConfiguration xmlns=\"http://s3.amazonaws.com/doc/2006-03-01/\"><LocationConstraint>" + s.region + "</LocationConstraint></CreateBucketConfiguration>")
			contentType = "application/xml"
		}
		createHash := hexSHA(createBody)
		r, err = s.signed(ctx, http.MethodPut, bucket, "", "", contentType, createHash, "", strings.NewReader(string(createBody)), int64(len(createBody)))
		if err != nil {
			return err
		}
		if err = s.check(r, 200, 201, 204, 409); err != nil {
			return err
		}
		r, err = s.signed(ctx, http.MethodHead, bucket, "", "", "", hash, "", nil, 0)
		if err != nil {
			return err
		}
	}
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("S3 bucket access check returned %s", r.Status)
	}
	r.Body.Close()
	versionXML := []byte("<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>")
	vh := hexSHA(versionXML)
	r, err = s.signed(ctx, http.MethodPut, bucket, "", "versioning=", "application/xml", vh, "", strings.NewReader(string(versionXML)), int64(len(versionXML)))
	if err != nil {
		return err
	}
	if err = s.check(r, 200, 204); err != nil {
		return err
	}
	lb, err := s.lifecycleConfiguration(ctx, bucket, retention)
	if err != nil {
		return err
	}
	r, err = s.signed(ctx, http.MethodPut, bucket, "", "lifecycle=", "application/xml", hexSHA(lb), "", strings.NewReader(string(lb)), int64(len(lb)))
	if err != nil {
		return err
	}
	return s.check(r, 200, 204)
}

func (s *s3EvidenceStore) verifyObject(ctx context.Context, bucket, key, digest string, size int64) error {
	emptyHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	r, err := s.signed(ctx, http.MethodHead, bucket, key, "", "", emptyHash, "", nil, 0)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("S3 verification HEAD returned %s", r.Status)
	}
	if r.ContentLength != size || !strings.EqualFold(r.Header.Get("X-Amz-Meta-Sha256"), digest) {
		return errors.New("S3 evidence object metadata verification failed")
	}
	return nil
}

func (s *s3EvidenceStore) Put(ctx context.Context, key, contentType, digest string, size int64, body io.Reader) error {
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != sha256.Size {
		return errors.New("invalid evidence digest")
	}
	hash := hex.EncodeToString(raw)
	cleanup := func(cause error) error {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Delete(cleanupCtx, key)
		return cause
	}
	for _, target := range []*s3EvidenceStore{s, s.backupStore} {
		r, e := target.signed(ctx, http.MethodPut, target.bucket, key, "", contentType, hash, hash, body, size)
		if e != nil {
			return cleanup(e)
		}
		if e = target.check(r, 200, 201); e != nil {
			return cleanup(e)
		}
		if e = target.verifyObject(ctx, target.bucket, key, hash, size); e != nil {
			return cleanup(e)
		}
		if seeker, ok := body.(io.Seeker); ok {
			if _, e = seeker.Seek(0, io.SeekStart); e != nil {
				return cleanup(e)
			}
		}
	}
	return nil
}

func (s *s3EvidenceStore) Get(ctx context.Context, key, expectedSHA string, expectedSize int64) ([]byte, error) {
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	const max = 50 << 20
	var last error
	for _, target := range []*s3EvidenceStore{s, s.backupStore} {
		r, err := target.signed(ctx, http.MethodGet, target.bucket, key, "", "", emptyHash, "", nil, 0)
		if err != nil {
			last = err
			continue
		}
		if r.StatusCode != 200 {
			b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			r.Body.Close()
			last = fmt.Errorf("S3 get %s: %s", r.Status, strings.TrimSpace(string(b)))
			continue
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
		r.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if len(b) > max {
			return nil, errors.New("evidence object exceeds size limit")
		}
		if int64(len(b)) != expectedSize || !strings.EqualFold(hexSHA(b), expectedSHA) {
			last = errors.New("evidence object integrity mismatch")
			continue
		}
		return b, nil
	}
	return nil, fmt.Errorf("primary and backup evidence objects unavailable: %w", last)
}

func (s *s3EvidenceStore) Delete(ctx context.Context, key string) error {
	for _, target := range []*s3EvidenceStore{s, s.backupStore} {
		r, err := target.signed(ctx, http.MethodDelete, target.bucket, key, "", "", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", "", nil, 0)
		if err != nil {
			return err
		}
		if err = target.check(r, 200, 204, 404); err != nil {
			return err
		}
	}
	return nil
}

func (s *s3EvidenceStore) HealthCheck(ctx context.Context) error {
	payload := []byte("gopay-evidence-storage-healthcheck")
	key := fmt.Sprintf("healthcheck/%d", time.Now().UTC().UnixNano())
	digest := hexSHA(payload)
	if err := s.Put(ctx, key, "text/plain", digest, int64(len(payload)), strings.NewReader(string(payload))); err != nil {
		return errors.New("primary/backup storage write check failed")
	}
	cleaned := false
	defer func() {
		if !cleaned {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.Delete(cleanup, key)
		}
	}()
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	for i, target := range []*s3EvidenceStore{s, s.backupStore} {
		resp, err := target.signed(ctx, http.MethodGet, target.bucket, key, "", "", emptyHash, "", nil, 0)
		if err != nil {
			return fmt.Errorf("storage target %d read check failed", i+1)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(payload))+1))
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || int64(len(data)) != int64(len(payload)) || !strings.EqualFold(hexSHA(data), digest) {
			return fmt.Errorf("storage target %d integrity/read check failed", i+1)
		}
	}
	if err := s.Delete(ctx, key); err != nil {
		return errors.New("storage healthcheck cleanup failed")
	}
	cleaned = true
	return nil
}
