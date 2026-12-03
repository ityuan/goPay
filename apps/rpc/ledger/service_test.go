package ledger
import("context";"database/sql";"encoding/json";"fmt";"os";"testing";"time";"github.com/go-sql-driver/mysql";"google.golang.org/grpc/codes";"google.golang.org/grpc/status")
func TestLedgerDoubleEntryRefundSettlementAndReconciliation(t *testing.T){
 dsn:=os.Getenv("GOPAY_TEST_ADMIN_DSN");if dsn==""{t.Skip("disposable MySQL required")}
 cfg,e:=mysql.ParseDSN(dsn);if e!=nil{t.Fatal(e)};cfg.DBName="mpay_ledger"
 db,e:=sql.Open("mysql",cfg.FormatDSN());if e!=nil{t.Fatal(e)};defer db.Close()
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();s:=Service{DB:db};suffix:=fmt.Sprint(time.Now().UnixNano())
 mid:=uint64(time.Now().UnixNano()%1000000000+1000000000);cid:=mid+1;now:=time.Now().UTC()
 p:=PaymentPost{PayNo:"P"+suffix,BizNo:"B"+suffix,MerchantID:mid,ChannelID:cid,Amount:10000,Currency:"CNY",FeeBP:100,ProviderTradeNo:"WX"+suffix,PaidAt:now}
 if _,e=s.postPayment(ctx,p);e!=nil{t.Fatal(e)};if _,e=s.postPayment(ctx,p);e!=nil{t.Fatal("idempotent post",e)}
 var debits,credits int64
 if e=db.QueryRow("SELECT SUM(e.amount*(e.direction='DEBIT')),SUM(e.amount*(e.direction='CREDIT')) FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id WHERE j.pay_no=?",p.PayNo).Scan(&debits,&credits);e!=nil||debits!=credits||debits!=p.Amount{t.Fatal(debits,credits,e)}
 r1:=RefundPost{RefundNo:"R1"+suffix,IdempotencyKey:"refund-idem-1"+suffix,PayNo:p.PayNo,BizNo:p.BizNo,MerchantID:mid,ChannelID:cid,Amount:3000,Currency:"CNY",ProviderRefundNo:"PR1"+suffix,OccurredAt:now.Add(time.Minute)}
 r2:=RefundPost{RefundNo:"R2"+suffix,IdempotencyKey:"refund-idem-2"+suffix,PayNo:p.PayNo,BizNo:p.BizNo,MerchantID:mid,ChannelID:cid,Amount:7000,Currency:"CNY",ProviderRefundNo:"PR2"+suffix,OccurredAt:now.Add(2*time.Minute)}
 if _,e=s.postRefund(ctx,r1);e!=nil{t.Fatal(e)};if _,e=s.postRefund(ctx,r2);e!=nil{t.Fatal(e)};if _,e=s.postRefund(ctx,r2);e!=nil{t.Fatal("refund idempotency",e)}
 var refunded,feeReversed int64
 if e=db.QueryRow("SELECT SUM(amount),SUM(fee_reversed) FROM ledger_refund WHERE pay_no=?",p.PayNo).Scan(&refunded,&feeReversed);e!=nil||refunded!=10000||feeReversed!=100{t.Fatal(refunded,feeReversed,e)}
 // A 100% fee produces no merchant payable entry. Refund lookup must use
 // merchant_id persisted on the journal header, not infer it from an entry.
 pZero:=PaymentPost{PayNo:"PZ"+suffix,BizNo:"BZ"+suffix,MerchantID:mid,ChannelID:cid,Amount:1000,Currency:"CNY",FeeBP:10000,ProviderTradeNo:"WXZ"+suffix,PaidAt:now}
 if _,e=s.postPayment(ctx,pZero);e!=nil{t.Fatal("post fully-fee payment",e)}
 var storedMerchant uint64
 if e=db.QueryRow("SELECT merchant_id FROM ledger_journal WHERE pay_no=? AND event_type='payment.success'",pZero.PayNo).Scan(&storedMerchant);e!=nil||storedMerchant!=mid{t.Fatal("journal merchant identity",storedMerchant,e)}
 var liabilityEntries int
 if e=db.QueryRow("SELECT COUNT(*) FROM ledger_entry e JOIN ledger_journal j ON j.id=e.journal_id JOIN ledger_account a ON a.id=e.account_id WHERE j.pay_no=? AND j.event_type='payment.success' AND a.account_type='LIABILITY'",pZero.PayNo).Scan(&liabilityEntries);e!=nil||liabilityEntries!=0{t.Fatal("expected no merchant payable entry",liabilityEntries,e)}
 rz:=RefundPost{RefundNo:"RZ"+suffix,IdempotencyKey:"refund-idem-zero-"+suffix,PayNo:pZero.PayNo,BizNo:pZero.BizNo,MerchantID:mid,ChannelID:cid,Amount:pZero.Amount,Currency:"CNY",ProviderRefundNo:"PRZ"+suffix,OccurredAt:now.Add(time.Minute)}
 if _,e=s.postRefund(ctx,rz);e!=nil{t.Fatal("refund fully-fee payment",e)}
 p2:=PaymentPost{PayNo:"P2"+suffix,BizNo:"B2"+suffix,MerchantID:mid,ChannelID:cid,Amount:2000,Currency:"CNY",FeeBP:100,ProviderTradeNo:"WX2"+suffix,PaidAt:now}
 if _,e=s.postPayment(ctx,p2);e!=nil{t.Fatal(e)}
 imp:=SettlementImport{BatchNo:"S"+suffix,ChannelID:cid,Currency:"CNY",StatementDate:now,Lines:[]SettlementLine{{ProviderTradeNo:p2.ProviderTradeNo,PayNo:p2.PayNo,Amount:p2.Amount,Currency:p2.Currency}}}
 out,e:=s.importSettlement(ctx,imp);if e!=nil{t.Fatal(e)};if out.(map[string]any)["status"]!="MATCHED"{t.Fatal(out)}
 if _,e=s.postSettlement(ctx,[]byte(`{"batch_no":"S`+suffix+`"}`));e!=nil{t.Fatal(e)}
 rec:=ReconciliationRun{RunNo:"C"+suffix,Source:"provider",StatementDate:now,Lines:[]ReconciliationLine{{ExternalRef:p2.ProviderTradeNo,PayNo:p2.PayNo,Amount:p2.Amount,Currency:p2.Currency},{ExternalRef:"missing"+suffix,PayNo:"missing"+suffix,Amount:100,Currency:"CNY"}}}
 payout:=PayoutPrepare{BatchNo:"MP"+suffix,IdempotencyKey:"payout-idem-"+suffix,MerchantID:mid,Amount:500,Currency:"CNY"}
 payoutRaw,e:=json.Marshal(payout);if e!=nil{t.Fatal(e)}
 if _,e=s.preparePayout(ctx,payoutRaw);e!=nil{t.Fatal("prepare payout",e)}
 if _,e=s.preparePayout(ctx,payoutRaw);e!=nil{t.Fatal("payout idempotency",e)}
 // Multiple outstanding payouts must coexist before either receives a bank reference.
 payout2:=PayoutPrepare{BatchNo:"MP2"+suffix,IdempotencyKey:"payout-idem-2-"+suffix,MerchantID:mid,Amount:100,Currency:"CNY"}
 payout2Raw,e:=json.Marshal(payout2);if e!=nil{t.Fatal(e)}
 if _,e=s.preparePayout(ctx,payout2Raw);e!=nil{t.Fatal("prepare concurrent payout",e)}
 payoutListRaw,e:=json.Marshal(map[string]uint64{"merchant_id":mid});if e!=nil{t.Fatal(e)}
 if _,e=s.listPayouts(ctx,payoutListRaw);e!=nil{t.Fatal("list pending payouts with null bank reference",e)}
 conf:=PayoutConfirm{BatchNo:payout.BatchNo,BankReference:"BANK"+suffix,PaidAt:now.Add(3*time.Minute)}
 confRaw,e:=json.Marshal(conf);if e!=nil{t.Fatal(e)}
 if _,e=s.confirmPayout(ctx,confRaw);e!=nil{t.Fatal("confirm payout",e)}
 if _,e=s.confirmPayout(ctx,confRaw);e!=nil{t.Fatal("idempotent payout confirmation",e)}
 conflicting:=conf;conflicting.BankReference="OTHER"+suffix
 conflictingRaw,e:=json.Marshal(conflicting);if e!=nil{t.Fatal(e)}
 if _,e=s.confirmPayout(ctx,conflictingRaw);status.Code(e)!=codes.AlreadyExists{t.Fatal("conflicting bank reference accepted",e)}
 rec.Lines=append(rec.Lines,ReconciliationLine{ExternalRef:conf.BankReference,Amount:500,Currency:"CNY"})
 rv,e:=s.reconcile(ctx,rec);if e!=nil{t.Fatal(e)};if rv.(map[string]any)["status"]!="MISMATCH"||rv.(map[string]any)["matched_lines"]!=2{t.Fatal(rv)}
}
