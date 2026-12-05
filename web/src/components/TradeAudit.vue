<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NEmpty,
  NInput,
  NModal,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api } from '../api'
import { statusLabel, type Row } from '../shared/operations'
const props = defineProps<{
  kind: 'payment' | 'notify'
  reference: string
  canQuery?: boolean
  paymentStatus?: string
}>()
const events = ref<Row[]>([]),
  callbacks = ref<Row[]>([]),
  busy = ref(false),
  error = ref('')
const queries = ref<Row[]>([]),
  queryOpen = ref(false),
  queryReason = ref(''),
  queryKey = ref(''),
  queryBusy = ref(false),
  queryMessage = ref('')
let generation = 0
const queryColumns: DataTableColumns<Row> = [
  { title: '操作员', key: 'actor_id' },
  { title: '原因', key: 'reason', minWidth: 140 },
  { title: '结果', key: 'outcome' },
  { title: '上游状态', key: 'provider_status' },
  { title: '时间', key: 'created_at', minWidth: 170 }
]
function requestQuery() {
  queryReason.value = ''
  queryMessage.value = ''
  queryKey.value = Array.from(crypto.getRandomValues(new Uint8Array(18)), n =>
    n.toString(16).padStart(2, '0')
  ).join('')
  queryOpen.value = true
}
async function submitQuery() {
  if (queryBusy.value || !queryReason.value.trim()) return
  queryBusy.value = true
  queryMessage.value = ''
  try {
    const result = await api<Row>('payorder.query-upstream', {
      pay_no: props.reference,
      reason: queryReason.value.trim(),
      request_key: queryKey.value
    })
    queryOpen.value = false
    queryMessage.value = '查单结果：' + result.outcome + '；订单最终状态请刷新详情确认。'
    await load()
  } catch (e) {
    queryMessage.value = (e as Error).message
  } finally {
    queryBusy.value = false
  }
}
const columns = computed<DataTableColumns<Row>>(() =>
  props.kind === 'payment'
    ? [
        { title: '原状态', key: 'from_state', render: r => statusLabel(r.from_state) },
        { title: '新状态', key: 'to_state', render: r => statusLabel(r.to_state) },
        { title: '事件', key: 'event_type', minWidth: 130 },
        { title: '记录时间', key: 'created_at', minWidth: 180 }
      ]
    : [
        { title: '尝试序号', key: 'attempt_no' },
        { title: '目标主机', key: 'destination_host', minWidth: 140 },
        { title: 'HTTP', key: 'http_status' },
        { title: '结果', key: 'result_code', minWidth: 130 },
        { title: '状态', key: 'resulting_state', render: r => statusLabel(r.resulting_state) },
        { title: '耗时(ms)', key: 'duration_ms' },
        { title: '报文 SHA-256', key: 'body_sha256', minWidth: 180, ellipsis: { tooltip: true } },
        { title: '字节数', key: 'body_size' },
        { title: '记录时间', key: 'created_at', minWidth: 180 }
      ]
)
const callbackColumns: DataTableColumns<Row> = [
  { title: '接收时间', key: 'received_at', minWidth: 180 },
  { title: '结果', key: 'outcome', render: r => statusLabel(r.outcome) },
  { title: '结果码', key: 'result_code' },
  { title: '报文 SHA-256', key: 'body_sha256', minWidth: 170, ellipsis: { tooltip: true } },
  { title: '字节数', key: 'body_size' }
]
async function load() {
  if (busy.value) return
  const id = ++generation
  busy.value = true
  events.value = []
  callbacks.value = []
  error.value = ''
  try {
    if (props.kind === 'payment') {
      const [a, b, q] = await Promise.all([
        api<Row[]>('payorder.events', { pay_no: props.reference }),
        api<Row[]>('callback.list', { pay_no: props.reference }),
        api<Row[]>('payorder.query-audit', { pay_no: props.reference })
      ])
      if (id === generation) {
        events.value = a
        callbacks.value = b
        queries.value = q
      }
    } else {
      const a = await api<Row[]>('notify.attempts', { event_id: props.reference })
      if (id === generation) events.value = a
    }
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) busy.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  generation++
})
</script>
<template>
  <section class="detail-summary">
    <div class="section-head">
      <h3>{{ kind === 'payment' ? '支付状态事件' : '通知投递尝试' }}</h3>
      <n-button size="small" :loading="busy" @click="load">刷新</n-button>
    </div>
    <n-alert type="info" class="page-notice"
      >Migration 019
      起记录实际事件；历史订单可能没有完整记录。通知重试轮次的尝试序号可能重新开始。为保护敏感数据，仅保留报文摘要和处理结果，不存原始签名、请求或响应正文。</n-alert
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><n-data-table
      :columns="columns"
      :data="events"
      :loading="busy"
      :pagination="{ pageSize: 10 }"
      :scroll-x="kind === 'payment' ? 650 : 1100"
      size="small"
      ><template #empty><n-empty description="暂无新增审计记录" /></template></n-data-table
    ><template v-if="kind === 'payment'"
      ><h3>可信上游查单</h3>
      <n-alert v-if="queryMessage" type="info">{{ queryMessage }}</n-alert
      ><n-button
        v-if="canQuery && ['DISPATCHING', 'PAYING', 'UNKNOWN'].includes(paymentStatus ?? '')"
        type="primary"
        secondary
        @click="requestQuery"
        >查询上游</n-button
      ><n-data-table
        :columns="queryColumns"
        :data="queries"
        :pagination="{ pageSize: 10 }"
        :scroll-x="700"
        size="small" />
      <h3>上游回调</h3>
      <n-data-table
        :columns="callbackColumns"
        :data="callbacks"
        :loading="busy"
        :pagination="{ pageSize: 10 }"
        :scroll-x="710"
        size="small"
    /></template>
  </section>
  <n-modal
    :show="queryOpen"
    preset="card"
    title="确认可信上游查单"
    style="width: min(480px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><n-alert type="info"
      >通过当前通道真实查单；若取得可信终态，现有状态机将处理该事实。不重新派发或人工补写成功。</n-alert
    ><n-input
      v-model:value="queryReason"
      type="textarea"
      :maxlength="256"
      placeholder="操作原因"
      :disabled="queryBusy"
    /><n-alert v-if="queryMessage" type="warning">{{ queryMessage }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button :disabled="queryBusy" @click="queryOpen = false">取消</n-button
        ><n-button
          type="primary"
          :loading="queryBusy"
          :disabled="!queryReason.trim()"
          @click="submitQuery"
          >确认查单</n-button
        ></n-space
      ></template
    ></n-modal
  >
</template>
