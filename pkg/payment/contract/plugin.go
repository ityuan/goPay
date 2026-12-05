package contract

import (
	"context"
	"time"
)

type Meta struct {
	Code, Name, Version string
	Capabilities        []string
}
type Field struct {
	Key, Label, Type string
	Required         bool
}
type (
	ConfigSchema []Field
	PayRequest   struct {
		PayNo, Currency string
		Amount          int64
		ConfigVersion   uint64
	}
)
type QueryRequest struct {
	PayNo, ChannelRequestNo string
	ConfigVersion           uint64
}
type NotifyRequest struct {
	Headers       map[string][]string
	Body          []byte
	ConfigVersion uint64
}
type Status string

const (
	Paying  Status = "PAYING"
	Unknown Status = "UNKNOWN"
	Success Status = "SUCCESS"
	Failed  Status = "FAILED"
	Closed  Status = "CLOSED"
)

type Result struct {
	Status                                                   Status
	Amount                                                   int64
	Currency, ChannelTradeNo, PresentationType, Presentation string
	PaidAt                                                   time.Time
}
type PaymentPlugin interface {
	Code() string
	Meta() Meta
	Schema() ConfigSchema
	Pay(context.Context, PayRequest) (Result, error)
	Query(context.Context, QueryRequest) (Result, error)
	VerifyNotify(context.Context, NotifyRequest) (Result, error)
}

// Plugins normalize verified provider facts; never mutate order or ledger tables.
