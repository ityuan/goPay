import assert from 'node:assert/strict'
import test from 'node:test'
import { adminViews, merchantViews } from '../src/shared/operations.ts'

test('admin order entries share a business-order aggregate and preserve cursor pagination', () => {
  assert.equal(adminViews.bizorders, adminViews.payorders)
  assert.equal(adminViews.payorders.action, 'payment-order.list')
  assert.equal(adminViews.payorders.detail?.rowKey, 'biz_no')
  assert.equal(adminViews.payorders.paged, true)
  for (const key of ['amount', 'fee_amount', 'merchant_name', 'order_numbers', 'payment_channel', 'status', 'created_at'])
    assert.ok(adminViews.payorders.columns.some(column => column.key === key))
})
test('merchant unified orders use scoped read endpoints without merchant ID input', () => {
  for (const key of ['orders', 'payments']) {
    assert.equal(merchantViews[key].action, '/open/v1/payment-orders')
    assert.equal(merchantViews[key].detail?.action, '/open/v1/payment-order')
    assert.equal(merchantViews[key].detail?.param, 'biz_no')
    assert.ok(!merchantViews[key].filters?.some(filter => filter.key === 'merchant_id'))
  }
})
