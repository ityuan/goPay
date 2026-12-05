<script setup lang="ts">
import PaymentLinkQr from './PaymentLinkQr.vue'
import { cashierPaymentLinks } from './cashierPresentation'
import CopyButton from '../shared/CopyButton.vue'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NCard, NSpin, NTag, NText } from 'naive-ui'
type Payment = {
  order_no: string
  merchant_order_no: string
  subject: string
  amount: number
  currency: string
  payment_method: string
  payment_scene?: string
  status: string
  expires_at: string
  payment_no?: string
  presentation_type?: string
  presentation?: string
}
const props = defineProps<{ token: string }>()
const methods = ref<{ code: string; name: string; scene: string }[]>([]),
  choosing = ref(false),
  choice = ref(''),
  methodError = ref(''),
  methodsLoading = ref(false),
  methodsLoaded = ref(false)
const order = ref<Payment | null>(null),
  now = ref(Date.now()),
  error = ref(''),
  loading = ref(false),
  denied = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined,
  clock: ReturnType<typeof setInterval> | undefined,
  controller: AbortController | undefined,
  stopped = false
const terminal = computed(() => ['SUCCESS', 'FAILED', 'CLOSED'].includes(order.value?.status ?? ''))
const remaining = computed(() =>
  order.value ? Math.max(0, Math.ceil((Date.parse(order.value.expires_at) - now.value) / 1000)) : 0
)
const expired = computed(
  () =>
    !!order.value && (!Number.isFinite(Date.parse(order.value.expires_at)) || remaining.value === 0)
)
const timeLeft = computed(
  () => Math.floor(remaining.value / 60) + ':' + String(remaining.value % 60).padStart(2, '0')
)
const links = computed(() => cashierPaymentLinks(order.value, !expired.value && !error.value && !denied.value))
const qr = computed(() => links.value.qr)
const redirectUrl = computed(() => links.value.redirect)
const invalidRedirect = computed(() => order.value?.status === 'PAYING' && order.value.presentation_type === 'redirect' && !redirectUrl.value && !expired.value && !error.value)
const viewportWidth = ref(window.innerWidth)
const qrSize = computed(() => Math.max(160, Math.min(320, viewportWidth.value - 100)))
const updateViewport = () => { viewportWidth.value = window.innerWidth }
const jsapiParams = computed(() => {
  if (
    order.value?.status !== 'PAYING' ||
    order.value.presentation_type !== 'jsapi' ||
    !order.value.presentation
  )
    return null
  try {
    return JSON.parse(order.value.presentation) as Record<string, string>
  } catch {
    return null
  }
})
const appParamsReady = computed(
  () =>
    order.value?.status === 'PAYING' &&
    order.value.presentation_type === 'app' &&
    !!order.value.presentation
)
const selectable = computed(
  () =>
    order.value?.payment_method === 'cashier' && order.value.status === 'CREATED' && !expired.value
)
const method = computed(() => {
  const p = order.value
  if (!p) return ''
  if (p.payment_method === 'cashier') return '待选择'
  const scene = p.payment_scene ?? 'NATIVE'
  const names: Record<string, string> = {
    NATIVE: '扫码',
    APP: 'App',
    H5: '手机网页',
    JSAPI: '微信内 JSAPI'
  }
  return (
    (p.payment_method === 'alipay'
      ? '支付宝'
      : p.payment_method === 'wechat'
        ? '微信支付'
        : p.payment_method) +
    ' · ' +
    (names[scene] ?? scene)
  )
})
const statusText = computed(() => {
  const s = order.value?.status
  if (s === 'SUCCESS') return '支付成功'
  if (s === 'FAILED') return '支付失败'
  if (s === 'CLOSED') return '订单已关闭'
  if (expired.value) return '支付时限已到，正在确认最终状态'
  if (s === 'UNKNOWN' || s === 'DISPATCHING') return '正在确认支付状态'
  if (selectable.value) return '请选择支付方式'
  if (s === 'PAYING')
    return qr.value
      ? '请扫码完成支付'
      : redirectUrl.value
        ? '请继续前往支付页面'
        : jsapiParams.value
          ? '请在微信内确认支付'
          : appParamsReady.value
            ? '请在商户 App 内完成支付'
            : '支付处理中，等待可用支付信息'
  return '正在准备支付订单'
})
async function loadMethods() {
  if (methodsLoading.value || !selectable.value) return
  methodsLoading.value = true
  methodError.value = ''
  methods.value = []
  try {
    const r = await fetch('/cashier/v1/methods', {
      headers: { Authorization: 'Cashier ' + props.token },
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error'
    })
    const data = await r.json()
    if (!r.ok) throw Error(data.message ?? '支付方式查询失败')
    if (!stopped) {
      methods.value = data.data ?? []
      methodsLoaded.value = true
    }
  } catch (e) {
    if (!stopped) {
      methodError.value = (e as Error).message
      methodsLoaded.value = true
    }
  } finally {
    methodsLoading.value = false
  }
}
async function selectMethod() {
  if (
    choosing.value ||
    !selectable.value ||
    !methods.value.some(m => m.code + ':' + m.scene === choice.value)
  )
    return
  choosing.value = true
  methodError.value = ''
  try {
    const r = await fetch('/cashier/v1/select', {
      method: 'POST',
      headers: { Authorization: 'Cashier ' + props.token, 'Content-Type': 'application/json' },
      body: JSON.stringify({
        payment_method: choice.value.split(':')[0],
        payment_scene: choice.value.split(':')[1]
      }),
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error'
    })
    const data = await r.json()
    if (!r.ok) throw Error(data.message ?? '支付方式选择失败')
    if (!stopped) order.value = data.data
  } catch (e) {
    if (!stopped) {
      methodError.value = (e as Error).message + '；请刷新订单确认原选择结果。'
      methodsLoaded.value = false
    }
  } finally {
    choosing.value = false
    void refresh()
  }
}
async function launchProviderPage() {
  if (!redirectUrl.value) return
  try {
    window.location.assign(redirectUrl.value)
  } catch (e) {
    methodError.value = (e as Error).message
  }
}
function invokeWechatJSAPI() {
  if (!jsapiParams.value) {
    methodError.value = '微信支付参数无效'
    return
  }
  const bridge = (
    window as Window & {
      WeixinJSBridge?: {
        invoke: (
          name: string,
          args: Record<string, string>,
          cb: (result: Record<string, string>) => void
        ) => void
      }
    }
  ).WeixinJSBridge
  if (!bridge) {
    methodError.value = '请在微信内置浏览器打开此收银台后再发起 JSAPI 支付'
    return
  }
  bridge.invoke('getBrandWCPayRequest', jsapiParams.value, result => {
    const message = result.err_msg ?? ''
    if (message.endsWith(':ok')) methodError.value = '微信已返回支付完成，请等待服务端核验'
    else if (message.endsWith(':cancel')) methodError.value = '已取消支付'
    else methodError.value = '微信支付尚未确认，请刷新服务端状态'
    void refresh()
  })
}
async function refresh() {
  if (stopped || loading.value || choosing.value || denied.value || terminal.value) return
  if (timer) clearTimeout(timer)
  loading.value = true
  controller = new AbortController()
  const timeout = setTimeout(() => controller?.abort(), 8000)
  try {
    const res = await fetch('/cashier/v1/payment', {
      headers: { Authorization: 'Cashier ' + props.token },
      cache: 'no-store',
      credentials: 'omit',
      signal: controller.signal
    })
    if (res.status === 401 || res.status === 404) {
      denied.value = true
      order.value = null
      throw new Error('支付链接无效或已过期')
    }
    if (!res.ok) throw new Error('暂时无法查询订单，请勿重复付款')
    const result = await res.json()
    if (!stopped) {
      order.value = result.data
      error.value = ''
      if (selectable.value && !methodsLoaded.value) void loadMethods()
    }
  } catch (e) {
    if (!stopped)
      error.value =
        (e as Error).message === 'The operation was aborted.'
          ? '查询超时，请勿重复付款'
          : (e as Error).message
  } finally {
    clearTimeout(timeout)
    loading.value = false
    now.value = Date.now()
    if (!stopped && !denied.value && !terminal.value) timer = setTimeout(refresh, 3000)
  }
}
onMounted(() => {
  document.title = 'GoPay 收银台'
  window.addEventListener('resize', updateViewport)
  clock = setInterval(() => (now.value = Date.now()), 1000)
  void refresh()
})
onUnmounted(() => {
  stopped = true
  window.removeEventListener('resize', updateViewport)
  if (timer) clearTimeout(timer)
  if (clock) clearInterval(clock)
  controller?.abort()
})
</script>
<template>
  <main class="cashier-shell">
    <header class="cashier-header">
      <strong>GoPay 收银台</strong><n-text depth="3">安全支付</n-text>
    </header>
    <n-card class="cashier-card" :bordered="false">
      <n-spin :show="loading && !order && !denied">
        <n-alert v-if="error" type="warning" style="margin-bottom: 16px">{{ error }}</n-alert>
        <section v-if="order && (terminal || expired)" class="cashier-outcome">
          <div class="outcome-symbol" :class="order.status==='SUCCESS'?'success':order.status==='FAILED'?'failure':'warning'" aria-hidden="true">{{ order.status==='SUCCESS'?'✓':order.status==='FAILED'?'×':'!' }}</div>
          <h1>{{ order.status==='SUCCESS'?'支付成功':order.status==='FAILED'?'支付失败':order.status==='CLOSED'?'订单已关闭':'支付时间已结束' }}</h1>
          <p class="outcome-description">{{ order.status==='SUCCESS'?'您的订单已支付成功。':order.status==='FAILED'?'服务端已确认本次支付失败，请联系商户处理。':order.status==='CLOSED'?'当前订单已关闭，无法继续支付。':'正在等待服务端确认最终状态，请勿重复付款。' }}</p>
          <n-alert v-if="expired && !terminal" type="warning" style="text-align:left;margin-bottom:20px">倒计时结束不能排除上游已付款，最终结果以可信查单或关单状态为准。</n-alert>
          <section class="outcome-order"><h3>订单信息</h3><dl><dt>商品说明</dt><dd>{{ order.subject }}</dd><dt>商户订单号</dt><dd>{{ order.merchant_order_no }} <CopyButton :value="order.merchant_order_no" /></dd><dt>平台订单号</dt><dd>{{ order.order_no }} <CopyButton :value="order.order_no" /></dd><dt>订单金额</dt><dd class="outcome-amount">{{ order.currency==='CNY'?'¥':order.currency }}{{ (order.amount/100).toFixed(2) }}</dd><dt>有效期至</dt><dd>{{ new Date(order.expires_at).toLocaleString() }}</dd></dl></section>
          <n-button v-if="!terminal && !denied" type="primary" :loading="loading" @click="refresh">刷新支付状态</n-button>
          <p v-else class="secondary-hint">请返回商户页面查看订单或联系客服。</p>
        </section>
        <div v-else-if="order" class="cashier-grid" :class="{ 'cashier-result': terminal || expired }">
          <section class="summary">
            <n-text depth="3">订单金额</n-text>
            <div class="amount">
              {{ order.currency === 'CNY' ? '¥' : order.currency }}
              {{
                Number.isSafeInteger(order.amount) && order.amount >= 0
                  ? (order.amount / 100).toFixed(2)
                  : '—'
              }}
            </div>
            <h2>{{ order.subject }}</h2>
            <p>商户订单号</p>
            <div class="order-no">{{ order.merchant_order_no }}</div>
            <p>平台订单号</p>
            <div class="order-no">{{ order.order_no }}</div>
            <p>支付方式</p>
            <strong>{{ method }}</strong>
            <div v-if="!terminal && !expired" class="expiry">剩余支付时间 {{ timeLeft }}</div>
          </section>
          <section class="pay-panel">
            <n-tag
              :type="
                order.status === 'SUCCESS'
                  ? 'success'
                  : order.status === 'FAILED'
                    ? 'error'
                    : terminal
                      ? 'default'
                      : 'warning'
              "
              >{{ statusText }}</n-tag
            >
            <n-alert v-if="methodError" type="warning">{{ methodError }}</n-alert>
            <div v-if="selectable" class="method-picker">
              <p v-if="methodsLoading">查询可用支付方式…</p>
              <n-button
                v-for="m in methods"
                :key="m.code + ':' + m.scene"
                block
                :type="choice === m.code + ':' + m.scene ? 'primary' : 'default'"
                :disabled="choosing"
                @click="choice = m.code + ':' + m.scene"
                >{{ m.name }} ·
                {{
                  m.scene === 'NATIVE'
                    ? '扫码'
                    : m.scene === 'APP'
                      ? 'App'
                      : m.scene === 'H5'
                        ? '手机网页'
                        : '微信 JSAPI'
                }}</n-button
              >
              <p v-if="methodsLoaded && !methods.length">当前没有符合额度和授权条件的支付方式。</p>
              <n-button :loading="methodsLoading" :disabled="choosing" @click="loadMethods"
                >重新查询</n-button
              ><n-alert type="info"
                >确认后锁定支付方式，不能在已创建支付尝试或结果未知时切换。</n-alert
              ><n-button
                type="primary"
                block
                :loading="choosing"
                :disabled="
                  !choice || loading || !methods.some(m => m.code + ':' + m.scene === choice)
                "
                @click="selectMethod"
                >确认支付方式</n-button
              >
            </div>
            <div v-else-if="qr" class="qr">
              <PaymentLinkQr :value="qr" :size="qrSize" />
              <p>{{ order.payment_method === 'alipay' ? '请使用支付宝扫码' : order.payment_method === 'wechat' ? '请使用微信扫码' : '请使用对应支付客户端扫码' }}{{ redirectUrl ? '，进入手机网页继续支付' : '完成支付' }}</p>
              <n-button v-if="redirectUrl" type="primary" block @click="launchProviderPage">前往安全支付页面</n-button>
            </div>
            <n-alert v-else-if="invalidRedirect" type="warning">支付链接无效，无法展示二维码。请刷新状态或联系商户。</n-alert>
            <div v-else-if="jsapiParams" class="method-picker">
              <n-alert type="info"
                >请在微信内置浏览器使用 JSAPI 支付；客户端回调不作为最终成功凭证。</n-alert
              ><n-button type="primary" block @click="invokeWechatJSAPI">调用微信支付</n-button>
            </div>
            <div v-else-if="appParamsReady" class="method-picker">
              <n-alert type="info"
                >已生成原生 App 支付参数。请由商户 App 通过支付宝或微信官方 SDK
                发起支付；当前浏览器不会伪造 App 支付成功。</n-alert
              >
            </div>
            <div v-else-if="order.status === 'SUCCESS'" class="result-mark success">✓</div>
            <div
              v-else-if="terminal"
              class="result-mark"
              :class="{ failure: order.status === 'FAILED' }"
            >
              {{ order.status === 'FAILED' ? '×' : '!' }}
            </div>
            <div v-else-if="expired" class="result-mark">!</div>
            <div v-else class="wait">
              <n-spin size="large" />
              <p>请勿重复发起支付</p>
            </div>
            <n-alert v-if="expired && !terminal" type="warning"
              >本地倒计时结束不代表上游未付款，正在等待可信查单或关单结果。</n-alert
            >
            <n-alert
              v-else-if="terminal"
              :type="
                order.status === 'SUCCESS'
                  ? 'success'
                  : order.status === 'FAILED'
                    ? 'error'
                    : 'info'
              "
              >{{
                order.status === 'FAILED'
                  ? '服务端已确认支付失败。请联系商户获取下一步处理方式。'
                  : '支付结果以服务端确认状态为准。'
              }}</n-alert
            >
            <n-button v-if="!terminal && !denied" secondary :loading="loading" @click="refresh"
              >刷新支付状态</n-button
            >
          </section>
        </div>
        <div v-else class="empty">
          {{ denied ? '请联系商户获取新的有效支付链接' : '正在加载订单信息' }}
        </div>
      </n-spin>
    </n-card>
    <footer>不在收银台输入银行卡密码或 API 密钥。请勿重复付款。</footer>
  </main>
