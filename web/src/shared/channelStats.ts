import type { Row } from './operations'
// Platform counters include merchant counters; never display both as additive rows.
export function channelStatsQuery(filters: Row): Row {
 const { platform_only: _discard, ...query } = filters
 return query.merchant_id ? query : { ...query, platform_only: true }
}
export function channelStatsRecord(row: Row): Row {
 const { merchant_id, ...record } = row
 return { ...record, merchant_name: Number(merchant_id) === 0 ? '平台汇总' : row.merchant_name || '商户名称暂不可用' }
}
