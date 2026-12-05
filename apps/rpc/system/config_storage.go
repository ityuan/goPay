package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"github.com/ityuan/goPay/pkg/storageconfig"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s Service) loadStorage(ctx context.Context) (storageconfig.Settings, uint64, error) {
	var cfg storageconfig.Settings
	var raw []byte
	var rev uint64
	err := s.DB.QueryRowContext(ctx, "SELECT config_value,version FROM sys_config WHERE config_key=?", storageconfig.Key).Scan(&raw, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, 0, status.Error(codes.FailedPrecondition, "storage configuration migration required")
	}
	if err != nil {
		return cfg, 0, err
	}
	if err = rpcwire.Decode(raw, &cfg); err != nil {
		return cfg, 0, status.Error(codes.FailedPrecondition, "invalid stored storage configuration")
	}
	return cfg, rev, nil
}

func storageView(cfg storageconfig.Settings, revision uint64) storageconfig.View {
	v := storageconfig.View{Settings: cfg, Revision: revision, PrimaryAccessConfigured: cfg.Primary.AccessKey != "", PrimarySecretConfigured: cfg.Primary.SecretKey != "", BackupAccessConfigured: cfg.Backup.AccessKey != "", BackupSecretConfigured: cfg.Backup.SecretKey != ""}
	v.Settings.Primary.AccessKey = ""
	v.Settings.Primary.SecretKey = ""
	v.Settings.Backup.AccessKey = ""
	v.Settings.Backup.SecretKey = ""
	return v
}

func storageFields(c *storageconfig.Settings) []*string {
	return []*string{&c.Primary.AccessKey, &c.Primary.SecretKey, &c.Backup.AccessKey, &c.Backup.SecretKey}
}

var storageAAD = []string{"primary.access_key", "primary.secret_key", "backup.access_key", "backup.secret_key"}

func (s Service) decryptStorage(c storageconfig.Settings) (storageconfig.Settings, error) {
	if len(s.ConfigKey) != 32 {
		return c, status.Error(codes.FailedPrecondition, "configuration encryption key unavailable")
	}
	for i, v := range storageFields(&c) {
		if *v == "" {
			continue
		}
		raw, ok := strings.CutPrefix(*v, storageconfig.SecretPrefix)
		if !ok {
			return storageconfig.Settings{}, status.Error(codes.FailedPrecondition, "invalid encrypted storage credentials")
		}
		p, e := secret.Open(s.ConfigKey, raw, []byte(storageconfig.Key+"."+storageAAD[i]))
		if e != nil {
			return storageconfig.Settings{}, status.Error(codes.FailedPrecondition, "storage credentials cannot be decrypted")
		}
		*v = string(p)
	}
	return c, nil
}

// Missing credential inputs mean keep the existing ciphertext. No plaintext
// or ciphertext is exposed by either administrative read API.
func (s Service) prepareStorage(current storageconfig.Settings, req storageconfig.SaveRequest) (storageconfig.Settings, storageconfig.Settings, error) {
	plain, e := s.decryptStorage(current)
	if e != nil {
		return storageconfig.Settings{}, storageconfig.Settings{}, e
	}
	next := req.Settings
	persisted := req.Settings
	for i, field := range storageFields(&next) {
		oldPlain := storageFields(&plain)[i]
		oldCipher := storageFields(&current)[i]
		out := storageFields(&persisted)[i]
		if *field == "" {
			*field = *oldPlain
			*out = *oldCipher
			continue
		}
		// Prefix is reserved for stored ciphertext, not a credential update.
		if strings.HasPrefix(*field, storageconfig.SecretPrefix) {
			return storageconfig.Settings{}, storageconfig.Settings{}, rpcwire.Bad("invalid credential input")
		}
		enc, err := secret.Seal(s.ConfigKey, []byte(*field), []byte(storageconfig.Key+"."+storageAAD[i]))
		if err != nil {
			return storageconfig.Settings{}, storageconfig.Settings{}, status.Error(codes.Internal, "credential encryption failed")
		}
		*out = storageconfig.SecretPrefix + enc
	}
	if e = next.Validate(s.StorageAllowed); e != nil {
		return storageconfig.Settings{}, storageconfig.Settings{}, rpcwire.Bad(e.Error())
	}
	return next, persisted, nil
}

func (s Service) storageGet(ctx context.Context) (any, error) {
	cfg, rev, e := s.loadStorage(ctx)
	if e != nil {
		return nil, e
	}
	return storageView(cfg, rev), nil
}

func hasStorageCredentials(cfg storageconfig.Settings) bool {
	return cfg.Primary.AccessKey != "" || cfg.Primary.SecretKey != "" || cfg.Backup.AccessKey != "" || cfg.Backup.SecretKey != ""
}

func (s Service) storageSave(ctx context.Context, raw []byte) (any, error) {
	var q storageconfig.SaveRequest
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	current, rev, e := s.loadStorage(ctx)
	if e != nil {
		return nil, e
	}
	if q.Revision != rev || rev == 0 {
		return nil, status.Error(codes.Aborted, "configuration changed; reload before saving")
	}
	if storageconfig.LocationChanged(current, q.Settings) && (current.Enabled || hasStorageCredentials(current)) {
		if current.Enabled || !q.ConfirmLocationChange {
			return nil, status.Error(codes.FailedPrecondition, "disable storage, drain requests, migrate existing objects and confirm before changing storage location")
		}
	}
	_, persisted, e := s.prepareStorage(current, q)
	if e != nil {
		return nil, e
	}
	b, e := json.Marshal(persisted)
	if e != nil {
		return nil, e
	}
	// A single row holds both targets, credentials and policy; the CAS update
	// commits the complete snapshot atomically without a publication workflow.
	r, e := s.DB.ExecContext(ctx, "UPDATE sys_config SET config_value=?,version=version+1 WHERE config_key=? AND version=?", string(b), storageconfig.Key, rev)
	if e != nil {
		return nil, e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, status.Error(codes.Aborted, "configuration changed; reload before saving")
	}
	return storageView(persisted, rev+1), nil
}

// RuntimeHandle is registered only on the separate, service-key protected
// loopback listener. The normal System RPC and Admin HTTP must never route it.
func (s Service) RuntimeHandle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "config.runtime.storage":
		stored, _, e := s.loadStorage(ctx)
		if e != nil {
			return nil, e
		}
		if !stored.Enabled {
			// No credentials are needed for disabled storage; the monitor can idle.
			return storageView(stored, 0).Settings, nil
		}
		plain, e := s.decryptStorage(stored)
		if e != nil {
			return nil, e
		}
		if e = plain.Validate(s.StorageAllowed); e != nil {
			return nil, status.Error(codes.FailedPrecondition, "invalid runtime storage configuration")
		}
		return plain.Effective(), nil
	case "config.runtime.storage-preview":
		var q storageconfig.SaveRequest
		if e := rpcwire.Decode(c.Body, &q); e != nil {
			return nil, e
		}
		current, rev, e := s.loadStorage(ctx)
		if e != nil {
			return nil, e
		}
		if q.Revision != rev || rev == 0 {
			return nil, status.Error(codes.Aborted, "configuration changed; reload before testing")
		}
		q.Settings.Enabled = true
		plain, _, e := s.prepareStorage(current, q)
		if e != nil {
			return nil, e
		}
		return plain.Effective(), nil
	default:
		return nil, status.Error(codes.Unimplemented, "unknown storage runtime action")
	}
}
