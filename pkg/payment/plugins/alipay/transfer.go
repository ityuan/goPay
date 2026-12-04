package alipay

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"

 "github.com/ityuan/goPay/pkg/payment/contract"
)

var transferCode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validTransferOrder(t contract.TransferOrder) bool {
 if !transferCode.MatchString(t.TransferNo) || t.Amount < 10 || t.Currency != "CNY" ||
  strings.TrimSpace(t.Account) == "" || strings.TrimSpace(t.AccountName) == "" ||
  len(t.Account) > 100 || len(t.AccountName) > 100 || strings.TrimSpace(t.Reason) == "" || len(t.Reason) > 200 {
  return false
 }
 return t.AccountType == "ALIPAY_USERID" || t.AccountType == "ALIPAY_LOGONID"
}

// CreateTransfer uses Alipay's signed single-transfer API. A transport error
// is ambiguous: callers must query the same out_biz_no and never mint a new ID.
func (a Scan) CreateTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult, error) {
 if !validTransferOrder(t) {
  return contract.TransferResult{}, errors.New("invalid Alipay transfer order")
 }
 amount := fmt.Sprintf("%d.%02d", t.Amount/100, t.Amount%100)
 raw, err := a.request(ctx, "alipay.fund.trans.toaccount.transfer", map[string]string{
  "out_biz_no": t.TransferNo,
  "payee_type": t.AccountType,
  "payee_account": t.Account,
  "payee_real_name": t.AccountName,
  "amount": amount,
  "remark": t.Reason,
 }, false)
 if err != nil {
  return contract.TransferResult{}, err
 }
 var v struct {
  OutBizNo string `json:"out_biz_no"`
  OrderID string `json:"order_id"`
  PayDate string `json:"pay_date"`
 }
 if err = json.Unmarshal(raw, &v); err != nil || v.OutBizNo != t.TransferNo {
  return contract.TransferResult{}, errors.New("Alipay transfer response mismatch")
 }
 result := contract.TransferResult{TransferNo:t.TransferNo, ProviderTransferNo:v.OrderID, ProviderState:"ACCEPTED", Status:contract.TransferUnknown}
 if v.OrderID != "" && v.PayDate != "" {
  paidAt, parseErr := time.ParseInLocation("2006-01-02 15:04:05", v.PayDate, china)
  if parseErr != nil { return contract.TransferResult{}, errors.New("invalid Alipay transfer success time") }
  result.Status=contract.TransferSuccess
  result.ProviderState="SUCCESS"
  result.SuccessAt=paidAt
  result.BeneficiaryVerified=true
 }
 return result,nil
}

func (a Scan) QueryTransfer(ctx context.Context, t contract.TransferOrder) (contract.TransferResult,error) {
 if !validTransferOrder(t) { return contract.TransferResult{}, errors.New("invalid Alipay transfer query") }
 raw,err:=a.request(ctx,"alipay.fund.trans.order.query",map[string]string{"out_biz_no":t.TransferNo},false)
 if err!=nil{return contract.TransferResult{},err}
 var v struct{
  OutBizNo string `json:"out_biz_no"`
  OrderID string `json:"order_id"`
  Status string `json:"status"`
  PayDate string `json:"pay_date"`
  FailReason string `json:"fail_reason"`
  ErrorCode string `json:"error_code"`
 }
 if err=json.Unmarshal(raw,&v);err!=nil||v.OutBizNo!=t.TransferNo{return contract.TransferResult{},errors.New("Alipay transfer query mismatch")}
 result:=contract.TransferResult{TransferNo:t.TransferNo,ProviderTransferNo:v.OrderID,ProviderState:v.Status,Status:contract.TransferUnknown,FailureCode:v.ErrorCode,FailureReason:v.FailReason}
 switch v.Status {
 case "SUCCESS":
  paidAt,parseErr:=time.ParseInLocation("2006-01-02 15:04:05",v.PayDate,china)
  if parseErr!=nil||v.OrderID==""{return contract.TransferResult{},errors.New("Alipay transfer success evidence incomplete")}
  result.Status=contract.TransferSuccess;result.SuccessAt=paidAt;result.BeneficiaryVerified=true
 case "FAIL","REFUND":
  result.Status=contract.TransferFailed
 case "INIT","DEALING":
  result.Status=contract.TransferProcessing
 case "UNKNOWN":
  result.Status=contract.TransferUnknown
 default:
  result.Status=contract.TransferUnknown
 }
 return result,nil
}

func(a Scan) TransferReady()bool{return a.endpoint()!=""&&a.AppID!=""&&a.SellerID!=""&&a.PrivateKey!=nil&&(len(a.AlipayKeys)>0||a.AlipayKey!=nil)}

var _ contract.TransferAdapter = Scan{}
