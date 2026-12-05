// Package storageconfig defines the current, atomic object-storage settings.
package storageconfig

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	Key            = "storage.settings"
	DefaultAllowed = "http://127.0.0.1:9000"
	SecretPrefix   = "enc:v1:"
)

type Target struct {
	Endpoint   string `json:"endpoint"`
	Bucket     string `json:"bucket"`
	Region     string `json:"region"`
	AccessKey  string `json:"access_key"`
	SecretKey  string `json:"secret_key"`
	Encryption string `json:"encryption"`
	KMSKeyID   string `json:"kms_key_id"`
}
type Settings struct {
	Enabled                bool   `json:"enabled"`
	Primary                Target `json:"primary"`
	Backup                 Target `json:"backup"`
	InheritCredentials     bool   `json:"inherit_credentials"`
	RetentionDays          int    `json:"retention_days"`
	MonitorIntervalSeconds int    `json:"monitor_interval_seconds"`
}
type View struct {
	Settings                Settings `json:"settings"`
	Revision                uint64   `json:"revision"`
	PrimaryAccessConfigured bool     `json:"primary_access_configured"`
	PrimarySecretConfigured bool     `json:"primary_secret_configured"`
	BackupAccessConfigured  bool     `json:"backup_access_configured"`
	BackupSecretConfigured  bool     `json:"backup_secret_configured"`
}
type SaveRequest struct {
	Settings              Settings `json:"settings"`
	Revision              uint64   `json:"revision"`
	ConfirmLocationChange bool     `json:"confirm_location_change"`
}

var (
	bucketPattern = regexp.MustCompile("^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$")
	regionPattern = regexp.MustCompile("^[a-zA-Z0-9-]{1,64}$")
	accessPattern = regexp.MustCompile("^[A-Za-z0-9_-]{3,128}$")
)

// Exact deployment-controlled origins only. No paths, query, userinfo, redirects
// or arbitrary HTTP hosts. HTTP is allowed solely for literal loopback addresses.
func Origin(raw string) (string, error) {
	if len(raw) > 512 || strings.TrimSpace(raw) != raw {
		return "", errors.New("invalid storage endpoint")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid storage endpoint")
	}
	host := strings.ToLower(u.Hostname())
	if strings.ContainsAny(host, "%\\ \t\r\n") {
		return "", errors.New("invalid storage host")
	}
	ip := net.ParseIP(host)
	if ip != nil && (ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()) {
		return "", errors.New("invalid storage host")
	}
	if u.Scheme == "http" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("HTTP storage endpoint must be literal loopback")
	}
	port := u.Port()
	if port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid storage port")
		}
		port = strconv.Itoa(n)
	}
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

func Allowed(raw, list string) bool {
	origin, e := Origin(raw)
	if e != nil {
		return false
	}
	if strings.TrimSpace(list) == "" {
		list = DefaultAllowed
	}
	for _, entry := range strings.Split(list, ",") {
		v, e := Origin(strings.TrimSpace(entry))
		if e == nil && v == origin {
			return true
		}
	}
	return false
}

func (s Settings) Effective() Settings {
	if s.InheritCredentials {
		s.Backup.AccessKey = s.Primary.AccessKey
		s.Backup.SecretKey = s.Primary.SecretKey
	}
	return s
}

func (s Settings) Validate(allowed string) error {
	if s.RetentionDays < 365 || s.RetentionDays > 36500 {
		return errors.New("retention must be 365..36500 days")
	}
	if s.MonitorIntervalSeconds < 30 || s.MonitorIntervalSeconds > 3600 {
		return errors.New("monitor interval must be 30..3600 seconds")
	}
	if s.Primary.Bucket == s.Backup.Bucket {
		return errors.New("primary and backup buckets must be distinct")
	}
	for _, t := range []Target{s.Primary, s.Backup} {
		if !Allowed(t.Endpoint, allowed) {
			return errors.New("storage endpoint is not in the deployment allowlist")
		}
		if !bucketPattern.MatchString(t.Bucket) || strings.Contains(t.Bucket, "..") || net.ParseIP(t.Bucket) != nil {
			return errors.New("invalid bucket name")
		}
		if !regionPattern.MatchString(t.Region) {
			return errors.New("invalid region")
		}
		if t.Encryption != "AES256" && t.Encryption != "aws:kms" {
			return errors.New("invalid server-side encryption mode")
		}
		if (t.Encryption == "aws:kms" && strings.TrimSpace(t.KMSKeyID) == "") || len(t.KMSKeyID) > 512 || strings.IndexFunc(t.KMSKeyID, unicode.IsControl) >= 0 {
			return errors.New("invalid KMS key ID")
		}
		if t.AccessKey != "" && !accessPattern.MatchString(t.AccessKey) {
			return errors.New("invalid access key")
		}
		if t.SecretKey != "" && (len(t.SecretKey) < 8 || len(t.SecretKey) > 1024 || strings.IndexFunc(t.SecretKey, unicode.IsControl) >= 0) {
			return errors.New("invalid secret key")
		}
	}
	effective := s.Effective()
	if s.Enabled && (effective.Primary.AccessKey == "" || effective.Primary.SecretKey == "" || effective.Backup.AccessKey == "" || effective.Backup.SecretKey == "") {
		return errors.New("primary and backup storage credentials are required")
	}
	return nil
}

func LocationChanged(a, b Settings) bool {
	ap, _ := Origin(a.Primary.Endpoint)
	bp, _ := Origin(b.Primary.Endpoint)
	ab, _ := Origin(a.Backup.Endpoint)
	bb, _ := Origin(b.Backup.Endpoint)
	return ap != bp || ab != bb || a.Primary.Bucket != b.Primary.Bucket || a.Backup.Bucket != b.Backup.Bucket
}
