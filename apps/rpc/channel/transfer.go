package channel

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type TransferExecRequest struct {
	TransferNo   string `json:"transfer_no"`
	MerchantID   uint64 `json:"merchant_id"`
	ChannelID    uint64 `json:"channel_id"`
	Amount       int64  `json:"amount"`
	Currency     string `json:"currency"`
	ProviderCode string `json:"provider_code"`
	AccountType  string `json:"account_type"`
	Account      string `json:"account"`
	AccountName  string `json:"account_name"`
	Reason       string `json:"reason"`
}

type transferExecution struct {
	Order             contract.TransferOrder
	ChannelID         uint64
	MerchantID        uint64
	PluginCode        string
	Cipher            string
	BeneficiaryCipher string
	AccountType       string
}

func (s Service) transferEnabled(ctx context.Context) (bool, error) {
	var items []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := s.System.Call(ctx, "config.list", struct{}{}, &items); err != nil {
		return false, err
	}
	for _, item := range items {
		if item.Key == "transfer.enabled" {
			var enabled bool
			if err := json.Unmarshal(item.Value, &enabled); err != nil {
				return false, err
			}
			return enabled, nil
		}
	}
	return false, nil
}

func (s Service) reserveTransfer(ctx context.Context, raw []byte) (any, error) {
	var q TransferExecRequest
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !execNo.MatchString(q.TransferNo) || q.MerchantID == 0 || q.ChannelID == 0 || q.Amount <= 0 || q.Currency != "CNY" ||
		q.Account == "" || q.AccountName == "" || q.Reason == "" || len(q.Reason) > 256 ||
		(q.ProviderCode != "alipay" && q.ProviderCode != "wechat") {
		return nil, rpcwire.Bad("invalid transfer execution snapshot")
	}
	enabled, err := s.transferEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, status.Error(codes.FailedPrecondition, "transfer execution disabled")
	}
	providerPlugin := "alipay_api"
	method := "alipay"
	if q.ProviderCode == "wechat" {
		providerPlugin = "wechat_api"
		method = "wechat"
	}
	var code, plugin, cipher string
	var version uint64
	err = s.DB.QueryRowContext(ctx, "SELECT c.channel_code,c.plugin_code,c.config_version,COALESCE(JSON_UNQUOTE(JSON_EXTRACT(c.plugin_config,'$.cipher')),'') FROM payment_channel c JOIN payment_method pm ON pm.id=c.payment_method_id AND pm.status=1 JOIN merchant_payment_config mc ON mc.merchant_id=? AND mc.payment_method_id=pm.id AND mc.status=1 JOIN channel_group g ON g.id=mc.channel_group_id AND g.status=1 AND g.payment_method_id=pm.id JOIN channel_group_item i ON i.group_id=g.id AND i.channel_id=c.id WHERE c.id=? AND c.status=1 AND pm.code=?", q.MerchantID, q.ChannelID, method).Scan(&code, &plugin, &version, &cipher)
	if err == sql.ErrNoRows {
		return nil, status.Error(codes.FailedPrecondition, "transfer channel is not authorized or enabled")
	}
	if err != nil {
		return nil, err
	}
	if plugin != providerPlugin || cipher == "" {
		return nil, status.Error(codes.FailedPrecondition, "transfer provider does not match channel")
	}
	p, ok := pluginByCode(plugin)
	if !ok || !p.Implemented {
		return nil, status.Error(codes.Unimplemented, "transfer provider adapter unavailable")
	}
	if q.ProviderCode == "alipay" {
		if q.AccountType != "ALIPAY_USERID" && q.AccountType != "ALIPAY_LOGONID" {
			return nil, rpcwire.Bad("invalid Alipay beneficiary type")
		}
	} else if q.AccountType != "WECHAT_OPENID" {
		return nil, rpcwire.Bad("invalid WeChat beneficiary type")
	}
	payload, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(payload)
	var oldHash []byte
	err = s.DB.QueryRowContext(ctx, "SELECT request_hash FROM channel_transfer_execution WHERE transfer_no=?", q.TransferNo).Scan(&oldHash)
	if err == nil {
		if len(oldHash) != 32 || string(oldHash) != string(hash[:]) {
			return nil, status.Error(codes.AlreadyExists, "transfer execution idempotency conflict")
		}
		snapshot, loadErr := s.loadTransfer(ctx, q.TransferNo)
		if loadErr != nil {
			return nil, loadErr
		}
		if _, loadErr = s.transferAdapter(ctx, snapshot); loadErr != nil {
			return nil, loadErr
		}
		return map[string]string{"status": "RESERVED", "transfer_no": q.TransferNo}, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	beneficiaryRaw, err := json.Marshal(map[string]string{"account": q.Account, "account_name": q.AccountName})
	if err != nil {
		return nil, err
	}
	beneficiaryCipher, err := secret.Seal(s.Key, beneficiaryRaw, []byte(q.TransferNo+":"+q.ProviderCode))
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO channel_transfer_execution(transfer_no,request_hash,channel_id,merchant_id,amount,currency,plugin_code,config_version,config_cipher,beneficiary_cipher,account_type,reason) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", q.TransferNo, hash[:], q.ChannelID, q.MerchantID, q.Amount, q.Currency, plugin, version, cipher, beneficiaryCipher, q.AccountType, q.Reason)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, status.Error(codes.AlreadyExists, "transfer snapshot already exists; retry original request")
		}
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	snapshot, err := s.loadTransfer(ctx, q.TransferNo)
	if err != nil {
		return nil, err
	}
	if _, err = s.transferAdapter(ctx, snapshot); err != nil {
		return nil, err
	}
	return map[string]string{"status": "RESERVED", "transfer_no": q.TransferNo}, nil
}

