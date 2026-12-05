package merchant

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"os"
	"testing"
	"time"
)

func TestMerchantNamesValidationAndDatabase(t *testing.T) {
	s := Service{}
	for _, body := range []string{`{"ids":[]}`, `{"ids":[0]}`, `{"ids":[1],"unknown":true}`} {
		if _, e := s.merchantNames(context.Background(), []byte(body)); e == nil {
			t.Fatal("invalid names request accepted")
		}
	}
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
	schema := fmt.Sprintf("merchant_names_test_%d", time.Now().UnixNano())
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
	if _, e = db.Exec("CREATE TABLE merchant(id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,merchant_code VARCHAR(64),name VARCHAR(128),status INT)"); e != nil {
		t.Fatal(e)
	}
	s.DB = db
	result, e := db.Exec("INSERT INTO merchant(merchant_code,name,status) VALUES(?,'名称解析测试商户',0)", fmt.Sprintf("NAMES%d", time.Now().UnixNano()))
	if e != nil {
		t.Fatal(e)
	}
	id, e := result.LastInsertId()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Exec("DELETE FROM merchant WHERE id=?", id)
	raw, _ := json.Marshal(map[string]any{"ids": []int64{id}})
	value, e := s.merchantNames(context.Background(), raw)
	if e != nil || value.(map[string]string)[fmt.Sprint(id)] != "名称解析测试商户" {
		t.Fatal(value, e)
	}
}
