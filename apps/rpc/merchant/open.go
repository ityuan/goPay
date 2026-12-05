package merchant

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/payment/openauth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Authentication never returns a plaintext API secret. Credential and merchant
// status are checked under the same transaction as nonce admission.
func (s Service) authenticate(ctx context.Context, raw []byte) (any, error) {
	var r openauth.Request
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	deny := status.Error(codes.Unauthenticated, "invalid or expired API authentication")
	if e := r.Validate(now); e != nil {
		return nil, deny
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var id, mid uint64
	var encrypted string
	var networks []byte
	e = tx.QueryRowContext(ctx, "SELECT c.id,c.merchant_id,c.secret_cipher,COALESCE(n.prefixes,JSON_ARRAY()) FROM merchant_api_credential c JOIN merchant m ON m.id=c.merchant_id LEFT JOIN merchant_credential_policy p ON p.credential_id=c.id LEFT JOIN merchant_credential_network n ON n.credential_id=c.id WHERE (p.expires_at IS NULL OR p.expires_at>UTC_TIMESTAMP(6)) AND c.api_key=? AND BINARY c.api_key=BINARY ? AND c.status=1 AND m.status=1 FOR UPDATE", r.APIKey, r.APIKey).Scan(&id, &mid, &encrypted, &networks)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, deny
	}
	if e != nil {
		return nil, e
	}
	var prefixes []string
	if e = json.Unmarshal(networks, &prefixes); e != nil {
		return nil, e
	}
	if !allowsSource(prefixes, r.SourceIP) {
		return nil, deny
	}
	key, e := secret.Open(s.Key, encrypted, []byte(r.APIKey))
	if e != nil {
		return nil, e
	}
	defer clear(key)
	if !r.Verify(key) {
		return nil, deny
	}
	hash := sha256.Sum256([]byte(r.Nonce))
	// Retain for the entire possible signed timestamp acceptance interval.
	_, e = tx.ExecContext(ctx, "INSERT INTO merchant_api_nonce(credential_id,nonce_hash,expires_at) VALUES(?,?,?)", id, hash[:], now.Add(2*openauth.Window+time.Minute))
	if e != nil {
		var me *mysql.MySQLError
		if errors.As(e, &me) && me.Number == 1062 {
			return nil, status.Error(codes.AlreadyExists, "nonce already used")
		}
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]uint64{"merchant_id": mid, "credential_id": id}, nil
}
