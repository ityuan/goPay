package alipay

import (
	"testing"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

func TestFact(t *testing.T) {
	o := contract.ScanOrder{PayNo: "P1", Amount: 100, Currency: "CNY"}
	if v, e := fact(o, "P1", "T1", "TRADE_SUCCESS", "1.00", "2026-12-03 08:00:00"); e != nil || v.Status != contract.Success {
		t.Fatal(v, e)
	}
	if _, e := fact(o, "P1", "T1", "TRADE_SUCCESS", "1.01", "2026-12-03 08:00:00"); e == nil {
		t.Fatal("mismatched amount")
	}
	if v, e := fact(o, "P1", "T1", "TRADE_CLOSED", "1.00", ""); e != nil || v.Status != contract.Unknown {
		t.Fatal("ambiguous closed status", v, e)
	}
}
