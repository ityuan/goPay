package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/ityuan/goPay/apps/rpc/system"
	"github.com/ityuan/goPay/pkg/storageconfig"
)

func TestStorageManagerReadsLatestAndNeverFallsBack(t *testing.T) {
	cfg := storageconfig.Settings{}
	var failure error
	loads, builds := 0, 0
	m := &StorageManager{
		load: func(context.Context) (storageconfig.Settings, error) { loads++; return cfg, failure },
		build: func(_ context.Context, s storageconfig.Settings) (StorageClient, error) {
			builds++
			if s.Primary.SecretKey == "bad" {
				return nil, errors.New("bad credentials")
			}
			return &s3EvidenceStore{secret: s.Primary.SecretKey}, nil
		},
	}
	ctx := context.Background()
	if got, _, e := m.Resolve(ctx); got != nil || !errors.Is(e, ErrStorageDisabled) || builds != 0 {
		t.Fatal("disabled storage attempted initialization", e)
	}
	cfg.Enabled = true
	cfg.Primary.SecretKey = "first"
	cfg.MonitorIntervalSeconds = 300
	first, _, e := m.Resolve(ctx)
	if e != nil || first == nil {
		t.Fatal(e)
	}
	second, _, e := m.Resolve(ctx)
	if e != nil || first != second || builds != 1 {
		t.Fatal("identical settings not reused", e)
	}
	cfg.MonitorIntervalSeconds = 60
	same, now, e := m.Resolve(ctx)
	if e != nil || same != first || now.MonitorIntervalSeconds != 60 || builds != 1 {
		t.Fatal("monitor interval did not update independently", e)
	}
	cfg.Primary.SecretKey = "second"
	fresh, _, e := m.Resolve(ctx)
	if e != nil || fresh == first || fresh.(*s3EvidenceStore).secret != "second" || first.(*s3EvidenceStore).secret != "first" {
		t.Fatal("new request must use new immutable client", e)
	}
	cfg.Primary.SecretKey = "bad"
	if got, _, e := m.Resolve(ctx); e == nil || got != nil {
		t.Fatal("failed new configuration reused stale client")
	}
	failure = errors.New("RPC down")
	if got, _, e := m.Resolve(ctx); e == nil || got != nil {
		t.Fatal("RPC outage reused cached configuration")
	}
	failure = nil
	cfg.Enabled = false
	if got, _, e := m.Resolve(ctx); !errors.Is(e, ErrStorageDisabled) || got != nil || loads != 8 {
		t.Fatal("requests did not read latest settings", loads, e)
	}
}

func TestStorageRoutesAndPermissionIsolation(t *testing.T) {
	for _, a := range []string{"config.runtime.storage", "config.runtime.storage-preview"} {
		if _, ok := routes[a]; ok {
			t.Fatal("runtime route exposed", a)
		}
	}
	read := system.Identity{Permissions: []string{"system:config:storage:read"}}
	if !permitted(read, routes["config.storage.get"]) || !permitted(read, routes["config.storage.status"]) || permitted(read, routes["config.storage.save"]) || permitted(read, routes["config.storage.test"]) {
		t.Fatal("storage read permission leaks write/test permission")
	}
	ordinary := system.Identity{Permissions: []string{"system:config:read", "system:config:write"}}
	if permitted(ordinary, routes["config.storage.get"]) || permitted(ordinary, routes["config.storage.save"]) {
		t.Fatal("ordinary config permission may administer credentials")
	}
}
