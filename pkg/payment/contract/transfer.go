package contract

import (
	"context"
	"time"
)

type TransferStatus string

const (
	TransferSuccess         TransferStatus = "SUCCESS"
	TransferProcessing      TransferStatus = "PROCESSING"
	TransferWaitUserConfirm TransferStatus = "WAIT_USER_CONFIRM"
	TransferFailed          TransferStatus = "FAILED"
	TransferCancelled       TransferStatus = "CANCELLED"
	TransferUnknown         TransferStatus = "UNKNOWN"
)

// TransferOrder contains one immutable beneficiary and amount snapshot.
// Account and AccountName are decrypted only in the trusted execution service.
type TransferOrder struct {
	TransferNo       string
	AccountType      string
	Account          string
	AccountName      string
	Amount           int64
	Currency         string
	Reason           string
	SceneID          string
	SceneInfoType    string
	SceneInfoContent string
}

type TransferResult struct {
	TransferNo          string         `json:"transfer_no"`
	ProviderTransferNo  string         `json:"provider_transfer_no"`
	Status              TransferStatus `json:"status"`
	ProviderState       string         `json:"provider_state"`
	PackageInfo         string         `json:"package_info,omitempty"`
	FailureCode         string         `json:"failure_code,omitempty"`
	FailureReason       string         `json:"failure_reason,omitempty"`
	SuccessAt           time.Time      `json:"success_at,omitempty"`
	BeneficiaryVerified bool           `json:"beneficiary_verified"`
}

type TransferAdapter interface {
	CreateTransfer(context.Context, TransferOrder) (TransferResult, error)
	QueryTransfer(context.Context, TransferOrder) (TransferResult, error)
}
