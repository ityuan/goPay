package storageconfig

import "testing"

func testSettings() Settings {
	p := Target{Endpoint: DefaultAllowed, Bucket: "gopay-primary", Region: "us-east-1", AccessKey: "access-key", SecretKey: "secret-value", Encryption: "AES256"}
	b := p
	b.Bucket = "gopay-backup"
	b.AccessKey = ""
	b.SecretKey = ""
	return Settings{Enabled: true, Primary: p, Backup: b, InheritCredentials: true, RetentionDays: 2555, MonitorIntervalSeconds: 300}
}

func TestStorageOriginPolicy(t *testing.T) {
	for _, raw := range []string{"http://169.254.169.254", "https://169.254.169.254", "http://127.0.0.1:9000/path", "http://user:pass@127.0.0.1:9000", "http://127.0.0.1:9000?x=1", "http://127.0.0.1:9000/#x", "http://127.0.0.1:9001", "https://unlisted.example.com", "http://localhost:9000", "file:///etc/passwd", "http://127.0.0.1:65536"} {
		if Allowed(raw, "") {
			t.Errorf("unapproved origin accepted: %s", raw)
		}
	}
	if !Allowed(DefaultAllowed+"/", "") {
		t.Fatal("default origin rejected")
	}
	if !Allowed("https://storage.example.com:443", "https://storage.example.com") {
		t.Fatal("allowlisted TLS origin rejected")
	}
	if !Allowed("http://127.0.0.1:19000", DefaultAllowed+",http://127.0.0.1:19000") {
		t.Fatal("explicit local origin rejected")
	}
}

func TestStorageSettingsValidation(t *testing.T) {
	base := testSettings()
	if e := base.Validate(""); e != nil {
		t.Fatal(e)
	}
	if base.Effective().Backup.SecretKey != base.Primary.SecretKey {
		t.Fatal("explicit credential inheritance failed")
	}
	cases := []func(*Settings){
		func(s *Settings) { s.Backup.Bucket = s.Primary.Bucket },
		func(s *Settings) { s.Primary.Bucket = "../escape" },
		func(s *Settings) { s.Primary.Endpoint = "http://127.0.0.1:8080" },
		func(s *Settings) { s.Primary.AccessKey = "" },
		func(s *Settings) { s.InheritCredentials = false },
		func(s *Settings) { s.Backup.Encryption = "aws:kms" },
		func(s *Settings) { s.RetentionDays = 364 },
		func(s *Settings) { s.MonitorIntervalSeconds = 29 },
		func(s *Settings) { s.Primary.SecretKey = "abc" },
	}
	for i, change := range cases {
		s := base
		change(&s)
		if s.Validate("") == nil {
			t.Errorf("invalid settings accepted: %d", i)
		}
	}
	off := base
	off.Enabled = false
	off.Primary.AccessKey = ""
	off.Primary.SecretKey = ""
	if e := off.Validate(""); e != nil {
		t.Fatal("unconfigured disabled storage rejected", e)
	}
}
