import test from 'node:test'
import assert from 'node:assert/strict'
import {
  exactMoney,
  ratio,
  comparison,
  presetDates,
  trendPoints,
  dashboardNav,
  navigationFilters
} from '../src/shared/dashboardModel.ts'
import { parseLocation } from '../src/route.ts'
test('dashboard exact amounts and honest zero comparisons', () => {
  assert.equal(exactMoney('900719925474099301'), '¥9,007,199,254,740,993.01')
  assert.equal(exactMoney(-1), '-¥0.01')
  assert.equal(exactMoney(Number.MAX_SAFE_INTEGER + 1), '—')
  assert.equal(ratio(0, 0), '—')
  assert.equal(ratio(1, 3), '33.33%')
  assert.equal(comparison('1', '0').direction, 'neutral')
  assert.equal(comparison('0', '0').text, '与上期持平')
  assert.equal(comparison('90', '100').text, '−10.0%')
})
test('Shanghai dates, empty buckets and same-progress previous series', () => {
  const now = new Date('2026-12-04T16:30:00Z')
  assert.deepEqual(presetDates('today', now), { from_date: '2026-12-05', to_date: '2026-12-05' })
  assert.equal(presetDates('week', now).from_date, '2026-11-29')
  const rows = trendPoints({
    hourly: true,
    start: '2026-12-04T16:00:00Z',
    end: '2026-12-04T17:30:00Z',
    previous_start: '2026-12-03T16:00:00Z',
    trend: [{ bucket: '2026-12-05 01:00', amount: '2', count: 1 }],
    previous_trend: [{ bucket: '2026-12-04 00:00', amount: '4', count: 2 }]
  })
  assert.equal(rows.length, 2)
  assert.equal(rows[0].currentAmount, '0')
  assert.equal(rows[0].previousAmount, '4')
  assert.equal(rows[1].currentAmount, '2')
  assert.equal(rows[1].label, '01:00')
})
test('dashboard drilldown preserves page and encoded scope', () => {
  const hash =
    '#/merchant/' +
    dashboardNav('payments', {
      status: 'SUCCESS',
      timezone: 'Asia/Shanghai',
      from_date: '2026-12-05'
    })
  assert.equal(parseLocation('/merchant/', hash).page, 'payments')
  assert.equal(navigationFilters(hash).timezone, 'Asia/Shanghai')
  assert.equal(navigationFilters(hash).status, 'SUCCESS')
})
