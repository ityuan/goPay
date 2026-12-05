package payment

func portalScope(action string) string {
	switch action {
	case "overview", "dashboard":
		return "overview:read"
	case "orders", "payments", "payment-detail", "payment-orders", "payment-order":
		return "orders:read"
	case "refunds", "refund-detail":
		return "refunds:read"
	case "notifications":
		return "notifications:read"
	case "balance", "journals", "payouts":
		return "funds:read"
	case "collection-channels":
		return "channels:read"
	case "refund.create":
		return "refunds:write"
	default:
		return ""
	}
}
