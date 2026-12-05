package channel

import (
	"context"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

type ChannelStatsQuery struct {
	ChannelID    uint64 `json:"channel_id"`
	MerchantID   uint64 `json:"merchant_id"`
	PlatformOnly bool   `json:"platform_only"`
	FromDate     string `json:"from_date"`
	ToDate       string `json:"to_date"`
}
type ChannelDailyStats struct {
	Date          time.Time `json:"stat_date"`
	ChannelID     uint64    `json:"channel_id"`
	MerchantID    uint64    `json:"merchant_id"`
	SuccessAmount int64     `json:"success_amount"`
	SuccessCount  int64     `json:"success_count"`
	OrderCount    int64     `json:"order_count"`
}
type ChannelPendingStats struct {
	ChannelID     uint64 `json:"channel_id"`
	MerchantID    uint64 `json:"merchant_id"`
	PendingAmount int64  `json:"pending_amount"`
	PendingCount  int64  `json:"pending_count"`
}
type ChannelStatsResponse struct {
	Daily   []ChannelDailyStats   `json:"daily"`
	Pending []ChannelPendingStats `json:"pending"`
}

func parseChannelStatsRange(q ChannelStatsQuery, now time.Time) (time.Time, time.Time, error) {
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := dayStart.AddDate(0, 0, -29)
	to := dayStart.AddDate(0, 0, 1)
	var err error
	if q.FromDate != "" {
		from, err = time.ParseInLocation("2006-01-02", q.FromDate, now.Location())
		if err != nil {
			return time.Time{}, time.Time{}, rpcwire.Bad("invalid from_date")
		}
	}
	if q.ToDate != "" {
		d, e := time.ParseInLocation("2006-01-02", q.ToDate, now.Location())
		if e != nil {
			return time.Time{}, time.Time{}, rpcwire.Bad("invalid to_date")
		}
		to = d.AddDate(0, 0, 1)
	}
	if !to.After(from) || to.Sub(from) > 90*24*time.Hour {
		return time.Time{}, time.Time{}, rpcwire.Bad("channel statistics range must be 1 to 90 days")
	}
	return from, to, nil
}

func (s Service) stats(ctx context.Context, raw []byte) (any, error) {
	var q ChannelStatsQuery
	if err := rpcwire.Decode(raw, &q); err != nil {
		return nil, err
	}
	if q.PlatformOnly && q.MerchantID != 0 {
		return nil, rpcwire.Bad("platform_only cannot be combined with merchant_id")
	}
	zone, err := s.businessZone(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := parseChannelStatsRange(q, time.Now().In(zone))
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT stat_date,channel_id,merchant_id,success_amount,success_count,order_count
 FROM channel_daily_quota
 WHERE stat_date>=? AND stat_date<? AND (?=0 OR channel_id=?) AND (?=0 OR merchant_id=?) AND (?=FALSE OR merchant_id=0)
 ORDER BY stat_date DESC,channel_id,merchant_id LIMIT 10000`,
		from.Format("2006-01-02"), to.Format("2006-01-02"), q.ChannelID, q.ChannelID, q.MerchantID, q.MerchantID, q.PlatformOnly)
	if err != nil {
		return nil, err
	}
	daily := []ChannelDailyStats{}
	for rows.Next() {
		var v ChannelDailyStats
		if err = rows.Scan(&v.Date, &v.ChannelID, &v.MerchantID, &v.SuccessAmount, &v.SuccessCount, &v.OrderCount); err != nil {
			rows.Close()
			return nil, err
		}
		daily = append(daily, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	pendingRows, err := s.DB.QueryContext(ctx, `SELECT channel_id,merchant_id,pending_amount,pending_count FROM channel_pending_quota
 WHERE (?=0 OR channel_id=?) AND (?=0 OR merchant_id=?) AND (?=FALSE OR merchant_id=0) ORDER BY channel_id,merchant_id LIMIT 5000`, q.ChannelID, q.ChannelID, q.MerchantID, q.MerchantID, q.PlatformOnly)
	if err != nil {
		return nil, err
	}
	defer pendingRows.Close()
	pending := []ChannelPendingStats{}
	for pendingRows.Next() {
		var v ChannelPendingStats
		if err = pendingRows.Scan(&v.ChannelID, &v.MerchantID, &v.PendingAmount, &v.PendingCount); err != nil {
			return nil, err
		}
		pending = append(pending, v)
	}
	if err = pendingRows.Err(); err != nil {
		return nil, err
	}
	return ChannelStatsResponse{Daily: daily, Pending: pending}, nil
}