func (s Service) loadTransfer(ctx context.Context, no string) (transferExecution, error) {
	var v transferExecution
	v.Order.TransferNo = no
	err := s.DB.QueryRowContext(ctx, "SELECT channel_id,merchant_id,amount,currency,plugin_code,config_cipher,beneficiary_cipher,account_type,reason FROM channel_transfer_execution WHERE transfer_no=?", no).Scan(&v.ChannelID, &v.MerchantID, &v.Order.Amount, &v.Order.Currency, &v.PluginCode, &v.Cipher, &v.BeneficiaryCipher, &v.AccountType, &v.Order.Reason)
	if err != nil {
		return v, notFound(err, "transfer execution")
	}
	providerCode := "alipay"
	if v.PluginCode == "wechat_api" {
		providerCode = "wechat"
	}
	plain, err := secret.Open(s.Key, v.BeneficiaryCipher, []byte(no+":"+providerCode))
	if err != nil {
		return v, err
	}
	defer clear(plain)
	var beneficiary struct {
		Account     string `json:"account"`
		AccountName string `json:"account_name"`
	}
	if err = json.Unmarshal(plain, &beneficiary); err != nil {
		return v, err
	}
	v.Order.Account = beneficiary.Account
	v.Order.AccountName = beneficiary.AccountName
	v.Order.AccountType = v.AccountType
	return v, nil
}

func (s Service) transferAdapter(ctx context.Context, v transferExecution) (contract.TransferAdapter, error) {
	providerCode := "alipay"
	if v.PluginCode == "wechat_api" {
		providerCode = "wechat"
	}
	var channelCode string
	if err := s.DB.QueryRowContext(ctx, "SELECT channel_code FROM payment_channel WHERE id=?", v.ChannelID).Scan(&channelCode); err != nil {
		return nil, notFound(err, "transfer channel")
	}
	snap := executionSnapshot{ChannelID: v.ChannelID, Code: channelCode, Plugin: v.PluginCode, Cipher: v.Cipher, TrustKeys: map[string]trustKeySnapshot{}}
	rows, err := s.DB.QueryContext(ctx, "SELECT key_id,public_key_pem,valid_from,valid_until FROM channel_provider_trust_key WHERE channel_id=? AND provider_code=? AND status=1 AND valid_from<=UTC_TIMESTAMP(6) AND (valid_until IS NULL OR valid_until>UTC_TIMESTAMP(6))", v.ChannelID, providerCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, pemValue string
		var k trustKeySnapshot
		if err = rows.Scan(&id, &pemValue, &k.ValidFrom, &k.ValidUntil); err != nil {
			return nil, err
		}
		k.PEM = pemValue
		snap.TrustKeys[id] = k
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	a, err := s.adapter(snap)
	if err != nil {
		return nil, err
	}
	transferAdapter, ok := a.(contract.TransferAdapter)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "provider does not support transfers")
	}
	if readiness, ok := a.(interface{ TransferReady() bool }); ok && !readiness.TransferReady() {
		return nil, status.Error(codes.FailedPrecondition, "provider transfer scene configuration is incomplete")
	}
	return transferAdapter, nil
}

