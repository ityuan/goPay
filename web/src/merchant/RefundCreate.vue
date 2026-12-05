<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { ref, onUnmounted } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NSpace, NTag } from 'naive-ui'
import { money, statusLabel, statusType, type Loader, type Row } from '../shared/operations'
import type { RefundRequest } from './hmac'
const feedback = useOperationMessages()
const props = defineProps<{
  submit: (
    payload: RefundRequest,
    reauth?: { password: string; factor: string }
  ) => Promise<unknown>
  load: Loader
  portalMode?: boolean
}>()
const emit = defineEmits<{ changed: [] }>()
const show = ref(false),
  merchantOrder = ref(''),
  refundNo = ref(''),
  amount = ref(''),
  reason = ref(''),
  error = ref(''),
  busy = ref(false),
  review = ref<RefundRequest | null>(null),
  receipt = ref<Row | null>(null),
  unknown = ref(false),
  queryBusy = ref(false)
const password = ref(''),
  factor = ref('')
let generation = 0
function open() {
  generation++
  password.value = ''
  factor.value = ''
  merchantOrder.value = ''
  refundNo.value = ''
  amount.value = ''
  reason.value = ''
  error.value = ''
  review.value = null
  receipt.value = null
  unknown.value = false
  show.value = true
}
function validate() {
  const a = merchantOrder.value.trim(),
    r = refundNo.value.trim(),
    value = amount.value.trim(),
    why = reason.value.trim()
  if (!/^[A-Za-z0-9_-]{1,128}$/.test(a) || !/^[A-Za-z0-9_-]{1,128}$/.test(r))
    throw Error('订单号及退款号须为字母、数字、下划线或连字符')
  if (!/^\d+(?:\.\d{1,2})?$/.test(value)) throw Error('金额最多两位小数')
  const [whole, frac = ''] = value.split('.')
  const cents = Number(whole) * 100 + Number(frac.padEnd(2, '0'))
  if (
    !Number.isSafeInteger(cents) ||
    cents <= 0 ||
    !why ||
    new TextEncoder().encode(why).length > 256
  )
    throw Error('请输入有效退款金额和原因（最多 256 字节）')
  return { merchant_order_no: a, merchant_refund_no: r, amount: cents, reason: why }
}
function prepare() {
  if (busy.value) return
  error.value = ''
  try {
    review.value = validate()
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function submit() {
  if (!review.value || busy.value || queryBusy.value) return
  const id = ++generation
  busy.value = true
  error.value = ''
  try {
    const v = await props.submit(review.value, {
      password: password.value,
      factor: factor.value.trim()
    })
    if (id === generation) {
      feedback.info('退款请求已处理，请以查询到的退款状态为准')
      receipt.value = v as Row
      unknown.value = false
      emit('changed')
    }
  } catch (e) {
    if (id === generation) {
      unknown.value = true
      error.value =
        (e as Error).message + '。请求可能已被受理，请先按原退款号查询，不要更换退款号重复申请。'
    }
  } finally {
    password.value = ''
    factor.value = ''
    if (id === generation) busy.value = false
  }
}
async function query() {
  if (!review.value || busy.value || queryBusy.value) return
  const id = ++generation
  queryBusy.value = true
  error.value = ''
  try {
    const v = await props.load('/open/v1/refunds/' + review.value.merchant_refund_no, {})
    if (id === generation) {
      feedback.info('退款请求已处理，请以查询到的退款状态为准')
      receipt.value = v as Row
      unknown.value = false
      emit('changed')
    }
  } catch (e) {
    if (id === generation)
      error.value = (e as Error).message + '；未能确认时仍应保留原退款号与参数。'
  } finally {
    if (id === generation) queryBusy.value = false
  }
}
function close() {
  if (busy.value || queryBusy.value) return
  generation++
  show.value = false
}
onUnmounted(() => {
  generation++
  password.value = ''
  factor.value = ''
})
</script>
<template>
  <section class="surface-card">
    <div class="section-head">
      <div>
        <h3>退款申请</h3>
        <p class="muted">
          仅当前已认证商户；金额上限、状态、并发及幂等由服务端校验。转账须先登记收款账户并经独立复核。
        </p>
      </div>
      <n-button type="primary" @click="open">{{
        portalMode ? '发起退款' : '发起退款（本地联调）'
      }}</n-button>
    </div>
  </section>
  <n-modal class="secondary-dialog"
    :show="show"
    preset="card"
    title="申请退款"
    style="width: min(600px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><n-alert type="warning" class="page-notice"
      >此操作调用真实退款申请 API，不是模拟按钮。{{
        portalMode ? '账号模式需当前密码和已启用的 MFA 验证因素。' : '仅可用于 localhost 测试凭证。'
      }}
      同一退款号及原始参数用于幂等重试。</n-alert
    ><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
    <n-form v-if="!review" label-placement="top"
      ><n-form-item label="原商户订单号" required
        ><n-input v-model:value="merchantOrder" /></n-form-item
      ><n-form-item label="商户退款号（业务唯一）" required
        ><n-input v-model:value="refundNo" /></n-form-item
      ><n-form-item label="退款金额（元）" required
        ><n-input v-model:value="amount" placeholder="例如 10.00" /></n-form-item
      ><n-form-item label="退款原因" required
        ><n-input v-model:value="reason" type="textarea" :maxlength="256" show-count /></n-form-item
    ></n-form>
    <section v-else class="detail-summary">
      <h3>确认请求</h3>
      <dl class="detail-grid">
        <dt>原订单号</dt>
        <dd>{{ review.merchant_order_no }}</dd>
        <dt>商户退款号</dt>
        <dd>{{ review.merchant_refund_no }}</dd>
        <dt>退款金额</dt>
        <dd>{{ money(review.amount) }}</dd>
        <dt>退款原因</dt>
        <dd>{{ review.reason }}</dd>
      </dl>
      <n-form v-if="portalMode && !receipt" label-placement="top"
        ><n-form-item label="当前密码"
          ><n-input v-model:value="password" type="password" :disabled="busy" /></n-form-item
        ><n-form-item label="MFA 验证码 / 恢复码（未启用可留空）"
          ><n-input v-model:value="factor" :disabled="busy" /></n-form-item
      ></n-form>
    </section>
    <section v-if="receipt" class="detail-summary">
      <h3>服务端退款记录</h3>
      <n-tag :type="statusType(receipt.status)">{{ statusLabel(receipt.status) }}</n-tag>
      <dl class="detail-grid">
        <dt>平台退款号</dt>
        <dd>{{ receipt.refund_no }}</dd>
        <dt>商户退款号</dt>
        <dd>{{ receipt.merchant_refund_no }}</dd>
        <dt>申请金额</dt>
        <dd>{{ money(receipt.amount) }}</dd>
      </dl>
      <p class="muted">受理不等于退款成功，最终状态以服务端为准。</p>
    </section>
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy || queryBusy" @click="close">关闭</n-button
        ><n-button v-if="!review" type="primary" @click="prepare">下一步确认</n-button
        ><template v-else
          ><n-button v-if="!receipt && !unknown" :disabled="busy" @click="review = null"
            >返回编辑</n-button
          ><n-button v-if="unknown || receipt" :loading="queryBusy" :disabled="busy" @click="query"
            >查询原退款号</n-button
          ><n-button
            v-if="!receipt"
            type="primary"
            :loading="busy"
            :disabled="queryBusy || (portalMode && !password)"
            @click="submit"
            >{{ unknown ? '按原参数重试' : '确认提交退款' }}</n-button
          ></template
        ></n-space
      ></template
    ></n-modal
  >
</template>
