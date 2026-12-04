export interface TransferDraft {
  merchantTransferNo: string
  beneficiaryRef: string
  amount: string
  reason: string
  activeBeneficiaryRefs: readonly string[]
}

export interface TransferPayload {
  merchant_transfer_no: string
  beneficiary_ref: string
  amount: number
  currency: 'CNY'
  reason: string
}

export function buildTransferPayload(draft: TransferDraft): TransferPayload {
  const merchantTransferNo = draft.merchantTransferNo.trim()
  const beneficiaryRef = draft.beneficiaryRef.trim()
  const reason = draft.reason.trim()
  if (!/^[A-Za-z0-9_-]{1,128}$/.test(merchantTransferNo)) {
    throw new Error('商户申请号格式无效')
  }
  if (!draft.activeBeneficiaryRefs.includes(beneficiaryRef)) {
    throw new Error('请选择有效且已启用的收款账户')
  }
  if (reason.length === 0 || reason.length > 256) {
    throw new Error('申请原因必须为 1–256 个字符')
  }
  const amountText = draft.amount.trim()
  const match = /^(0|[1-9][0-9]*)(?:\.([0-9]{1,2}))?$/.exec(amountText)
  if (!match) throw new Error('金额最多支持两位小数')
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] ?? '').padEnd(2, '0'))
  if (cents <= 0n || cents > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error('金额超出安全范围或必须大于零')
  }
  return {
    merchant_transfer_no: merchantTransferNo,
    beneficiary_ref: beneficiaryRef,
    amount: Number(cents),
    currency: 'CNY',
    reason,
  }
}

export function createTransferSubmissionGate() {
  let inFlight = false
  return {
    tryEnter(): boolean {
      if (inFlight) return false
      inFlight = true
      return true
    },
    leave(): void {
      inFlight = false
    },
  }
}
