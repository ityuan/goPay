package contract

import (
	"context"
	"net/http"
	"time"
)

// ScanOrder binds provider facts to the local immutable attempt.
type ScanOrder struct {
	PayNo        string
	Subject      string
	PaymentScene string
	PayerOpenID  string
	ClientIP     string
	ReturnURL    string
	Amount       int64
	Currency     string
	ExpiresAt    time.Time
}
type ScanAdapter interface {
	Precreate(context.Context, ScanOrder) (Result, error)
	QueryOrder(context.Context, ScanOrder) (Result, error)
	CloseOrder(context.Context, ScanOrder) error
	Callback(ScanOrder, http.Header, []byte) (Result, error)
}

type RefundStatus string

const (
	RefundSuccess    RefundStatus = "SUCCESS"
	RefundProcessing RefundStatus = "PROCESSING"
	RefundFailed     RefundStatus = "FAILED"
	RefundUnknown    RefundStatus = "UNKNOWN"
)

type RefundOrder struct {
	RefundNo  string `json:"refund_no"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Reason    string `json:"reason"`
	NotifyURL string `json:"notify_url"`
}
type RefundResult struct {
	Status           RefundStatus `json:"status"`
	RefundNo         string       `json:"refund_no"`
	ProviderRefundNo string       `json:"provider_refund_no"`
	Amount           int64        `json:"amount"`
	Currency         string       `json:"currency"`
	SuccessAt        time.Time    `json:"success_at"`
}
type RefundAdapter interface {
	CreateRefund(context.Context, ScanOrder, RefundOrder) (RefundResult, error)
	QueryRefund(context.Context, ScanOrder, RefundOrder) (RefundResult, error)
}
