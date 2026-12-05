export type PaymentPresentation = {
  status: string
  presentation_type?: string
  presentation?: string
}

// Keep the original signed URL intact when displaying, copying and opening it.
export function trustedPaymentRedirect(value: unknown): string {
  if (typeof value !== 'string' || !value) return ''
  try {
    const url = new URL(value)
    if (
      url.protocol !== 'https:' ||
      url.username ||
      url.password ||
      (url.port && url.port !== '443') ||
      !['wx.tenpay.com', 'openapi.alipay.com', 'openapi.alipaydev.com'].includes(url.hostname)
    )
      return ''
    return value
  } catch {
    return ''
  }
}

export function cashierPaymentLinks(payment: PaymentPresentation | null, available: boolean) {
  if (!available || payment?.status !== 'PAYING') return { qr: '', redirect: '' }
  if (payment.presentation_type === 'qr') return { qr: payment.presentation ?? '', redirect: '' }
  if (payment.presentation_type === 'redirect') {
    const redirect = trustedPaymentRedirect(payment.presentation)
    return { qr: redirect, redirect }
  }
  // APP and JSAPI presentations are SDK arguments rather than scannable URLs.
  return { qr: '', redirect: '' }
}
