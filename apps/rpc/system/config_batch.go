package system

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type configChange struct {
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value"`
	Version uint64          `json:"version"`
}

func validateConfigBatch(changes []configChange) error {
	if len(changes) < 1 || len(changes) > 20 {
		return rpcwire.Bad("invalid config batch size")
	}
	seen := map[string]bool{}
	for _, c := range changes {
		if c.Version == 0 || seen[c.Key] || !validConfigValue(c.Key, c.Value) {
			return rpcwire.Bad("invalid, duplicate or read-only config change")
		}
		seen[c.Key] = true
	}
	return nil
}

func (s Service) configUpdateBatch(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		Changes []configChange `json:"changes"`
	}
	if e := rpcwire.Decode(raw, &q); e != nil {
		return nil, e
	}
	if e := validateConfigBatch(q.Changes); e != nil {
		return nil, e
	}
	sort.Slice(q.Changes, func(i, j int) bool { return q.Changes[i].Key < q.Changes[j].Key })
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	for _, c := range q.Changes {
		r, e := tx.ExecContext(ctx, "UPDATE sys_config SET config_value=?,version=version+1 WHERE config_key=? AND version=?", string(c.Value), c.Key, c.Version)
		if e != nil {
			return nil, e
		}
		n, e := r.RowsAffected()
		if e != nil {
			return nil, e
		}
		if n != 1 {
			return nil, status.Error(codes.Aborted, "configuration changed; reload entire batch")
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"updated": len(q.Changes)}, nil
}
