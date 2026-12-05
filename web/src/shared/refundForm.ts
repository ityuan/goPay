export function refundAmount(value: string, available: number): number {
  const match = /^(0|[1-9][0-9]*)(?:\.([0-9]{1,2}))?$/.exec(value.trim())
  if (!match) throw Error('退款金额最多支持两位小数')
  const minor = BigInt(match[1]) * 100n + BigInt((match[2] ?? '').padEnd(2, '0'))
  if (!Number.isSafeInteger(available) || available < 0 || minor <= 0n || minor > BigInt(available))
    throw Error('退款金额必须大于零，且不能超过可退金额')
  return Number(minor)
}
