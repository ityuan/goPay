<script setup lang="ts">
import { useOperationMessages } from './operationMessages'
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NEmpty,
  NInput,
  NModal,
  NSpace,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import {
  cell,
  money,
  statusLabel,
  statusType,
  type Loader,
  type View,
  type Row
} from './operations'
import { isStatusField } from './operations'
import { merchantLabel } from './merchantDisplay'
import { channelStatsQuery,channelStatsRecord } from './channelStats'
import RecordDetails from './RecordDetails.vue'
import OverflowPopover from './OverflowPopover.vue'
import type { RefundRequest } from '../merchant/hmac'
import RefundOrderDetail from './RefundOrderDetail.vue'
import PaymentOrderDetail from './PaymentOrderDetail.vue'
import EntitySelect from './EntitySelect.vue'
import SettlementLines from '../components/SettlementLines.vue'
import TradeAudit from '../components/TradeAudit.vue'
import ExceptionCase from '../components/ExceptionCase.vue'
import { navigationFilters } from './dashboardModel'
const nav=ref(navigationFilters())
const feedback = useOperationMessages()
const props = defineProps<{
  view: View
  load: Loader
  canRetry?: boolean
  canRefund?: boolean
  portalMode?: boolean
  submitRefund?: (payload: RefundRequest, reauth?: { password: string; factor: string }) => Promise<unknown>
  canQuery?: boolean
  canManageException?: boolean
}>()
const rows = ref<Row[]>([]),
  values = ref<Record<string, string>>({}),
  search = ref(''),
  loading = ref(false),
  error = ref(''),
  attempted = ref(false),
  next = ref<Row | null>(null),
  cursor = ref<Row>({}),
  history = ref<Row[]>([])
const drawer = ref(false),
  selectedRow = ref<Row | null>(null),
  detail = ref<unknown>(null),
  detailBusy = ref(false),
  detailError = ref(''),
  retry = ref<Row | null>(null),
  reason = ref(''),
  retryBusy = ref(false),
  retryError = ref(''),
  retryKey = ref('')
let loadId = 0,
  detailId = 0,
  disposed = false
