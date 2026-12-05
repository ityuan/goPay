import assert from 'node:assert/strict'
import test from 'node:test'
import { refundAmount } from '../src/shared/refundForm.ts'

test('refund input converts yuan to cents and enforces remaining amount', () => {
  assert.equal(refundAmount('0.01', 1), 1)
  assert.equal(refundAmount(' 19.99 ', 2000), 1999)
  for (const value of ['0', '-1', '0.001', '1e2', '1.', '', '20.01'])
    assert.throws(() => refundAmount(value, 2000))
  assert.throws(() => refundAmount('0.01', 0))
  assert.throws(() => refundAmount('9007199254740992', 2000))
})