func (s Service) createTransfer(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		TransferNo string `json:"transfer_no"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !execNo.MatchString(q.TransferNo) {
		return nil, rpcwire.Bad("invalid transfer number")
	}
	// Defense in depth: reserve and create are new-dispatch operations.
	// queryTransfer deliberately remains available while the kill switch is off.
	enabled, err := s.transferEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, status.Error(codes.FailedPrecondition, "transfer execution disabled")
	}
	v, err := s.loadTransfer(ctx, q.TransferNo)
	if err != nil {
		return nil, err
	}
	// Validate the immutable provider snapshot and required credentials before
	// committing the one-way dispatch marker. A local configuration failure
	// must never make an unsent transfer look as though it reached the provider.
	adapter, err := s.transferAdapter(ctx, v)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.ExecContext(ctx, "UPDATE channel_transfer_execution SET dispatch_started=1 WHERE transfer_no=? AND dispatch_started=0", q.TransferNo)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, status.Error(codes.FailedPrecondition, "transfer dispatch already started; query original transfer")
	}
	result, err := adapter.CreateTransfer(ctx, v.Order)
	if err != nil {
		return nil, err
	}
	return s.persistTransferResult(ctx, q.TransferNo, result)
}

func (s Service) queryTransfer(ctx context.Context, raw []byte) (any, error) {
	var q struct {
		TransferNo string `json:"transfer_no"`
	}
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if !execNo.MatchString(q.TransferNo) {
		return nil, rpcwire.Bad("invalid transfer number")
	}
	v, err := s.loadTransfer(ctx, q.TransferNo)
	if err != nil {
		return nil, err
	}
	var started int
	if err = s.DB.QueryRowContext(ctx, "SELECT dispatch_started FROM channel_transfer_execution WHERE transfer_no=?", q.TransferNo).Scan(&started); err != nil {
		return nil, err
	}
	if started != 1 {
		return nil, status.Error(codes.FailedPrecondition, "transfer dispatch not started")
	}
	adapter, err := s.transferAdapter(ctx, v)
	if err != nil {
		return nil, err
	}
	result, err := adapter.QueryTransfer(ctx, v.Order)
	if err != nil {
		return nil, err
	}
	return s.persistTransferResult(ctx, q.TransferNo, result)
}

func (s Service) persistTransferResult(ctx context.Context, no string, result contract.TransferResult) (any, error) {
	if result.TransferNo != no {
		return nil, errors.New("provider transfer result identifier mismatch")
	}
	if len(result.ProviderTransferNo) > 128 || len(result.PackageInfo) > 4096 || len(result.FailureReason) > 500 {
		return nil, errors.New("provider transfer result exceeds limits")
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE channel_transfer_execution SET provider_ref=IF(?='',provider_ref,?),provider_state=IF(?='',provider_state,?),provider_package=IF(?='',provider_package,?) WHERE transfer_no=?", result.ProviderTransferNo, result.ProviderTransferNo, result.ProviderState, result.ProviderState, result.PackageInfo, nullText(result.PackageInfo), no)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func nullText(v string) any {
	if v == "" {
		return nil
	}
	return v
}