const loadOptions: Loader = (action, body) => props.load(action, body)
const unifiedPayment = computed(() => ['payment-order.list','/open/v1/payment-orders'].includes(props.view.action))
const statusContext=computed(()=>props.view.action==='quota.reservations'?'quota':['notify.list','/open/v1/notifications'].includes(props.view.action)?'notify':'')
const stateText=(value:unknown)=>statusLabel(value,statusContext.value)
const channelStatsView=computed(()=>props.view.action==='channel.stats')
const refundView = computed(() => ['refund.list','/open/v1/refunds'].includes(props.view.action))
const width = () => Math.min(unifiedPayment.value || refundView.value ? 1080 : 760, window.innerWidth)
for (const f of props.view.filters ?? []) values.value[f.key] = nav.value[f.key] ?? f.initial ?? ''
const requiredMissing = computed(
  () => !!props.view.filters?.some(f => f.required && !String(values.value[f.key] ?? '').trim())
)
const filtered = computed(() =>
  rows.value.filter(
    r =>
      !search.value || JSON.stringify(r).toLowerCase().includes(search.value.trim().toLowerCase())
  )
)
function payload() {
  const out: Record<string, unknown> = {}
  for (const f of props.view.filters ?? []) {
    const v = String(values.value[f.key] ?? '').trim()
    if (!v) continue
    if (f.type === 'number') {
      const n = Number(v)
      if (!/^\d+$/.test(v) || !Number.isSafeInteger(n) || n <= 0)
        throw Error(f.label + ' 必须为正整数')
      out[f.key] = n
    } else out[f.key] = v
  }
  for(const key of ["timezone","time_basis","status_group","event_type"]) if(nav.value[key]) out[key]=nav.value[key]
  if (props.view.paged) {
    out.limit = 50
    Object.assign(out, cursor.value)
  }
  return channelStatsView.value ? channelStatsQuery(out) : out
}
async function load(reset = false) {
  if (reset) {
    cursor.value = {}
    history.value = []
  }
  const id = ++loadId
  if (requiredMissing.value) {
    rows.value = []
    next.value = null
    attempted.value = false
    loading.value = false
    return
  }
  loading.value = true
  error.value = ''
  attempted.value = true
  rows.value = []
  next.value = null
  try {
    const data = (await props.load(props.view.action, payload())) as any
    if (disposed || id !== loadId) return
    const selected = props.view.shape
      ? data?.[props.view.shape]
      : props.view.paged
        ? data?.items
        : data
    if (!Array.isArray(selected)) throw Error('服务端返回的数据格式不符合页面约定')
    rows.value = channelStatsView.value ? selected.map(channelStatsRecord) : selected
    if (props.view.paged && data.has_more && data.next_created_at && data.next_no)
      next.value = { before_created_at: data.next_created_at, before_no: data.next_no }
  } catch (e) {
    if (!disposed && id === loadId) { error.value = (e as Error).message; feedback.error(error.value) }
  } finally {
    if (!disposed && id === loadId) loading.value = false
  }
}
function reset() {
  nav.value={}
  for (const f of props.view.filters ?? []) values.value[f.key] = f.initial ?? ''
  search.value = ''
  void load(true)
}
function nextPage() {
  if (!next.value || loading.value) return
  history.value.push({ ...cursor.value })
  cursor.value = { ...next.value }
  void load()
}
function prevPage() {
  if (!history.value.length || loading.value) return
  cursor.value = history.value.pop() ?? {}
  void load()
}
async function openDetail(r: Row) {
  drawer.value = true
  selectedRow.value = r
  detail.value = r
  detailError.value = ''
  const id = ++detailId,
    d = props.view.detail
  if (!d) {
    detailBusy.value = false
    return
  }
  detailBusy.value = true
  try {
    const res = await props.load(
      d.action.endsWith('/') ? d.action + encodeURIComponent(String(r[d.rowKey])) : d.action,
      d.action.endsWith('/') ? {} : { [d.param]: r[d.rowKey] }
    )
    if (!disposed && id === detailId) detail.value = res
  } catch (e) {
    if (!disposed && id === detailId) { detailError.value = (e as Error).message; feedback.error(detailError.value) }
  } finally {
    if (!disposed && id === detailId) detailBusy.value = false
  }
}
async function refreshPaymentDetail() {
  if (selectedRow.value) await openDetail(selectedRow.value)
  await load(true)
}
function startRetry(r: Row) {
  retry.value = r
  reason.value = ''
  retryError.value = ''
  retryKey.value = Array.from(crypto.getRandomValues(new Uint8Array(18)), n =>
    n.toString(16).padStart(2, '0')
  ).join('')
}
async function submitRetry() {
  if (!retry.value || retryBusy.value || !reason.value.trim()) return
  retryBusy.value = true
  retryError.value = ''
  try {
    await props.load('notify.retry', {
      event_id: retry.value.event_id,
      request_key: retryKey.value,
      reason: reason.value.trim()
    })
    feedback.success('通知重试请求已提交')
    retry.value = null
    await load(true)
  } catch (e) {
    retryError.value = (e as Error).message
  } finally {
    retryBusy.value = false
  }
}
const paymentColumnWidths: Record<string, number> = {
  amount: 104, fee_amount: 104, merchant_name: 164, order_numbers: 336,
  payment_channel: 180, status: 100, created_at: 178
}
const tableScrollWidth = computed(() => unifiedPayment.value
  ? props.view.columns.reduce((total, column) => total + (paymentColumnWidths[column.key] ?? 140), 88)
  : Math.max(700, props.view.columns.length * 150 + 100))
const clipped = (text: unknown, maxWidth?: string, monospace = false) =>
  h(OverflowPopover, { text: cell(text), maxWidth, monospace })
