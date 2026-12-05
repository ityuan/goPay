package trade

import (
	"context"
	"database/sql"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Service struct {
	DB      *sql.DB
	Runtime *Runtime
	Key     []byte
}

func (s Service) Handle(ctx context.Context, c rpcwire.Command) (any, error) {
	switch c.Action {
	case "payment-order.list":
		return s.paymentWorkspaceList(ctx, c.Body)
	case "payment-order.get":
		return s.paymentWorkspaceDetail(ctx, c.Body)
	case "health.ready":
		if e := s.DB.PingContext(ctx); e != nil {
			return nil, status.Error(codes.Unavailable, "database unavailable")
		}
		return map[string]string{"status": "READY"}, nil
	case "provider.callback":
		if s.Runtime == nil {
			return nil, status.Error(codes.Unavailable, "execution unavailable")
		}
		return s.Runtime.Callback(ctx, c.Body)
	case "open.create":
		return s.create(ctx, c.Body)
	case "open.query":
		return s.query(ctx, c.Body)
	case "cashier.select":
		return s.cashierSelect(ctx, c.Body)
	case "refund.create":
		return s.createRefund(ctx, c.Body)
	case "transfer.create":
		return s.transferCreate(ctx, c.Body)
	case "transfer.beneficiary.create":
		return s.transferBeneficiaryCreate(ctx, c.Body)
	case "transfer.beneficiary.list":
		return s.transferBeneficiaryList(ctx, c.Body)
	case "transfer.beneficiary.revoke":
		return s.transferBeneficiaryRevoke(ctx, c.Body)
	case "transfer.list":
		return s.transferList(ctx, c.Body)
	case "transfer.get":
		return s.transferDetail(ctx, c.Body)
	case "transfer.process":
		return s.transferProcess(ctx, c.Body)
	case "refund.query":
		return s.queryRefund(ctx, c.Body)
	case "bizorder.list":
		return s.businessOrderList(ctx, c.Body)
	case "trade.dashboard":
		return s.dashboard(ctx, c.Body)
	case "trade.stats.overview":
		return s.operationsOverview(ctx, c.Body)
	case "bizorder.get":
		return s.businessOrderDetail(ctx, c.Body)
	case "payorder.get":
		return s.paymentOrderDetail(ctx, c.Body)
	case "refund.list":
		return s.refundList(ctx, c.Body)
	case "refund.get":
		return s.adminRefundDetail(ctx, c.Body)
	case "notify.list":
		return s.notifyList(ctx, c.Body)
	case "payorder.events":
		return s.paymentEvents(ctx, c.Body)
	case "payorder.query-audit":
		return s.paymentQueryAudit(ctx, c.Body)
	case "payorder.query-upstream":
		if s.Runtime == nil {
			return nil, status.Error(codes.Unavailable, "execution unavailable")
		}
		return s.Runtime.queryUpstream(ctx, c.Body)
	case "callback.list":
		return s.callbackAudit(ctx, c.Body)
	case "notify.attempts":
		return s.notificationAttempts(ctx, c.Body)
	case "exception.list":
		return s.exceptionList(ctx, c.Body)
	case "exception.get":
		return s.exceptionDetail(ctx, c.Body)
	case "exception.process":
		return s.exceptionProcess(ctx, c.Body)
	case "notify.retry":
		return s.retryNotification(ctx, c.Body)
	case "notify.retry.history":
		return s.notificationRetryHistory(ctx, c.Body)
	case "payorder.list":
		return s.paymentOrderList(ctx, c.Body)
	default:
		return nil, status.Error(codes.Unimplemented, "trade execution not enabled")
	}
}
