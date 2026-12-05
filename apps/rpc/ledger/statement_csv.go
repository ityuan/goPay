package ledger

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const maxSettlementCSVBytes = 10 << 20

type SettlementCSVImport struct {
	BatchNo       string    `json:"batch_no"`
	ChannelID     uint64    `json:"channel_id"`
	Currency      string    `json:"currency"`
	StatementDate time.Time `json:"statement_date"`
	CSVContent    string    `json:"csv_content"`
}

// parseSettlementCSV parses the provider-neutral GoPay statement format.
// Provider-specific Alipay/WeChat files must be mapped into this canonical
// format by an adapter before they are passed to the ledger.
func parseSettlementCSV(content string) ([]SettlementLine, error) {
	if len(content) == 0 || len(content) > maxSettlementCSVBytes {
		return nil, errors.New("statement CSV size is invalid")
	}
	content = strings.TrimPrefix(content, "\uFEFF")
	reader := csv.NewReader(strings.NewReader(content))
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = false

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read statement CSV header: %w", err)
	}
	columns := make(map[string]int, len(header))
	for i, raw := range header {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			return nil, errors.New("statement CSV contains an empty column name")
		}
		if _, exists := columns[name]; exists {
			return nil, fmt.Errorf("statement CSV contains duplicate column %q", name)
		}
		columns[name] = i
	}
	required := []string{"transaction_type", "provider_trade_no", "provider_refund_no", "pay_no", "amount", "currency"}
	if len(columns) != len(required) {
		return nil, errors.New("statement CSV must contain exactly the six canonical columns")
	}
	for _, name := range required {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("statement CSV is missing column %q", name)
		}
	}

	lines := make([]SettlementLine, 0, 128)
	for rowNo := 2; ; rowNo++ {
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("read statement CSV row %d: %w", rowNo, readErr)
		}
		if len(record) != len(columns) {
			return nil, fmt.Errorf("statement CSV row %d has %d columns, want %d", rowNo, len(record), len(columns))
		}
		value := func(name string) string { return strings.TrimSpace(record[columns[name]]) }
		line := SettlementLine{
			TransactionType:  strings.ToUpper(value("transaction_type")),
			ProviderTradeNo:  value("provider_trade_no"),
			ProviderRefundNo: value("provider_refund_no"),
			PayNo:            value("pay_no"),
			Currency:         strings.ToUpper(value("currency")),
		}
		amount, parseErr := strconv.ParseInt(value("amount"), 10, 64)
		if parseErr != nil || amount <= 0 {
			return nil, fmt.Errorf("statement CSV row %d has invalid amount in minor units", rowNo)
		}
		line.Amount = amount
		switch line.TransactionType {
		case "PAYMENT":
			if !code.MatchString(line.ProviderTradeNo) || line.ProviderRefundNo != "" {
				return nil, fmt.Errorf("statement CSV row %d has invalid payment reference", rowNo)
			}
		case "REFUND":
			if !code.MatchString(line.ProviderRefundNo) || line.ProviderTradeNo != "" {
				return nil, fmt.Errorf("statement CSV row %d has invalid refund reference", rowNo)
			}
		default:
			return nil, fmt.Errorf("statement CSV row %d has unsupported transaction type", rowNo)
		}
		if line.PayNo != "" && !code.MatchString(line.PayNo) {
			return nil, fmt.Errorf("statement CSV row %d has invalid pay number", rowNo)
		}
		if line.Currency != "CNY" {
			return nil, fmt.Errorf("statement CSV row %d has unsupported currency", rowNo)
		}
		lines = append(lines, line)
		if len(lines) > 10000 {
			return nil, errors.New("statement CSV exceeds 10000 rows")
		}
	}
	if len(lines) == 0 {
		return nil, errors.New("statement CSV contains no transaction rows")
	}
	return lines, nil
}
