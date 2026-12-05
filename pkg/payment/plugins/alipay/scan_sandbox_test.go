package alipay

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/provider"
)

func TestAlipaySandboxLifecycle(t *testing.T) {
	app := os.Getenv("GOPAY_ALIPAY_SANDBOX_APP_ID")
	seller := os.Getenv("GOPAY_ALIPAY_SANDBOX_SELLER_ID")
	private := os.Getenv("GOPAY_ALIPAY_SANDBOX_PRIVATE_KEY")
	public := os.Getenv("GOPAY_ALIPAY_SANDBOX_PUBLIC_KEY")
	notify := os.Getenv("GOPAY_ALIPAY_SANDBOX_NOTIFY_URL")
	if app == "" || seller == "" || private == "" || public == "" || notify == "" {
		t.Skip("Alipay sandbox credentials not configured")
	}
	key, e := provider.PrivatePEM(private)
	if e != nil {
		t.Fatal(e)
	}
	pub, e := provider.PublicPEM(public)
	if e != nil {
		t.Fatal(e)
	}
	no := fmt.Sprintf("GOPAYSBX%d", time.Now().UnixNano())
	a := Scan{AppID: app, SellerID: seller, NotifyURL: notify, Endpoint: sandboxGateway, PrivateKey: key, AlipayKey: pub}
	order := contract.ScanOrder{PayNo: no, Subject: "GoPay sandbox integration", Amount: 1, Currency: "CNY", ExpiresAt: time.Now().Add(15 * time.Minute)}
	created, e := a.Precreate(context.Background(), order)
	if e != nil {
		t.Fatal(e)
	}
	if created.Status != contract.Paying || created.Presentation == "" {
		t.Fatalf("invalid sandbox create: %+v", created)
	}
	queried, e := a.QueryOrder(t.Context(), order)
	if e != nil {
		t.Fatal(e)
	}
	if queried.Status == contract.Success {
		t.Fatal("unexpected sandbox payment success before buyer action")
	}
	if e = a.CloseOrder(t.Context(), order); e != nil {
		t.Fatal(e)
	}
}
