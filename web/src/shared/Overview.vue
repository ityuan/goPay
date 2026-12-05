<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NEmpty, NSkeleton, NTag, NTooltip } from 'naive-ui'
import EntitySelect from './EntitySelect.vue'
import DashboardTrend from './DashboardTrend.vue'
import DashboardIcon from './DashboardIcon.vue'
import OverflowPopover from './OverflowPopover.vue'
import {
  comparison,
  dashboardNav,
  exactMoney,
  presetDates,
  ratio,
  beijingDate
} from './dashboardModel'
import { statusLabel, statusType, type Loader, type Row } from './operations'
const props = defineProps<{
  load: Loader
  action: string
  admin?: boolean
  canNavigate?: (page: string) => boolean
  loadSecurity?: () => Promise<Row>
}>()
const emit = defineEmits<{ navigate: [page: string] }>()
const result = ref<Row | null>(null),
  loading = ref(false),
  error = ref(''),
  preset = ref('today'),
  dates = ref(presetDates('today')),
  merchant = ref<number | null>(null),
  channel = ref<number | null>(null),
  security = ref<Row | null>(null),
  securityError = ref(false)
const applied = ref<Row>({ ...dates.value }),
  maximumDate = () => beijingDate()
let generation = 0,
  disposed = false
const core = computed<Row | null>(() =>
  result.value?.trade?.state === 'ready' ? result.value.trade.data : null
)
const ledger = computed<Row | null>(() =>
  result.value?.ledger?.state === 'ready' ? result.value.ledger.data : null
)
const access = computed<Row>(() => result.value?.access ?? {})
const merchantInfo = computed<Row | null>(() =>
  result.value?.merchant?.state === 'ready' ? result.value.merchant.data : null
)
const can = (page: string) => props.canNavigate?.(page) ?? true
const title = computed(() => (props.admin ? '运营概述' : '商户工作台'))
const at = (v: unknown) => {
  const date = new Date(String(v ?? ''))
  return Number.isFinite(date.getTime())
    ? date.toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })
    : '—'
}
const number = (v: unknown) => (v == null ? '—' : Number(v).toLocaleString('zh-CN'))
async function refresh() {
  const id = ++generation
  loading.value = true
  error.value = ''
  const filters: Row = { ...dates.value }
  if (props.admin) {
    if (merchant.value) filters.merchant_id = merchant.value
    if (channel.value) filters.channel_id = channel.value
  }
  try {
    const data = (await props.load(props.action, filters)) as Row
    if (disposed || id !== generation) return
    result.value = data
    applied.value = filters
  } catch (e) {
    if (!disposed && id === generation)
      error.value = (e as Error).message + (result.value ? '；当前显示上次成功查询的数据。' : '')
  } finally {
    if (!disposed && id === generation) loading.value = false
  }
}
function submitFilters(){preset.value='custom';void refresh()}
function choose(value: string) {
  preset.value = value
  dates.value = presetDates(value)
  void refresh()
}
function go(page: string, params: Row = {}) {
  if (can(page)) emit('navigate', dashboardNav(page, params))
}
function period(status = '', basis = 'created') {
  return { ...applied.value, status, timezone: 'Asia/Shanghai', time_basis: basis }
}
const paymentPage = computed(() => (props.admin ? 'payorders' : 'payments'))
const kpis = computed(() => {
  const data = core.value,
    l = ledger.value,
    a = access.value
  const metrics = [
    {
      key: 'amount',
      label: props.admin ? '成功支付金额' : '成功收款金额',
      value: exactMoney(data?.current.amount),
      help: '按支付成功时间统计的人民币金额，尚未入账的历史成功记录会提示缺失时间。',
      delta: comparison(data?.current.amount, data?.previous.amount),
      page: paymentPage.value,
      params: period('SUCCESS', 'success')
    },
    {
      key: 'count',
      label: props.admin ? '成功支付笔数' : '成功收款笔数',
      value: number(data?.current.count),
      help: '本期成功支付尝试的笔数；重试次数与业务订单完成率分别统计。',
      delta: comparison(data?.current.count, data?.previous.count),
      page: paymentPage.value,
      params: period('SUCCESS', 'success')
    },
    ...(props.admin
      ? [
          {
            key: 'completion',
            label: '订单支付完成率',
            value: data ? ratio(data.completion.succeeded, data.completion.total) : '—',
            help: '本期创建、截至查询时点已成功的业务订单数 / 本期创建业务订单总数。按业务单去重，进行中订单保留在分母。',
            note: data
              ? `成功 ${number(data.completion.succeeded)} / 创建 ${number(data.completion.total)} 单`
              : '业务订单口径',
            page: paymentPage.value,
            params: period()
          }
        ]
      : []),
    {
      key: 'fee',
      label: props.admin ? '应计手续费' : '支付手续费',
      value: exactMoney(l?.current.charged),
      help: 'Ledger 成功支付记账事件的计提手续费，不等同于平台净利润。退款返费单独记录。',
      delta: comparison(l?.current.charged, l?.previous.charged),
      note: !l ? '手续费暂不可用' : undefined,
      page: props.admin ? 'journals' : 'journals',
      params: { ...applied.value, timezone: 'Asia/Shanghai', event_type: 'payment.success' }
    },
    {
      key: 'refund',
      label: '成功退款金额',
      value: a.refunds === false ? '无权限' : exactMoney(data?.refunds?.amount),
      help: '按退款成功时间统计，只有退款流程最终成功的记录计入。',
      delta:
        a.refunds === false
          ? undefined
          : comparison(data?.refunds?.amount, data?.previous_refunds?.amount),
      note:
        a.refunds === false
          ? '当前账号未授权退款读取'
          : data?.refunds
            ? `共 ${number(data.refunds.count)} 笔`
            : '退款数据暂不可用',
      page: 'refunds',
      params: period('SUCCESS', 'success')
    },
    ...(props.admin
      ? [
          {
            key: 'active',
            label: '活跃商户',
            value: number(data?.current.active_merchants),
            help: '本期有成功支付的去重商户数。排行展示成功金额最高的前 5 个商户。',
            note: data ? `上期 ${number(data.previous.active_merchants)} 家` : '按成功交易统计',
            page: 'ranking',
            params: {}
          }
        ]
      : [])
  ]
  return metrics
})
function clickMetric(metric: Row) {
  if (metric.page === 'ranking') {
    document
      .getElementById('dashboard-ranking')
      ?.scrollIntoView({
        behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
        block: 'center'
      })
    return
  }
  go(metric.page, metric.params)
}
const todos = computed(() =>
  [
    ...(props.admin
      ? [
          {
            key: 'payments',
            label: '支付结果待确认',
            page: paymentPage.value,
            params: { status: 'UNKNOWN' },
            kind: 'orders',
            tone: 'warning'
          }
        ]
      : []),
    {
      key: 'notifications',
      label: '通知投递异常',
      page: 'notifications',
      params: { state: 'EXHAUSTED' },
      kind: 'notify',
      tone: 'error'
    },
    ...(props.admin
      ? [
          {
            key: 'reconciliation',
            label: '对账差异待处理',
            page: 'reconciliation-cases',
            params: { status: 'UNRESOLVED' },
            kind: 'funds',
            tone: 'warning'
          }
        ]
      : [
          {
            key: 'refunds',
            label: '退款处理中',
            page: 'refunds',
            params: { status_group: 'processing' },
            kind: 'refunds',
            tone: 'warning'
          }
        ]),
    {
      key: 'transfers',
      label: props.admin ? '转账待复核' : '转账处理中',
      page: 'transfers',
      params: { state: props.admin ? 'REQUESTED' : 'PENDING' },
      kind: 'transfer',
      tone: 'neutral'
    }
  ].map(item => ({
    ...item,
    count:
      item.key === 'reconciliation'
        ? ledger.value?.reconciliation_pending
        : core.value?.todos?.[item.key],
    permitted:
      item.key === 'reconciliation'
        ? access.value.reconciliation
        : access.value[item.key === 'payments' ? 'orders' : item.key]
  }))
)
const channelRows = computed<Row[]>(() => {
  if (result.value?.channels?.state !== 'ready') return []
  const configs: Row[] = result.value.channels.data.items ?? [],
    money: Row[] = core.value?.channel_amounts ?? [],
    attempts: Row[] = core.value?.channels ?? []
  const ids = [
    ...new Set([
      ...money.map(r => r.channel_id),
      ...attempts.map(r => r.channel_id),
      ...configs.map(r => r.channel_id)
    ])
  ]
  return ids
    .slice(0, 10)
    .map(id => ({
      ...configs.find(r => String(r.channel_id) === String(id)),
      channel_id: id,
      ...attempts.find(r => String(r.channel_id) === String(id)),
      ...(money.find(r => String(r.channel_id) === String(id)) ?? { amount: '0', count: 0 })
    }))
})
function quotaValue(row: Row, merchantScope = false) {
  const value = merchantScope ? row.quota?.merchant : row.quota?.platform
  if (!value) return { label: '暂不可用', width: 0, over: false }
  if (!value.daily_enabled) return { label: '不限额', width: 0, over: false }
  try {
    const sum = BigInt(String(value.success_amount)) + BigInt(String(value.pending_amount))
    const limit = BigInt(String(value.limit))
    if (limit <= 0n) return { label: '暂不可用', width: 0, over: false }
    return { label: ratio(sum, limit), width: Number((sum * 100n) / limit), over: sum > limit }
  } catch {
    return { label: '暂不可用', width: 0, over: false }
  }
}
const methods = computed<Row[]>(() => core.value?.methods ?? [])
const methodName = (value: string) =>
  (({ alipay: '支付宝', wechat: '微信支付', cashier: '收银台' }) as Row)[value] ?? value
