package wechat

import (
 "context"
 "testing"

 "github.com/ityuan/goPay/pkg/payment/contract"
)

func TestTransferFactRequiresConfirmationPackageAndSuccessEvidence(t *testing.T) {
 order:=contract.TransferOrder{TransferNo:"T0123456789ABCDEF0123456789ABCD",Amount:300,Currency:"CNY"}
 n:=Native{}
 wait:=[]byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"WAIT_USER_CONFIRM","package_info":"0002-confirm-token"}`)
 result,err:=n.transferFact(order,wait)
 if err!=nil||result.Status!=contract.TransferWaitUserConfirm||result.PackageInfo!="0002-confirm-token"{t.Fatalf("unexpected wait-user-confirm fact: %+v %v",result,err)}
 missingPackage:=[]byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","state":"WAIT_USER_CONFIRM"}`)
 if _,err=n.transferFact(order,missingPackage);err==nil{t.Fatal("missing confirmation package must not be accepted")}
 success:=[]byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS","update_time":"2026-12-04T14:30:00+08:00"}`)
 result,err=n.transferFact(order,success)
 if err!=nil||result.Status!=contract.TransferSuccess||result.SuccessAt.IsZero()||!result.BeneficiaryVerified{t.Fatalf("unexpected success fact: %+v %v",result,err)}
 missingTime:=[]byte(`{"out_bill_no":"T0123456789ABCDEF0123456789ABCD","transfer_bill_no":"WX123456789","state":"SUCCESS"}`)
 if _,err=n.transferFact(order,missingTime);err==nil{t.Fatal("missing success timestamp must remain ambiguous")}
}

func TestWeChatTransferRejectsAmountsBelowProviderMinimum(t *testing.T) {
 n:=Native{TransferSceneID:"1000",TransferSceneInfoType:"活动名称",TransferSceneInfoContent:"会员奖励"}
 order:=contract.TransferOrder{TransferNo:"T0123456789ABCDEF0123456789ABCD",AccountType:"WECHAT_OPENID",Account:"o_MYE42l80oelYMDE34nYD456Xoy",AccountName:"张三",Amount:29,Currency:"CNY",Reason:"会员奖励"}
 if _,err:=n.CreateTransfer(context.Background(),order);err==nil{t.Fatal("transfer below CNY 0.30 must be rejected")}
}
