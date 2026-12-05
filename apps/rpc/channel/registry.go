package channel

import (
	"context"
	"encoding/json"
	"time"
)

func (s Service) SyncPlugins() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, p := range plugins {
		caps, e := json.Marshal([]string{})
		if e != nil {
			return e
		}
		fields, e := json.Marshal(p.Fields)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO payment_plugin(code,name,version,capabilities,config_schema) VALUES(?,?,?,?,?) ON DUPLICATE KEY UPDATE name=?,version=?,capabilities=?,config_schema=?", p.Code, p.Name, "0.1.0", string(caps), string(fields), p.Name, "0.1.0", string(caps), string(fields))
		if e != nil {
			return e
		}
	}
	return tx.Commit()
}
