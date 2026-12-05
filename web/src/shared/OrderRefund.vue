<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui'
import { api } from '../api'
import { money, statusLabel, type Row } from './operations'
import type { RefundRequest } from '../merchant/hmac'
import { refundAmount } from './refundForm'
import { useOperationMessages } from './operationMessages'
const props = defineProps<{
  order: Row
  available: number
  admin?: boolean
  portalMode?: boolean
  submit?: (payload: RefundRequest, reauth?: { password: string; factor: string }) => Promise<unknown>
}>()
const emit = defineEmits<{ changed: [] }>()
const feedback = useOperationMessages()
const show = ref(false), amount = ref(''), reason = ref(''), password = ref(''), factor = ref('')
const busy = ref(false), error = ref(''), pending = ref<RefundRequest | null>(null), receipt = ref<Row | null>(null)
let disposed = false
function open() {
  if (!pending.value || receipt.value) {
    pending.value = null
    receipt.value = null
    error.value = ''
    amount.value = Math.floor(props.available / 100) + '.' + String(props.available % 100).padStart(2, '0')
    reason.value = ''
  }
  password.value = ''
  factor.value = ''
  show.value = true
}
function close() {
  if (busy.value) return
  show.value = false
  password.value = ''
  factor.value = ''
}
async function confirm() {
  if (busy.value || receipt.value) return
  error.value = ''
  try {
    if (!pending.value) {
      const cents = refundAmount(amount.value, props.available)
      const why = reason.value.trim()
      if (!why || new TextEncoder().encode(why).length > 256) throw Error('请输入退款原因（最多 256 字节）')
      if (props.portalMode && !password.value) throw Error('请输入当前密码进行退款认证')
      pending.value = { merchant_order_no: props.order.merchant_order_no, merchant_refund_no: 'RF_' + crypto.randomUUID().replaceAll('-', ''), amount: cents, reason: why }
    }
    if (props.portalMode && !password.value) throw Error('请输入当前密码进行退款认证')
  } catch (e) { error.value = (e as Error).message; return }
  busy.value = true
  try {
    const payload = { ...pending.value! }
    const result = props.admin
      ? await api<Row>('refund.create', { ...payload, merchant_id: props.order.merchant_id, idempotency_key: 'rf_' + payload.merchant_refund_no })
      : await props.submit!(payload, { password: password.value, factor: factor.value.trim() })
    if (disposed) return
    receipt.value = result as Row
    feedback.info('退款申请已受理，最终结果以退款状态为准')
    emit('changed')
  } catch (e) {
    if (!disposed) error.value = (e as Error).message + '；请求结果未确认，重试将沿用原退款号、金额和原因。'
  } finally {
    password.value = ''
    factor.value = ''
    if (!disposed) busy.value = false
  }
}
onUnmounted(() => { disposed = true; password.value = ''; factor.value = '' })
</script>
<template>
  <n-button type="primary" secondary :disabled="available <= 0 && !pending" @click="open">发起退款</n-button>
  <n-modal :show="show" preset="card" title="发起退款" style="width:min(520px,94vw)" :mask-closable="false" :closable="!busy" @close="close">
    <n-alert v-if="error" type="error" style="margin-bottom:16px">{{ error }}</n-alert>
    <n-form label-placement="top">
      <n-form-item label="可退金额"><strong>{{ money(available) }}</strong></n-form-item>
      <n-form-item label="退款金额（元）"><n-input v-model:value="amount" :disabled="busy || !!pending" placeholder="请输入退款金额" /></n-form-item>
      <n-form-item label="退款原因"><n-input v-model:value="reason" type="textarea" :disabled="busy || !!pending" maxlength="256" show-count placeholder="请输入退款原因" /></n-form-item>
      <template v-if="portalMode && !receipt">
        <n-form-item label="当前密码"><n-input v-model:value="password" type="password" :disabled="busy" /></n-form-item>
        <n-form-item label="MFA 验证码 / 恢复码（未启用可留空）"><n-input v-model:value="factor" :disabled="busy" /></n-form-item>
      </template>
    </n-form>
    <p v-if="pending" class="muted">退款申请号：{{ pending.merchant_refund_no }}</p>
    <n-alert v-if="receipt" type="info">申请已受理 · {{ statusLabel(receipt.status) }}。受理不等于退款成功，请在退款列表查询最终结果。</n-alert>
    <template #footer><n-space justify="end">
      <n-button :disabled="busy" @click="close">{{ receipt ? '关闭' : '取消' }}</n-button>
      <n-button v-if="!receipt" type="primary" :loading="busy" @click="confirm">{{ pending ? '重试原退款' : '确认退款' }}</n-button>
    </n-space></template>
  </n-modal>
</template>
