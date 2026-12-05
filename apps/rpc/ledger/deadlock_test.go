package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestMySQLDeadlockDetectionForOppositeAccountLockOrder(t *testing.T) {
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = "mpay_ledger"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	suffix := fmt.Sprint(time.Now().UnixNano())
	ids := make([]int64, 2)
	for i := range ids {
		res, e := db.ExecContext(ctx, "INSERT INTO ledger_account(account_key,account_type,currency,status) VALUES(?,'ASSET','CNY',1)", fmt.Sprintf("deadlock-test:%s:%d", suffix, i))
		if e != nil {
			t.Fatal(e)
		}
		ids[i], e = res.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
	}
	tx1, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx1.Rollback()
	tx2, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback()
	lock := func(tx *sql.Tx, id int64) error {
		var got int64
		return tx.QueryRowContext(ctx, "SELECT id FROM ledger_account WHERE id=? FOR UPDATE", id).Scan(&got)
	}
	if err = lock(tx1, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err = lock(tx2, ids[1]); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() { close(started); done <- lock(tx1, ids[1]) }()
	<-started
	time.Sleep(150 * time.Millisecond)
	err2 := lock(tx2, ids[0])
	if err2 == nil {
		_ = tx2.Rollback()
	}
	err1 := <-done
	if err1 == nil && err2 == nil {
		t.Fatal("opposite lock order did not produce a deadlock victim")
	}
	if err1 != nil && !strings.Contains(strings.ToLower(err1.Error()), "deadlock") && !strings.Contains(err1.Error(), "1213") && !strings.Contains(err1.Error(), "1205") {
		t.Fatalf("unexpected first transaction error: %v", err1)
	}
	if err2 != nil && !strings.Contains(strings.ToLower(err2.Error()), "deadlock") && !strings.Contains(err2.Error(), "1213") && !strings.Contains(err2.Error(), "1205") {
		t.Fatalf("unexpected second transaction error: %v", err2)
	}
}
