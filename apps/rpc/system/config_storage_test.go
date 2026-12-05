package system

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/storageconfig"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func sampleStorage() storageconfig.Settings {
	p := storageconfig.Target{Endpoint: storageconfig.DefaultAllowed, Bucket: "gopay-primary", Region: "us-east-1", Encryption: "AES256"}
	b := p
	b.Bucket = "gopay-backup"
	return storageconfig.Settings{Primary: p, Backup: b, InheritCredentials: true, RetentionDays: 2555, MonitorIntervalSeconds: 300}
}

func TestStorageLocationChangeDetectsBackupOnlyCredentials(t *testing.T) {
	cfg := storageconfig.Settings{Backup: storageconfig.Target{SecretKey: "backup-only-secret"}}
	if !hasStorageCredentials(cfg) {
		t.Fatal("backup credentials must protect existing storage location")
	}
}

func TestStorageEncryptionAndMasking(t *testing.T) {
	s := Service{ConfigKey: bytes.Repeat([]byte{7}, 32)}
	initial := sampleStorage()
	q := storageconfig.SaveRequest{Settings: initial, Revision: 1}
	q.Settings.Enabled = true
	q.Settings.Primary.AccessKey = "test-access"
	q.Settings.Primary.SecretKey = "test-secret-value"
	plain, cipher, e := s.prepareStorage(initial, q)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(cipher)
	if bytes.Contains(raw, []byte(q.Settings.Primary.AccessKey)) || bytes.Contains(raw, []byte(q.Settings.Primary.SecretKey)) || !strings.HasPrefix(cipher.Primary.SecretKey, storageconfig.SecretPrefix) {
		t.Fatal("credentials not encrypted")
	}
	decoded, e := s.decryptStorage(cipher)
	if e != nil || decoded != plain {
		t.Fatal("configuration decryption failed", e)
	}
	v := storageView(cipher, 2)
	raw, _ = json.Marshal(v)
	if !v.PrimaryAccessConfigured || !v.PrimarySecretConfigured || bytes.Contains(raw, []byte(storageconfig.SecretPrefix)) || bytes.Contains(raw, []byte(q.Settings.Primary.SecretKey)) {
		t.Fatal("administrative view leaks credentials")
	}
	next := storageconfig.SaveRequest{Settings: v.Settings, Revision: 2}
	next.Settings.RetentionDays = 3000
	_, saved, e := s.prepareStorage(cipher, next)
	if e != nil || saved.Primary.AccessKey != cipher.Primary.AccessKey || saved.Primary.SecretKey != cipher.Primary.SecretKey {
		t.Fatal("blank inputs must preserve ciphertext", e)
	}
	wrong := Service{ConfigKey: bytes.Repeat([]byte{8}, 32)}
	if _, _, e = wrong.prepareStorage(cipher, next); e == nil {
		t.Fatal("wrong key accepted")
	}
	swapped := cipher
	swapped.Primary.AccessKey, swapped.Primary.SecretKey = swapped.Primary.SecretKey, swapped.Primary.AccessKey
	if _, e = s.decryptStorage(swapped); e == nil {
		t.Fatal("AAD did not bind credential field")
	}
}

