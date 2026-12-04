import assert from 'node:assert/strict'
import test from 'node:test'
import { buildTransferPayload, createTransferSubmissionGate } from '../src/components/transferForm.ts'

const validDraft = {
  merchantTransferNo: 'MERCHANT_TRANSFER_001',
  beneficiaryRef: 'BENEFICIARY_001',
  amount: '12.34',
  reason: '佣金结算',
  activeBeneficiaryRefs: ['BENEFICIARY_001'],
}

test('transfer form converts decimal yuan to exact integer cents', () => {
  assert.equal(buildTransferPayload(validDraft).amount, 1234)
  assert.equal(buildTransferPayload({ ...validDraft, amount: '12' }).amount, 1200)
  assert.equal(buildTransferPayload({ ...validDraft, amount: '0.01' }).amount, 1)
})

test('transfer form trims user input and emits only the normalized API payload', () => {
  assert.deepEqual(buildTransferPayload({
    ...validDraft,
    merchantTransferNo: '  MERCHANT_TRANSFER_001 ',
    beneficiaryRef: ' BENEFICIARY_001 ',
    reason: '  佣金结算  ',
  }), {
    merchant_transfer_no: 'MERCHANT_TRANSFER_001',
    beneficiary_ref: 'BENEFICIARY_001',
    amount: 1234,
    currency: 'CNY',
    reason: '佣金结算',
  })
})

test('transfer form rejects malformed identifiers and inactive beneficiaries', () => {
  assert.throws(() => buildTransferPayload({ ...validDraft, merchantTransferNo: '../transfer' }), /申请号/)
  assert.throws(() => buildTransferPayload({ ...validDraft, beneficiaryRef: 'REVOKED' }), /有效且已启用/)
})

test('transfer form rejects zero, negative, excessive precision and unsafe amounts', () => {
  for (const amount of ['0', '0.00', '-1', '1.234', '1e2', '01.00', '90071992547409.92']) {
    assert.throws(() => buildTransferPayload({ ...validDraft, amount }), undefined, amount)
  }
})

test('transfer form requires a non-empty bounded reason', () => {
  assert.throws(() => buildTransferPayload({ ...validDraft, reason: '  ' }), /申请原因/)
  assert.throws(() => buildTransferPayload({ ...validDraft, reason: 'x'.repeat(257) }), /申请原因/)
})

test('transfer submit gate rejects duplicate clicks while a request is in flight', () => {
  const gate = createTransferSubmissionGate()
  assert.equal(gate.tryEnter(), true)
  assert.equal(gate.tryEnter(), false)
  gate.leave()
  assert.equal(gate.tryEnter(), true)
  gate.leave()
  assert.equal(gate.tryEnter(), true, 'a failed request can be retried with the original idempotency payload')
  gate.leave()
})