</template>
<style scoped>
.cashier-outcome{max-width:560px;margin:0 auto;padding:32px 24px;text-align:center}.outcome-symbol{width:64px;height:64px;border-radius:50%;margin:0 auto 20px;font-size:40px;display:grid;place-items:center;background:#fff6df;color:#b77a16}.outcome-symbol.success{background:#e9f8ee;color:#079447}.outcome-symbol.failure{background:#fff0ef;color:#c34545}.cashier-outcome h1{font-size:24px;margin:0 0 12px}.outcome-description{font-size:14px;color:#68796f;margin:0 0 28px}.outcome-order{text-align:left;border:1px solid #e3eae6;border-radius:6px;padding:20px;margin-bottom:24px}.outcome-order h3{font-size:15px;margin:0 0 16px}.outcome-order dl{display:grid;grid-template-columns:110px minmax(0,1fr);gap:12px;font-size:13px;margin:0}.outcome-order dt{color:#68796f}.outcome-order dd{margin:0;overflow-wrap:anywhere}.outcome-amount{font-size:21px;color:#079447;font-weight:650}.cashier-outcome>.n-button{min-width:220px}
@media(max-width:600px){.cashier-outcome{padding:20px 0}.outcome-order{padding:16px}.outcome-order dl{grid-template-columns:90px minmax(0,1fr)}}

.method-picker {
  display: grid;
  gap: 12px;
  width: 100%;
  max-width: 340px;
}
.cashier-shell {
  min-height: 100vh;
  background: #f4f7f5;
  padding: 0 20px 28px;
  box-sizing: border-box;
  color: #172b26;
}
.cashier-header {
  max-width: 980px;
  margin: 0 auto;
  padding: 24px 0;
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.cashier-header strong {
  font-size: 20px;
  color: #079447;
}
.cashier-header strong:before {
  content: 'G';
  display: inline-grid;
  place-items: center;
  background: #079447;
  color: white;
  border-radius: 7px;
  width: 30px;
  height: 30px;
  margin-right: 8px;
}
.cashier-card {
  max-width: 980px;
  margin: 36px auto 20px;
  box-shadow: 0 8px 32px #142b270c;
  border-radius: 14px;
}
.cashier-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 32px;
  padding: 24px;
}
.summary {
  padding: 12px 0;
}
.summary h2 {
  font-size: 19px;
  overflow-wrap: anywhere;
}
.summary p {
  font-size: 13px;
  color: #71817a;
  margin: 24px 0 4px;
}
.amount {
  font-size: 40px;
  font-weight: 700;
  color: #087443;
  margin: 12px 0 20px;
  font-variant-numeric: tabular-nums;
}
.order-no {
  overflow-wrap: anywhere;
  font-family: monospace;
}
.expiry {
  margin-top: 24px;
  color: #71817a;
  font-variant-numeric: tabular-nums;
}
.pay-panel {
  display: flex;
  flex-direction: column;
  gap: 20px;
  align-items: center;
  justify-content: center;
  min-height: 330px;
  border-left: 1px solid #e4ebe6;
  padding-left: 28px;
}
.qr {
  max-width: 100%;
  text-align: center;
}
.qr p,
.wait p {
  font-size: 13px;
  color: #71817a;
}
.result-mark {
  font-size: 48px;
  line-height: 82px;
  width: 82px;
  text-align: center;
  border-radius: 50%;
  background: #fff5e5;
  color: #a66d17;
}
.result-mark.success {
  background: #eaf7ef;
  color: #18a058;
}
.result-mark.failure {
  background: #fff0f0;
  color: #c43737;
}
.wait {
  text-align: center;
  padding: 30px 0;
}
.empty {
  text-align: center;
  padding: 56px 0;
  color: #71817a;
}
footer {
  text-align: center;
  color: #71817a;
  font-size: 12px;
}
@media (max-width: 620px) {
  .cashier-shell {
    padding: 0 12px 20px;
  }
  .cashier-card {
    margin: 8px auto 18px;
  }
  .cashier-grid {
    grid-template-columns: 1fr;
    gap: 18px;
    padding: 4px;
  }
  .summary {
    text-align: center;
  }
  .summary p {
    margin: 12px 0 4px;
  }
  .amount {
    font-size: 34px;
  }
  .pay-panel {
    border-left: 0;
    border-top: 1px solid #e4ebe6;
    padding: 22px 0 0;
    min-height: 280px;
  }
}
.cashier-result {
  grid-template-columns: minmax(0, 540px);
  justify-content: center;
  gap: 12px;
}
.cashier-result .pay-panel {
  grid-row: 1;
  border: 0;
  padding: 12px 0;
  min-height: 0;
  gap: 14px;
}
.cashier-result .summary {
  border: 1px solid #e4e9e6;
  border-radius: 8px;
  padding: 20px;
  text-align: left;
}
.cashier-result .pay-panel :deep(.n-tag) {
  font-size: 16px;
  font-weight: 700;
}
.cashier-result .amount {
  font-size: 30px;
}
</style>