const methodColor = (value: string) =>
  value === 'alipay' ? '#1677ff' : value === 'wechat' ? '#079447' : '#637d72'
const health = computed<Row | null>(() =>
  result.value?.health?.state === 'ready' ? result.value.health.data : null
)
const rpcHealth = computed<Row[]>(
  () => health.value?.items?.filter((r: Row) => r.name !== 'object-storage') ?? []
)
const readyCount = computed(() => rpcHealth.value.filter(r => r.status === 'READY').length)
const quickLinks = [
  { page: 'payments', label: '支付订单', kind: 'orders' },
  { page: 'refunds', label: '退款记录', kind: 'refunds' },
  { page: 'journals', label: '资金流水', kind: 'funds' },
  { page: 'integration', label: '接入文档', kind: 'docs' }
]
onMounted(() => {
  void refresh()
  if (props.loadSecurity)
    props
      .loadSecurity()
      .then(data => {
        if (!disposed) security.value = data
      })
      .catch(() => {
        if (!disposed) securityError.value = true
      })
})
onUnmounted(() => {
  disposed = true
  generation++
})
</script>
<template>
  <div class="dashboard" :class="{ 'merchant-dashboard': !admin }" :aria-busy="loading">
    <div class="dash-heading">
      <div>
        <h1>{{ title }}</h1>
        <p v-if="admin">关注交易表现，及时处理经营与资金待办</p>
        <p v-else-if="merchantInfo" class="merchant-ident">
          {{ merchantInfo.name }}<span>{{ merchantInfo.code }}</span
          ><n-tag size="small" :type="merchantInfo.status === 1 ? 'success' : 'warning'">{{
            merchantInfo.status === 1 ? '商户已启用' : '商户已停用'
          }}</n-tag>
        </p>
        <p v-else>仅展示当前已认证商户的数据</p>
      </div>
      <div class="dash-updated">
        <span>{{ loading ? '正在更新…' : result ? '更新于 ' + at(result.as_of) : '等待查询' }}</span
        ><n-button :loading="loading" @click="refresh"
          ><template #icon><DashboardIcon kind="refresh" /></template>刷新</n-button
        >
      </div>
    </div>
    <form
      class="dash-filters"
      @submit.prevent="submitFilters"
    >
      <div class="dash-presets" role="group" aria-label="统计时段">
        <button
          v-for="option in [
            { key: 'today', label: '今日' },
            { key: 'yesterday', label: '昨日' },
            { key: 'week', label: '近7日' },
            { key: 'month', label: '近30日' }
          ]"
          :key="option.key"
          type="button"
          :aria-pressed="preset === option.key"
          :disabled="loading"
          @click="choose(option.key)"
        >
          {{ option.label }}
        </button>
      </div>
      <div class="dash-date">
        <input
          v-model="dates.from_date"
          type="date"
          aria-label="统计开始日期"
          :max="maximumDate()"
          :disabled="loading"
          @input="preset = 'custom'"
        /><span>至</span
        ><input
          v-model="dates.to_date"
          type="date"
          aria-label="统计结束日期"
          :max="maximumDate()"
          :min="dates.from_date"
          :disabled="loading"
          @input="preset = 'custom'"
        />
      </div>
      <EntitySelect
        v-if="admin && can('merchants')"
        v-model:value="merchant"
        kind="merchant"
        :disabled="loading"
      /><EntitySelect
        v-if="admin && can('channels')"
        v-model:value="channel"
        kind="channel"
        :disabled="loading"
      /><n-button type="primary" attr-type="submit" :loading="loading">查询</n-button
      ><span class="dash-currency">CNY · 北京时间</span>
    </form>
    <n-alert v-if="error" type="error" class="dash-feedback">{{ error }}</n-alert>
    <n-alert v-if="result?.trade?.state === 'error'" type="warning" class="dash-feedback"
      >交易数据加载失败，其他模块仍可单独查看。<n-button text type="primary" @click="refresh"
        >重新加载</n-button
      ></n-alert
    >
    <n-alert v-if="core?.unrecorded_success_times" type="warning" class="dash-feedback"
      >有
      {{
        number(core.unrecorded_success_times)
      }}
      笔历史成功支付未记录成功时间，未计入时间统计。</n-alert
    >
    <div class="dash-metrics" :class="admin ? 'six-metrics' : 'four-metrics'">
      <article v-for="metric in kpis" :key="metric.key">
        <div class="dash-metric-label">
          <span>{{ metric.label }}</span
          ><n-tooltip trigger="hover"
            ><template #trigger
              ><button type="button" class="metric-info" :aria-label="metric.label + '的统计口径'">
                <DashboardIcon kind="info" /></button></template
            ><span class="metric-definition">{{ metric.help }}</span></n-tooltip
          >
        </div>
        <n-skeleton v-if="loading && !result" height="30px" style="margin: 10px 0" /><button
          v-else
          class="dash-metric-value"
          :class="{ 'small-value': metric.value === '无权限' }"
          :disabled="metric.page === 'ranking' ? !access.merchants : !can(metric.page)"
          @click="clickMetric(metric)"
        >
          {{ metric.value }}
        </button>
        <div class="dash-metric-note" v-if="metric.note">{{ metric.note }}</div>
        <div class="dash-metric-note" v-else-if="metric.delta">
          <span>较上期同期 </span
          ><span :class="'change-' + metric.delta.direction">{{ metric.delta.text }}</span>
        </div>
      </article>
    </div>
    <div class="dash-main-row">
      <DashboardTrend :data="core" :loading="loading" :title="admin ? '交易趋势' : '收款趋势'" />
      <section v-if="!admin" class="dash-panel dash-funds">
        <div class="dash-panel-head">
          <h2>资金摘要</h2>
          <n-tag size="small" :bordered="false">实时账面</n-tag>
        </div>
        <template v-if="access.funds && ledger?.funds"
          ><p class="funds-label">商户应付账面余额</p>
          <strong class="dash-funds-value">{{ exactMoney(ledger.funds.book_balance) }}</strong>
          <div class="funds-reserved">
            <span>出款预占</span><strong>{{ exactMoney(ledger.funds.reserved) }}</strong>
          </div>
          <p class="dash-note">账面金额，不等同于银行可提现余额。</p>
          <div class="funds-actions">
            <n-button text type="primary" :disabled="!can('journals')" @click="go('journals')"
              >查看资金流水</n-button
            ><n-button text type="primary" :disabled="!can('payouts')" @click="go('payouts')"
              >查看出款记录</n-button
            >
          </div>
          <p class="dash-note">快照 {{ at(ledger.as_of) }}</p></template
        ><n-empty
          v-else
          :description="
            result
              ? access.funds
                ? '资金摘要暂不可用，请重试'
                : '当前账号无资金读取权限'
              : '正在加载资金摘要'
          "
          class="dash-empty"
        /><n-button v-if="result?.ledger?.state === 'error'" text type="primary" @click="refresh"
          >重新加载</n-button
        >
      </section>
      <section v-else class="dash-panel dash-todos">
        <div class="dash-panel-head">
          <h2>运营待办</h2>
          <span class="dash-realtime">全平台实时</span>
        </div>
        <p class="dash-note">独立于日期、商户和通道筛选。</p>
        <div v-for="item in todos" :key="item.key" class="todo-row">
          <DashboardIcon :kind="item.kind" :class="'todo-' + item.tone" /><span>{{
            item.label
          }}</span
          ><n-tag
            size="small"
            round
            :type="
              item.tone === 'error' ? 'error' : item.tone === 'warning' ? 'warning' : 'default'
            "
            >{{ item.permitted === false ? '无权限' : number(item.count) }}</n-tag
          ><n-button
            text
            type="primary"
            :disabled="!can(item.page) || item.permitted === false"
            @click="go(item.page, item.params)"
            >{{
              item.key === 'reconciliation'
                ? '处理差异'
                : item.key === 'transfers'
                  ? '查看申请'
                  : item.key === 'notifications'
                    ? '查看通知'
                    : '查看订单'
            }}<DashboardIcon kind="arrow" class="dash-arrow"
          /></n-button>
        </div>
      </section>
    </div>
    <section v-if="admin" class="dash-panel dash-channels">
      <div class="dash-panel-head">
        <h2>通道表现</h2>
        <n-button text type="primary" :disabled="!can('channels')" @click="go('channels')"
          >查看全部通道<DashboardIcon kind="arrow" class="dash-arrow"
        /></n-button>
      </div>
      <n-alert v-if="result?.channels?.state === 'error'" type="warning"
        >通道与额度数据暂不可用。<n-button text @click="refresh">重试</n-button></n-alert
      ><n-empty
        v-else-if="!channelRows.length"
        :description="
          result?.channels?.state === 'forbidden'
            ? '当前账号无通道读取权限'
            : '没有符合条件的支付通道'
        "
        class="dash-empty"
      />
      <div v-else class="dash-table-scroll">
        <table class="dash-table">
          <thead>
            <tr>
              <th>支付通道</th>
              <th>支付方式</th>
              <th>配置状态</th>
              <th class="numeric">成功支付金额</th>
              <th class="numeric">支付尝试成功率</th>
              <th>当前业务日额度占用</th>
              <th class="numeric">待确认尝试</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in channelRows" :key="row.channel_id">
              <td>
                <OverflowPopover :text="row.channel_name || '通道名称暂不可用'" max-width="13em" />
              </td>
              <td>
                <n-tag
                  size="small"
                  :type="row.payment_method === 'alipay' ? 'info' : 'success'"
                  :bordered="false"
                  >{{ row.method_name || methodName(row.payment_method) || '—' }}</n-tag
                >
              </td>
              <td>
                <n-tag
                  size="small"
                  :type="row.status === 1 ? 'success' : row.status === 0 ? 'default' : 'warning'"
                  >{{
                    row.status === 1 ? '已启用' : row.status === 0 ? '已停用' : '状态暂不可用'
                  }}</n-tag
                >
              </td>
              <td class="numeric">{{ core ? exactMoney(row.amount) : '—' }}</td>
              <td class="numeric">
                {{ core ? ratio(row.successful_attempts ?? 0, row.attempts ?? 0) : '—' }}
              </td>
              <td>
                <div class="quota-progress">
                  <div v-if="row.quota?.platform?.daily_enabled" class="quota-track">
                    <i
                      :class="{ warning: quotaValue(row).width >= 80, error: quotaValue(row).over }"
                      :style="{ width: Math.min(100, Math.max(0, quotaValue(row).width)) + '%' }"
                    />
                  </div>
                  <span>{{ quotaValue(row).label }}</span>
                </div>
                <small v-if="row.quota?.merchant" class="dash-note"
                  >商户额度 {{ quotaValue(row, true).label }}</small
                >
              </td>
              <td class="numeric">{{ core ? number(row.unknown_attempts ?? 0) : '—' }}</td>
              <td>
                <n-button
                  text
                  type="primary"
                  :disabled="!can('channels')"
                  @click="go('channels', { id: row.channel_id })"
                  >详情</n-button
                >
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="dash-note">
        展示本期有交易或已配置的前 10
        个通道；成功金额按成功时间，尝试成功率按尝试创建时间。日额度包含成功金额与在途预占，配置启用不代表上游实时可用。
      </p>
      <p v-if="result?.channels?.state === 'ready'" class="dash-note">
        额度快照 {{ at(result.channels.data.checked_at) }} · 额度业务时区
        {{ result.channels.data.timezone || '—' }}
      </p>
    </section>
    <div v-if="!admin" class="dash-main-row">
      <section class="dash-panel dash-recent">
        <div class="dash-panel-head">
          <h2>最近支付订单</h2>
          <n-button
            text
            type="primary"
            :disabled="!can(paymentPage)"
            @click="go(paymentPage, period())"
            >查看全部<DashboardIcon kind="arrow" class="dash-arrow"
          /></n-button>
        </div>
        <n-empty
          v-if="!core?.recent?.length"
          :description="
            access.orders === false
              ? '当前账号无订单读取权限'
              : core
                ? '所选时段暂无支付订单'
                : '订单暂不可用'
          "
          class="dash-empty"
        />
        <div v-else class="dash-table-scroll">
          <table class="dash-table">
            <thead>
              <tr>
                <th>订单号</th>
                <th class="numeric">支付金额</th>
                <th class="numeric">手续费</th>
                <th>支付方式</th>
                <th>支付状态</th>
                <th>创建时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in core.recent" :key="row.biz_no">
                <td>
                  <OverflowPopover :text="row.pay_no || '待发起支付'" max-width="20ch" /><small
                    class="dash-order-ref"
                    ><OverflowPopover :text="row.merchant_order_no" max-width="20ch"
                  /></small>
                </td>
                <td class="numeric">{{ exactMoney(row.amount) }}</td>
                <td class="numeric">{{ exactMoney(row.fee_amount) }}</td>
                <td>
                  <n-tag
                    :type="row.payment_method === 'alipay' ? 'info' : 'success'"
                    size="small"
                    :bordered="false"
                    >{{ methodName(row.payment_method) }}</n-tag
                  >
                </td>
                <td>
                  <n-tag size="small" :type="statusType(row.status)">{{
                    statusLabel(row.status)
                  }}</n-tag>
                </td>
                <td class="dash-time">{{ at(row.created_at) }}</td>
                <td>
                  <n-button text type="primary" @click="go(paymentPage, { biz_no: row.biz_no })"
                    >详情</n-button
                  >
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="dash-note">按本期创建时间展示最新 5 笔业务订单；手续费为订单计费快照。</p>
      </section>
      <section class="dash-panel dash-todos">
        <div class="dash-panel-head">
          <h2>待关注事项</h2>
          <span class="dash-realtime">实时</span>
        </div>
        <div v-for="item in todos" :key="item.key" class="todo-row">
          <DashboardIcon :kind="item.kind" :class="'todo-' + item.tone" /><span>{{
            item.label
          }}</span
          ><n-tag
            round
            size="small"
            :type="
              item.tone === 'error' ? 'error' : item.tone === 'warning' ? 'warning' : 'default'
            "
            >{{ item.permitted === false ? '无权限' : number(item.count) }}</n-tag
          ><n-button
            text
            type="primary"
            :disabled="!can(item.page) || item.permitted === false"
            @click="go(item.page, item.params)"
            >{{
              item.key === 'notifications'
                ? '查看通知'
                : item.key === 'refunds'
                  ? '查看退款'
                  : '查看转账'
            }}<DashboardIcon kind="arrow" class="dash-arrow"
          /></n-button>
        </div>
        <p class="dash-note">仅当前商户的实时待办，不随日期筛选。</p>
      </section>
    </div>
    <div class="dash-bottom-row">
      <section v-if="admin" id="dashboard-ranking" class="dash-panel">
        <div class="dash-panel-head">
          <h2>商户交易排行</h2>
          <n-tag size="small" :bordered="false">本期前 5 名</n-tag>
        </div>
        <n-empty
          v-if="!core?.ranking?.length"
          :description="
            access.merchants === false
              ? '当前账号无商户读取权限'
              : core
                ? '所选时段暂无成功交易'
                : '排行暂不可用'
          "
          class="dash-empty"
        />
        <div v-else class="dash-table-scroll">
          <table class="dash-table">
            <thead>
              <tr>
                <th>排名</th>
                <th>商户名称</th>
                <th class="numeric">成功支付金额</th>
                <th class="numeric">支付笔数</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, index) in core.ranking" :key="row.merchant_id">
                <td>
                  <span class="dash-rank" :class="'rank-' + index">{{ Number(index) + 1 }}</span>
                </td>
                <td>{{ row.merchant_name || '商户名称暂不可用' }}</td>
                <td class="numeric">{{ exactMoney(row.amount) }}</td>
                <td class="numeric">{{ number(row.count) }} 笔</td>
                <td>
                  <n-button text type="primary" @click="go('merchant-edit-' + row.merchant_id)"
                    >查看商户<DashboardIcon kind="arrow" class="dash-arrow"
                  /></n-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
      <section v-else class="dash-panel">
        <div class="dash-panel-head">
          <h2>支付方式构成</h2>
          <span class="dash-note">按成功收款金额</span>
        </div>
        <n-empty
          v-if="!methods.length"
          :description="core ? '所选时段暂无成功交易' : '支付方式统计暂不可用'"
          class="dash-empty"
        /><template v-else
          ><div class="method-stack" aria-hidden="true">
            <span
              v-for="row in methods"
              :key="row.payment_method"
              :style="{
                width: ratio(row.amount, core?.current.amount),
                background: methodColor(row.payment_method)
              }"
            />
          </div>
          <table class="dash-table">
            <thead>
              <tr>
                <th>支付方式</th>
                <th class="numeric">成功收款金额</th>
                <th class="numeric">占比</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in methods" :key="row.payment_method">
                <td>
                  <span
                    class="method-dot"
                    :style="{ background: methodColor(row.payment_method) }"
                  />{{ methodName(row.payment_method) }}
                </td>
                <td class="numeric">{{ exactMoney(row.amount) }}</td>
                <td class="numeric">{{ ratio(row.amount, core?.current.amount) }}</td>
              </tr>
              <tr>
                <th>合计</th>
                <th class="numeric">{{ exactMoney(core?.current.amount) }}</th>
                <th class="numeric">100.00%</th>
              </tr>
            </tbody>
          </table></template
        >
      </section>
      <section v-if="admin" class="dash-panel dash-health">
        <div class="dash-panel-head">
          <h2>核心服务检查</h2>
          <n-tag
            v-if="rpcHealth.length"
            size="small"
            :type="readyCount === rpcHealth.length ? 'success' : 'warning'"
            >{{ readyCount }}/{{ rpcHealth.length }} 就绪</n-tag
          >
        </div>
        <n-empty
          v-if="!health"
          :description="
            result?.health?.state === 'forbidden' ? '当前账号无服务监控权限' : '服务检查暂不可用'
          "
          class="dash-empty"
        /><template v-else
          ><div v-for="item in health.items" :key="item.name" class="health-row">
            <span
              class="health-dot"
              :class="{ ready: item.status === 'READY', disabled: item.status === 'DISABLED' }"
            /><span>{{
              item.name === 'object-storage'
                ? '对象存储'
                : item.name === 'admin-api'
                  ? '管理 API'
                  : item.name + ' RPC'
            }}</span
            ><span :class="{ muted: item.status !== 'READY' }">{{
              item.status === 'READY'
                ? '就绪'
                : item.status === 'DISABLED'
                  ? '未启用'
                  : item.status === 'PENDING'
                    ? '检查中'
                    : '暂不可用'
            }}</span>
          </div>
          <p class="dash-note">
            仅 API / RPC 数据库及存储监控检查；Worker 与上游未纳入探测。{{ at(health.checked_at) }}
          </p></template
        ><n-button
          text
          type="primary"
          :disabled="!can('service-health')"
          @click="go('service-health')"
          >查看服务监控<DashboardIcon kind="arrow" class="dash-arrow"
        /></n-button>
      </section>
      <section v-else class="dash-panel dash-quick">
        <div class="dash-panel-head"><h2>常用入口</h2></div>
        <div class="quick-grid">
          <button
            v-for="link in quickLinks"
            :key="link.page"
            :disabled="!can(link.page)"
            @click="go(link.page)"
          >
            <DashboardIcon :kind="link.kind" /><span>{{ link.label }}</span
            ><DashboardIcon kind="arrow" class="dash-arrow" />
          </button>
        </div>
        <div v-if="loadSecurity" class="security-status">
          <span>账户安全</span
          ><n-tag
            size="small"
            :bordered="false"
            :type="security?.enabled ? 'success' : security ? 'warning' : 'default'"
            >{{
              security?.enabled
                ? 'MFA 已开启'
                : security
                  ? 'MFA 未开启'
                  : securityError
                    ? '安全状态暂不可用'
                    : '加载中'
            }}</n-tag
          ><n-button text type="primary" @click="go('security')">管理安全设置</n-button>
        </div>
      </section>
    </div>
    <p class="dash-footer">
      统计时区：Asia/Shanghai ·
      金额单位：人民币元。资金为账面快照，退款返费、调账与银行到账分别核对。<span v-if="ledger"
        >本期退款返费 {{ exactMoney(ledger.current.refunded) }}</span
      >
    </p>
  </div>
</template>
<style src="../styles/dashboard.css"></style>
