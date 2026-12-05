package ledger

import (
	"strings"
	"testing"
)

func TestParseSettlementCSV(t *testing.T) {
	input := "\uFEFFcurrency,pay_no,provider_refund_no,transaction_type,amount,provider_trade_no\n" +
		"CNY,PAY001,,PAYMENT,12345,TRADE001\n" +
		"CNY,PAY001,REFUND001,REFUND,2345,\n"
	lines, err := parseSettlementCSV(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if lines[0].TransactionType != "PAYMENT" || lines[0].ProviderTradeNo != "TRADE001" || lines[0].Amount != 12345 {
		t.Fatalf("unexpected payment line: %+v", lines[0])
	}
	if lines[1].TransactionType != "REFUND" || lines[1].ProviderRefundNo != "REFUND001" || lines[1].ProviderTradeNo != "" || lines[1].Amount != 2345 {
		t.Fatalf("unexpected refund line: %+v", lines[1])
	}
}

func TestParseSettlementCSVRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		csv  string
	}{
		{
			name: "decimal amount is not minor units",
			csv:  "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency\nPAYMENT,TRADE1,,PAY1,12.34,CNY\n",
		},
		{
			name: "refund without refund reference",
			csv:  "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency\nREFUND,,,PAY1,100,CNY\n",
		},
		{
			name: "payment with refund reference",
			csv:  "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency\nPAYMENT,TRADE1,REFUND1,PAY1,100,CNY\n",
		},
		{
			name: "duplicate header",
			csv:  "transaction_type,provider_trade_no,provider_trade_no,pay_no,amount,currency\nPAYMENT,TRADE1,,PAY1,100,CNY\n",
		},
		{
			name: "unknown column",
			csv:  "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency,extra\nPAYMENT,TRADE1,,PAY1,100,CNY,x\n",
		},
		{
			name: "unsupported currency",
			csv:  "transaction_type,provider_trade_no,provider_refund_no,pay_no,amount,currency\nPAYMENT,TRADE1,,PAY1,100,USD\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseSettlementCSV(test.csv); err == nil {
				t.Fatal("expected invalid CSV to be rejected")
			}
		})
	}
}

func TestParseSettlementCSVEnforcesSizeLimit(t *testing.T) {
	if _, err := parseSettlementCSV(strings.Repeat("x", maxSettlementCSVBytes+1)); err == nil {
		t.Fatal("oversized CSV was accepted")
	}
}
