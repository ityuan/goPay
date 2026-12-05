package admin

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/storageconfig"
)

var ErrStorageDisabled = errors.New("object storage disabled")

type StorageClient interface {
	EvidenceObjectStore
	HealthCheck(context.Context) error
}
type StorageManager struct {
	mu      sync.Mutex
	load    func(context.Context) (storageconfig.Settings, error)
	build   func(context.Context, storageconfig.Settings) (StorageClient, error)
	runtime rpcwire.Client
	allowed string
	cached  storageconfig.Settings
	store   StorageClient
}

func NewStorageManager(runtime rpcwire.Client, allowed string) *StorageManager {
	return &StorageManager{runtime: runtime, allowed: allowed, load: func(ctx context.Context) (storageconfig.Settings, error) {
		var cfg storageconfig.Settings
		if runtime.Conn == nil {
			return cfg, errors.New("storage runtime unavailable")
		}
		err := runtime.Call(ctx, "config.runtime.storage", struct{}{}, &cfg)
		return cfg, err
	}, build: func(ctx context.Context, cfg storageconfig.Settings) (StorageClient, error) {
		return newS3EvidenceStore(ctx, cfg, allowed, true)
	}}
}

// Every request reads the current database snapshot over the runtime RPC.
// Only identical connection/policy parameters reuse a client. Existing
// callers retain their own client; a failed new configuration never falls
// back to stale credentials or the former storage location.
func (m *StorageManager) Resolve(ctx context.Context) (StorageClient, storageconfig.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var zero storageconfig.Settings
	if err := ctx.Err(); err != nil {
		return nil, zero, err
	}
	cfg, err := m.load(ctx)
	if err != nil {
		m.store = nil
		m.cached = zero
		return nil, zero, err
	}
	if !cfg.Enabled {
		m.store = nil
		m.cached = zero
		return nil, cfg, ErrStorageDisabled
	}
	key := cfg
	key.MonitorIntervalSeconds = 0
	if m.store != nil && m.cached == key {
		return m.store, cfg, nil
	}
	next, err := m.build(ctx, cfg)
	if err != nil {
		m.store = nil
		m.cached = zero
		return nil, cfg, err
	}
	m.store = next
	m.cached = key
	return next, cfg, nil
}

func (m *StorageManager) Test(ctx context.Context, req storageconfig.SaveRequest) error {
	if m == nil || m.runtime.Conn == nil {
		return errors.New("storage runtime unavailable")
	}
	var cfg storageconfig.Settings
	if err := m.runtime.Call(ctx, "config.runtime.storage-preview", req, &cfg); err != nil {
		return err
	}
	store, err := newS3EvidenceStore(ctx, cfg, m.allowed, false)
	if err != nil {
		return err
	}
	defer store.client.CloseIdleConnections()
	return store.HealthCheck(ctx)
}

func (g *Gateway) currentEvidenceStore(ctx context.Context) (EvidenceObjectStore, error) {
	if g.Storage != nil {
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		store, _, err := g.Storage.Resolve(c)
		return store, err
	}
	// Explicit injection is reserved for tests; production uses the manager.
	if g.EvidenceStore != nil {
		return g.EvidenceStore, nil
	}
	return nil, ErrStorageDisabled
}
