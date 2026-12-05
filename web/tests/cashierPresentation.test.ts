import assert from 'node:assert/strict'
import test from 'node:test'
import {
  cashierPaymentLinks,
  trustedPaymentRedirect
} from '../src/components/cashierPresentation.ts'

test('native payment URI and signed H5 link are preserved exactly in the QR payload', () => {
  const native = 'weixin://wxpay/bizpayurl?pr=test'
  assert.deepEqual(
    cashierPaymentLinks({ status: 'PAYING', presentation_type: 'qr', presentation: native }, true),
    { qr: native, redirect: '' }
  )
  for (const host of ['openapi.alipay.com', 'openapi.alipaydev.com', 'wx.tenpay.com']) {
    const link = `https://${host}/gateway.do?sign=a%2Bb%2Fc%3D&return_url=https%3A%2F%2Fmerchant.example%2Freturn&subject=a+b`
    assert.deepEqual(
      cashierPaymentLinks(
        { status: 'PAYING', presentation_type: 'redirect', presentation: link },
        true
      ),
      { qr: link, redirect: link }
    )
  }
})
test('expired, unavailable and unconfirmed orders never expose their old payment links', () => {
  const payment = {
    status: 'PAYING',
    presentation_type: 'redirect',
    presentation: 'https://openapi.alipay.com/gateway.do?sign=old'
  }
  assert.deepEqual(cashierPaymentLinks(payment, false), { qr: '', redirect: '' })
  for (const status of ['CREATED', 'DISPATCHING', 'UNKNOWN', 'SUCCESS', 'FAILED', 'CLOSED'])
    assert.deepEqual(cashierPaymentLinks({ ...payment, status }, true), { qr: '', redirect: '' })
})
test('redirects reject untrusted domains, credentials, schemes and ports', () => {
  for (const link of [
    'javascript:alert(1)',
    'http://openapi.alipay.com/gateway.do',
    'https://openapi.alipay.com.evil.example/pay',
    'https://evil.example/?next=https://openapi.alipay.com',
    'https://user:password@openapi.alipay.com/pay',
    'https://openapi.alipay.com:8443/pay',
    'invalid'
  ]) {
    assert.equal(trustedPaymentRedirect(link), '')
    assert.deepEqual(
      cashierPaymentLinks(
        { status: 'PAYING', presentation_type: 'redirect', presentation: link },
        true
      ),
      { qr: '', redirect: '' }
    )
  }
})
test('SDK parameter payloads are not presented as payment URL QR codes', () => {
  for (const presentation_type of ['app', 'jsapi'])
    assert.deepEqual(
      cashierPaymentLinks(
        { status: 'PAYING', presentation_type, presentation: '{"signature":"sdk-arguments"}' },
        true
      ),
      { qr: '', redirect: '' }
    )
  assert.deepEqual(cashierPaymentLinks(null, true), { qr: '', redirect: '' })
})