function renderPaymentCell(key: string, r: Row) {
  if (key === 'amount' || key === 'fee_amount')
    return clipped(key === 'fee_amount' && r.fee_amount == null ? '待确定' : money(r[key]))
  if (key === 'merchant_name') return clipped(merchantLabel(r), '10em')
  if (key === 'created_at') return clipped(new Date(r.created_at).toLocaleString('zh-CN', { hour12: false }))
  if (key === 'order_numbers') return h('div', { style: 'display:flex;flex-direction:column;gap:4px;line-height:1.8;min-width:0' },
    [['支付', r.pay_no || '待发起'], ['商户', r.merchant_order_no], ['渠道', r.channel_trade_no || '—']].map(([label, value]) =>
      h('div', { style: 'display:flex;align-items:center;gap:6px;min-width:0;font-size:12px' }, [
        h(NTag, {
          size: 'small', round: true, bordered: false, style: 'flex:none',
          type: label === '支付' ? 'success' : label === '商户' ? 'info' : 'warning'
        }, () => label),
        h('div', { style: 'flex:1;min-width:0' }, [clipped(value, '35ch', true)])
      ])))
  if (key === 'payment_channel') return h('div', {}, [
    clipped(r.channel_name || (r.channel_id ? '通道名称暂不可用' : '待路由')),
    clipped(({ alipay: '支付宝', wechat: '微信支付', cashier: '收银台待选择' } as Record<string,string>)[r.payment_method] ?? r.payment_method)
  ])
  if (key === 'status') return h(NTag, { type: statusType(r.status), size: 'small' }, () => stateText(r.status))
  return clipped(r[key])
}
const columns = computed<DataTableColumns<Row>>(() => [
  ...props.view.columns.map(c => ({
    title: c.label,
    key: c.key,
    ...(unifiedPayment.value
      ? { width: paymentColumnWidths[c.key], minWidth: paymentColumnWidths[c.key], maxWidth: paymentColumnWidths[c.key] }
      : { minWidth: 140, ellipsis: { tooltip: true } }),
    render: (r: Row) => unifiedPayment.value ? renderPaymentCell(c.key, r)
      : (c.status || isStatusField(c.key)) ? h(NTag, { type: statusType(r[c.key]), size: 'small' }, () => stateText(r[c.key]))
      : ['merchant_id','MerchantID'].includes(c.key) ? merchantLabel(r) : c.money ? money(r[c.key]) : c.key === 'channel_id' ? (r.channel_name || '通道名称暂不可用') : cell(r[c.key])
  })),
  {
    title: '操作',
    key: 'operations',
    width: props.canRetry && props.view.write === 'notify' ? 140 : 88,
    fixed: 'right',
    render: (r: Row) =>
      h(NSpace, { size: 12 }, () => [
        h(NButton, { text: true, type: 'primary', onClick: () => openDetail(r) }, () => '详情'),
        ...(props.canRetry && props.view.write === 'notify' && r.state === 'EXHAUSTED'
          ? [
              h(
                NButton,
                { text: true, type: 'warning', onClick: () => startRetry(r) },
                () => '重试'
              )
            ]
          : [])
      ])
  }
])
const detailRow = computed<Row | null>(() =>
  detail.value && typeof detail.value === 'object' && !Array.isArray(detail.value)
    ? (detail.value as Row)
    : null
)
const timeline = computed(() => {
  const r = detailRow.value
  if (!r || !['payorder.get', 'refund.get'].includes(props.view.detail?.action ?? '')) return []
  return [
    { name: '创建记录', at: r.created_at },
    { name: '可信支付成功时间', at: r.paid_at },
    { name: '最后更新 · ' + stateText(r.status), at: r.updated_at }
  ]
    .filter(x => x.at)
    .sort((a, b) => String(a.at).localeCompare(String(b.at)))
})
const detailFields = computed<[string, unknown][]>(() =>
  Array.isArray(detail.value)
    ? [['明细', detail.value]]
    : detail.value && typeof detail.value === 'object'
      ? Object.entries(detail.value)
      : []
)
onMounted(() => { void load(true);if(unifiedPayment.value&&nav.value.biz_no)void openDetail({biz_no:nav.value.biz_no}) })
onUnmounted(() => {
  disposed = true
  loadId++
  detailId++
})
</script>
<template>
  <section class="surface-card">