func TestStorageConfigurationMySQLAndRuntimeACL(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, e := mysql.ParseDSN(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.DBName = ""
	root, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	schema := fmt.Sprintf("gopay_storage_test_%d", time.Now().UnixNano())
	if _, e = root.Exec("CREATE DATABASE " + schema); e != nil {
		t.Fatal(e)
	}
	defer root.Exec("DROP DATABASE " + schema)
	cfg.DBName = schema
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("CREATE TABLE sys_config LIKE mpay_system.sys_config"); e != nil {
		t.Fatal(e)
	}
	initial := sampleStorage()
	raw, _ := json.Marshal(initial)
	if _, e = db.Exec("INSERT INTO sys_config(config_key,group_code,config_value) VALUES(?,?,?)", storageconfig.Key, "storage", string(raw)); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := Service{DB: db, ConfigKey: bytes.Repeat([]byte{3}, 32), StorageAllowed: storageconfig.DefaultAllowed + ",http://127.0.0.1:19000"}
	generalKey := bytes.Repeat([]byte{4}, 32)
	runtimeKey := bytes.Repeat([]byte{5}, 32)
	listen := func(key []byte, h rpcwire.Handler) string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := rpcwire.NewServer(key, h)
		go server.Serve(l)
		t.Cleanup(func() { server.Stop(); l.Close() })
		return l.Addr().String()
	}
	dial := func(addr string, key []byte) rpcwire.Client {
		c, err := rpcwire.Dial(addr, key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Conn.Close() })
		return c
	}
	normal := dial(listen(generalKey, svc.Handle), generalKey)
	addr := listen(runtimeKey, svc.RuntimeHandle)
	runtime := dial(addr, runtimeKey)
	intruder := dial(addr, generalKey)
	var cfgRead storageconfig.Settings
	if e = intruder.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); status.Code(e) != codes.Unauthenticated {
		t.Fatal("shared RPC key accessed credentials", e)
	}
	if e = normal.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); status.Code(e) != codes.Unimplemented {
		t.Fatal("runtime action exposed on ordinary listener", e)
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Enabled {
		t.Fatal("disabled initial settings", e)
	}
	var v storageconfig.View
	if e = normal.Call(ctx, "config.storage.get", struct{}{}, &v); e != nil {
		t.Fatal(e)
	}
	q := storageconfig.SaveRequest{Settings: v.Settings, Revision: v.Revision}
	q.Settings.Enabled = true
	q.Settings.Primary.AccessKey = "test-access"
	q.Settings.Primary.SecretKey = "first-secret-value"
	if e = normal.Call(ctx, "config.storage.save", q, &v); e != nil {
		t.Fatal(e)
	}
	if v.Settings.Primary.SecretKey != "" || !v.PrimarySecretConfigured {
		t.Fatal("save leaked secret")
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Primary.SecretKey != "first-secret-value" || cfgRead.Backup.SecretKey != "first-secret-value" {
		t.Fatal("runtime did not load new settings", e)
	}
	var stored string
	if e = db.QueryRow("SELECT config_value FROM sys_config WHERE config_key=?", storageconfig.Key).Scan(&stored); e != nil || strings.Contains(stored, "first-secret-value") || !strings.Contains(stored, storageconfig.SecretPrefix) {
		t.Fatal("plaintext at rest", e)
	}
	var list []ConfigItem
	if e = normal.Call(ctx, "config.list", struct{}{}, &list); e != nil || len(list) != 0 {
		t.Fatal("generic list exposed storage record", e)
	}
	if e = normal.Call(ctx, "config.storage.save", q, &v); status.Code(e) != codes.Aborted {
		t.Fatal("stale save accepted", e)
	}
	next := storageconfig.SaveRequest{Settings: v.Settings, Revision: v.Revision}
	next.Settings.Primary.SecretKey = "second-secret-value"
	if e = runtime.Call(ctx, "config.runtime.storage-preview", next, &cfgRead); e != nil || cfgRead.Primary.SecretKey != "second-secret-value" {
		t.Fatal("preview failed", e)
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Primary.SecretKey != "first-secret-value" {
		t.Fatal("preview persisted unexpectedly", e)
	}
	if e = normal.Call(ctx, "config.storage.save", next, &v); e != nil {
		t.Fatal(e)
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Primary.SecretKey != "second-secret-value" {
		t.Fatal("updated secret did not take effect", e)
	}
	move := storageconfig.SaveRequest{Settings: v.Settings, Revision: v.Revision, ConfirmLocationChange: true}
	move.Settings.Primary.Endpoint = "http://127.0.0.1:19000"
	if e = normal.Call(ctx, "config.storage.save", move, &v); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("live storage relocation was not rejected", e)
	}
	off := storageconfig.SaveRequest{Settings: v.Settings, Revision: v.Revision}
	off.Settings.Enabled = false
	if e = normal.Call(ctx, "config.storage.save", off, &v); e != nil {
		t.Fatal(e)
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Enabled || cfgRead.Primary.SecretKey != "" {
		t.Fatal("disabled storage returned credentials", e)
	}
	move.Settings = v.Settings
	move.Settings.Primary.Endpoint = "http://127.0.0.1:19000"
	move.Settings.Enabled = true
	move.Revision = v.Revision
	if e = normal.Call(ctx, "config.storage.save", move, &v); e != nil {
		t.Fatal("confirmed relocation failed", e)
	}
	if e = runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfgRead); e != nil || cfgRead.Primary.Endpoint != "http://127.0.0.1:19000" {
		t.Fatal("relocation not effective", e)
	}
}
