// Tab-scoped sessions survive reloads. Passwords and HMAC secrets are never stored.
export function readSession(area: 'admin' | 'merchant'): string {
  try { return sessionStorage.getItem('gopay.session.' + area) ?? '' } catch { return '' }
}
export function writeSession(area: 'admin' | 'merchant', token: string) {
  try {
    if (token) sessionStorage.setItem('gopay.session.' + area, token)
    else sessionStorage.removeItem('gopay.session.' + area)
  } catch { /* Storage may be unavailable; memory-only login still works. */ }
}