<p v-if="nav.timezone" class="dashboard-list-context">看板筛选 · 北京时间 · {{ nav.time_basis==='success'?'按成功时间':nav.event_type?'按记账发生时间':'按创建时间' }}{{ nav.event_type==='payment.success'?' · 支付成功记账':'' }}</p><p v-if="nav.status_group==='processing'">仅展示处理中退款（含待创建、结果待确认和上游已成功待记账）。</p>
    <form class="filterbar" @submit.prevent="load(true)">
      <div v-for="f in view.filters ?? []" :key="f.key" class="filter-field">
        <label :for="'filter-' + f.key">{{ f.key === 'merchant_id' ? '商户' : f.key === 'channel_id' ? '通道' : f.label }}{{ f.required ? ' *' : '' }}</label
        ><EntitySelect
          v-if="f.key === 'merchant_id' || f.key === 'channel_id'"
          :id="'filter-' + f.key"
          :value="values[f.key] ? Number(values[f.key]) : null"
          :kind="f.key === 'merchant_id' ? 'merchant' : 'channel'"
          :load="loadOptions"
          :action="view.action.startsWith('/open/') ? '/open/v1/collection-channels' : undefined"
          :placeholder="channelStatsView && f.key === 'merchant_id' ? '平台汇总（选择商户查看明细）' : f.required ? '请选择' + (f.key === 'merchant_id' ? '商户' : '通道') : undefined"
          @update:value="value => values[f.key] = value === null ? '' : String(value)"
        /><select v-else-if="f.type === 'status'" :id="'filter-' + f.key" v-model="values[f.key]">
          <option value="">全部</option>
          <option v-for="s in f.options" :key="s" :value="s">{{ stateText(s) }}</option></select
        ><input
          v-else
          :id="'filter-' + f.key"
          v-model="values[f.key]"
          :type="f.type === 'date' ? 'date' : f.type === 'number' ? 'number' : 'text'"
          :min="f.type === 'number' ? 1 : undefined"
          :required="f.required"
          :placeholder="'输入' + f.label"
        />
      </div>
      <n-button type="primary" attr-type="submit" :loading="loading" :disabled="requiredMissing"
        >查询</n-button
      ><n-button :disabled="loading" @click="reset">重置</n-button>
    </form>
    <n-alert v-if="requiredMissing" type="info" class="page-notice"
      >请输入必填条件后查看数据。</n-alert
    ><n-input
      v-if="attempted && !error"
      v-model:value="search"
      clearable
      placeholder="筛选已加载结果"
      style="max-width: 260px; margin-bottom: 14px"
    /><n-data-table
      v-if="attempted || loading"
      :columns="columns"
      :data="filtered"
      :loading="loading"
      :scroll-x="tableScrollWidth"
      :table-layout="unifiedPayment ? 'fixed' : 'auto'"
      :pagination="false"
      size="small"
      ><template #empty
        ><n-empty :description="error ? '数据加载失败' : '没有符合条件的记录'" /></template
    ></n-data-table>
    <div v-if="attempted" class="table-footer">
      <span
        >当前加载 {{ rows.length }} 条{{ search ? '，筛选后 ' + filtered.length + ' 条' : ''
        }}{{ view.paged ? ' · 服务端游标分页' : ' · 以服务端返回范围为准' }}</span
      ><n-space v-if="view.paged"
        ><n-button size="small" :disabled="!history.length || loading" @click="prevPage"
          >上一页</n-button
        ><n-button size="small" :disabled="!next || loading" @click="nextPage"
          >下一页</n-button
        ></n-space
      >
    </div>
  </section>
  <n-drawer :class="{ 'secondary-drawer': !unifiedPayment && !refundView }" v-model:show="drawer" :width="width()"
    ><n-drawer-content :title="view.title + ' · 详情'" closable
      ><n-empty v-if="detailError" description="详情加载失败，请关闭后重试" />
      <p v-if="detailBusy" class="muted">正在读取详情…</p>
      <PaymentOrderDetail v-if="unifiedPayment && !detailBusy && !detailError && detail" :value="detail as Row" :admin="view.action === 'payment-order.list'" :can-query="canQuery" :can-refund="canRefund" :submit-refund="submitRefund" :portal-mode="portalMode" @changed="refreshPaymentDetail" />
      <RefundOrderDetail v-if="refundView && !detailBusy && !detailError && detail" :key="selectedRow?.refund_no" :value="detail as Row" :load="loadOptions" :admin="view.action === 'refund.list'" @close="drawer = false" />
      <template v-if="!unifiedPayment && !refundView">
      <section v-if="selectedRow" class="detail-summary">
        <h3>记录摘要</h3>
        <dl class="detail-grid">
          <template v-for="c in view.columns" :key="c.key"
            ><dt>{{ c.label }}</dt>
            <dd>
              {{
                c.key === 'channel_id' ? (selectedRow.channel_name || '通道名称暂不可用') : c.money
                  ? money(selectedRow[c.key])
                  : (c.status || isStatusField(c.key))
                    ? stateText(selectedRow[c.key])
                    : cell(selectedRow[c.key])
              }}
            </dd></template
          >
        </dl>
      </section>
      <h3 v-if="view.detail && !detailBusy && !detailError">
        {{ view.write === 'notify' ? '人工重试审计记录' : '服务端详情' }}
      </h3>
      <n-empty
        v-if="Array.isArray(detail) && !detail.length && !detailBusy && !detailError"
        description="暂无明细记录" />
      <RecordDetails v-else-if="!detailBusy && !detailError && detail" :value="detail" :status-context="statusContext" :labels="Object.fromEntries(view.columns.map(c => [c.key,c.label]))" />
      <section v-if="timeline.length && !detailBusy && !detailError" class="detail-summary">
        <h3>已记录的时间线</h3>
        <n-alert type="info" class="page-notice"
          >只展示已持久化时间，不推测未记录的中间状态或回调。</n-alert
        >
        <div v-for="(event, i) in timeline" :key="i" class="fact-timeline">
          <span>● {{ event.name }}</span
          ><span>{{ event.at }}</span>
        </div>
      </section>
      <ExceptionCase
        v-if="drawer && selectedRow && view.action === 'exception.list'"
        :key="selectedRow.event_key"
        :event-key="selectedRow.event_key"
        :can-manage="canManageException"
        :can-query="canQuery"
        @changed="load(true)" /><TradeAudit
        v-if="drawer && selectedRow && view.action === 'payorder.list'"
        :key="selectedRow.pay_no"
        kind="payment"
        :reference="selectedRow.pay_no"
        :can-query="canQuery"
        :payment-status="selectedRow.status" /><TradeAudit
        v-if="drawer && selectedRow && view.action === 'notify.list'"
        :key="selectedRow.event_id"
        kind="notify"
        :reference="selectedRow.event_id" /><SettlementLines
        v-if="
          drawer &&
          view.action === 'ledger.settlement.list' &&
          selectedRow &&
          !detailBusy &&
          !detailError
        "
        :key="selectedRow.batch_no"
        :batch-no="selectedRow.batch_no" />
      </template></n-drawer-content
  ></n-drawer>
  <n-modal class="secondary-dialog"
    :show="!!retry"
    preset="card"
    title="确认重新投递商户通知"
    style="width: min(520px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><n-alert type="warning">仅重新投递该事件，不重新支付或退款。操作将写入审计记录。</n-alert>
    <div class="secondary-summary"><dl><dt>事件编号</dt><dd>{{ retry?.event_id }}</dd><dt>最近投递结果</dt><dd>{{ retry?.last_http_code ?? stateText(retry?.state ?? retry?.status) }}</dd><dt>已尝试次数</dt><dd>{{ retry?.attempts ?? '—' }}</dd></dl></div>
    <n-input
      v-model:value="reason"
      type="textarea"
      :maxlength="256"
      show-count
      placeholder="请输入操作原因"
    /><n-alert v-if="retryError" type="error">{{ retryError }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button :disabled="retryBusy" @click="retry = null">取消</n-button
        ><n-button
          type="primary"
          :disabled="!reason.trim()"
          :loading="retryBusy"
          @click="submitRetry"
          >确认重试</n-button
        ></n-space
      ></template
    ></n-modal
  >
</template>
