import type { Row } from './operations'
export function exactMoney(value: unknown): string {
  if (
    (typeof value === 'number' && !Number.isSafeInteger(value)) ||
    !/^-?\d+$/.test(String(value ?? ''))
  )
    return '—'
  const n = BigInt(String(value)),
    a = n < 0n ? -n : n
  return `${n < 0n ? '-' : ''}¥${(a / 100n).toLocaleString('zh-CN')}.${String(a % 100n).padStart(2, '0')}`
}
export function ratio(n: unknown, d: unknown): string {
  try {
    const a = BigInt(String(n)),
      b = BigInt(String(d))
    if (b <= 0n) return '—'
    const p = (a * 10000n + b / 2n) / b
    return `${p / 100n}.${String(p % 100n).padStart(2, '0')}%`
  } catch {
    return '—'
  }
}
export function comparison(
  current: unknown,
  previous: unknown
): { text: string; direction: string } {
  try {
    const a = BigInt(String(current)),
      b = BigInt(String(previous))
    if (b === 0n)
      return { text: a === 0n ? '与上期持平' : '上期为零，暂无可比增幅', direction: 'neutral' }
    const delta = a - b
    const absolute = delta < 0n ? -delta : delta
    const p = (absolute * 1000n + b / 2n) / b
    return {
      text: delta === 0n ? '与上期持平' : `${delta > 0n ? '+' : '−'}${p / 10n}.${p % 10n}%`,
      direction: delta > 0n ? 'up' : delta < 0n ? 'down' : 'neutral'
    }
  } catch {
    return { text: '暂无可比数据', direction: 'neutral' }
  }
}
export function beijingDate(date = new Date()): string {
  return new Date(date.getTime() + 8 * 3600000).toISOString().slice(0, 10)
}
export function presetDates(
  preset: string,
  now = new Date()
): { from_date: string; to_date: string } {
  const day = new Date(beijingDate(now) + 'T00:00:00Z'),
    end = new Date(day)
  if (preset === 'yesterday') {
    day.setUTCDate(day.getUTCDate() - 1)
    end.setUTCDate(end.getUTCDate() - 1)
  } else if (preset === 'week') day.setUTCDate(day.getUTCDate() - 6)
  else if (preset === 'month') day.setUTCDate(day.getUTCDate() - 29)
  return { from_date: day.toISOString().slice(0, 10), to_date: end.toISOString().slice(0, 10) }
}
export type TrendPoint = {
  label: string
  currentAmount: string
  previousAmount: string
  currentCount: number
  previousCount: number
}
export function trendPoints(data: Row | null): TrendPoint[] {
  if (!data?.start || !data?.end || !data?.previous_start) return []
  const step = data.hourly ? 3600000 : 86400000,
    start = Date.parse(data.start),
    end = Date.parse(data.end),
    previous = Date.parse(data.previous_start)
  if (!Number.isFinite(start) || !Number.isFinite(end) || !Number.isFinite(previous)) return []
  const key = (ms: number) =>
    new Date(ms + 8 * 3600000)
      .toISOString()
      .slice(0, data.hourly ? 13 : 10)
      .replace('T', ' ') + (data.hourly ? ':00' : '')
  const current = new Map<string, Row>((data.trend ?? []).map((r: Row) => [r.bucket, r])),
    prior = new Map<string, Row>((data.previous_trend ?? []).map((r: Row) => [r.bucket, r]))
  const result: TrendPoint[] = []
  for (let time = start, i = 0; time < end && i < 2160; time += step, i++) {
    const a = current.get(key(time)),
      b = prior.get(key(previous + i * step)),
      label = key(time)
    result.push({
      label: data.hourly ? label.slice(11) : label.slice(5),
      currentAmount: String(a?.amount ?? '0'),
      previousAmount: String(b?.amount ?? '0'),
      currentCount: Number(a?.count ?? 0),
      previousCount: Number(b?.count ?? 0)
    })
  }
  return result
}
export function dashboardNav(page: string, params: Record<string, unknown> = {}): string {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params))
    if (value !== null && value !== undefined && value !== '') query.set(key, String(value))
  return page + (query.size ? '?' + query.toString() : '')
}
export function navigationFilters(hash = location.hash): Record<string, string> {
  const result: Record<string, string> = {}
  new URLSearchParams(hash.split('?')[1] ?? '').forEach((value, key) => {
    result[key] = value
  })
  return result
}
