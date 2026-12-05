package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/ityuan/goPay/apps/rpc/ledger"
	"github.com/ityuan/goPay/pkg/bootstrap"
	"github.com/ityuan/goPay/pkg/rpcwire"
)

func nextRun(now time.Time, location *time.Location, clock string) (time.Time, error) {
	parsed, err := time.Parse("15:04", clock)
	if err != nil {
		return time.Time{}, err
	}
	local := now.In(location)
	next := time.Date(local.Year(), local.Month(), local.Day(), parsed.Hour(), parsed.Minute(), 0, 0, location)
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return next, nil
}

func snapshotCurrencies(ctx context.Context, db *sql.DB, s ledger.Service) error {
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT currency FROM ledger_account WHERE status=1 ORDER BY currency")
	if err != nil {
		return err
	}
	var currencies []string
	for rows.Next() {
		var currency string
		if err = rows.Scan(&currency); err != nil {
			rows.Close()
			return err
		}
		currencies = append(currencies, currency)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	var accountingDay string
	if err = db.QueryRowContext(ctx, "SELECT CAST(CURDATE() AS CHAR)").Scan(&accountingDay); err != nil {
		return err
	}
	for _, currency := range currencies {
		requestKey := "eod_" + strings.ReplaceAll(accountingDay, "-", "") + "_" + currency
		body, _ := json.Marshal(map[string]any{"actor_id": "system_ledger_eod", "permissions": []string{"ledger.trial_balance.snapshot"}, "request_key": requestKey, "currency": currency})
		_, err = s.Handle(ctx, rpcwire.Command{Action: "ledger.trial-balance.snapshot", Body: body})
		if err != nil {
			return fmt.Errorf("snapshot %s: %w", currency, err)
		}
	}
	return nil
}

func main() {
	db, err := bootstrap.DB("mpay_ledger")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	clock := os.Getenv("GOPAY_EOD_TIME")
	if clock == "" {
		clock = "23:55"
	}
	zone := os.Getenv("GOPAY_EOD_TIMEZONE")
	if zone == "" {
		zone = "UTC"
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		log.Fatalf("invalid GOPAY_EOD_TIMEZONE: %v", err)
	}
	service := ledger.Service{DB: db}
	for {
		next, err := nextRun(time.Now(), location, clock)
		if err != nil {
			log.Fatal(err)
		}
		wait := time.Until(next)
		log.Printf("next trial balance snapshot at %s (%s)", next.Format(time.RFC3339), zone)
		timer := time.NewTimer(wait)
		<-timer.C
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		if err = snapshotCurrencies(ctx, db, service); err != nil {
			log.Printf("end-of-day trial balance failed: %v", err)
		}
		cancel()
	}
}
