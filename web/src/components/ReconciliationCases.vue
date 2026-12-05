<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, h, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NDataTable,
  NDescriptions,
  NDescriptionsItem,
  NInput,
  NInputNumber,
  NDrawer,
  NDrawerContent,
  NSelect,
  NStatistic,
  NGrid,
  NGridItem,
  NSpace,
  NTag,
  NForm,
  NFormItem,
  type DataTableColumns
} from 'naive-ui'
import { money,statusLabel } from '../shared/operations'
import { api, has, uploadEvidence, downloadEvidence, type Identity } from '../api'
const feedback = useOperationMessages()

type CaseRow = {
  case_no: string
  run_no: string
  reconciliation_item_id: number
  channel_id: number
  channel_name?: string
  statement_date: string
  event_type: string
  external_ref: string
  pay_no: string
  expected_amount: number
  actual_amount: number
  currency: string
  source_state: string
  status: string
  assignee_id: string
  resolution_type: string
  resolution_note: string
  version: number
  created_at: string
  updated_at: string
}
type EventRow = {
  action: string
  from_status: string
  to_status: string
  actor_id: string
  reason: string
  request_key: string
  case_version: number
  created_at: string
}
type Evidence = {
  id: number
  filename: string
  mime_type: string
  byte_size: number
  sha256: string
  uploaded_by: string
  created_at: string
}
type DailyReport = {
  date: string
  created: number
  resolved: number
  pending_approval: number
  overdue: number
  avg_resolution_seconds: number
}
type Metrics = {
  total: number
  open: number
  investigating: number
  pending_approval: number
  approved: number
  resolved: number
  overdue_1h: number
  overdue_24h: number
  oldest_open_minutes: number
}
import { navigationFilters } from '../shared/dashboardModel'
const props = defineProps<{ identity: Identity }>()
const rows = ref<CaseRow[]>([]),
  metrics = ref<Metrics | null>(null),
  daily = ref<DailyReport[]>([]),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  evidence = ref<Evidence[]>([])
const search = ref(''),
  status = ref<string | null>(navigationFilters().status??null),
  selected = ref<CaseRow | null>(null),
  events = ref<EventRow[]>([])
const runNo = ref(''),
  itemID = ref<number | null>(null),
  note = ref(''),
  decisionNote = ref(''),
  resolutionType = ref('PROVIDER_CONFIRMED'),
  resolutionNote = ref('')
const detailOpen = ref(false)
const viewportWidth=()=>window.innerWidth
const canCreate = computed(() => has(props.identity, 'ledger:reconcile:create'))
const canManage = computed(() => has(props.identity, 'ledger:reconcile:manage'))
const canApprove = computed(() => has(props.identity, 'ledger:reconcile:approve'))
const canEvidence = computed(() => has(props.identity, 'ledger:reconcile:evidence'))
const visible = computed(() =>
  rows.value.filter(
    x =>
      (!status.value || x.status === status.value) &&
      JSON.stringify(x).toLowerCase().includes(search.value.toLowerCase())
  )
)
const statusOptions = [{label:"全部未解决",value:"UNRESOLVED"},
  { label: '全部状态', value: '' },
  { label: '待调查', value: 'OPEN' },
  { label: '调查中', value: 'INVESTIGATING' },
  { label: '待审批', value: 'PENDING_APPROVAL' },
  { label: '已批准', value: 'APPROVED' },
  { label: '已解决', value: 'RESOLVED' },
  { label: '已重开', value: 'REOPENED' }
]
const tagType = (s: string) =>
  s === 'RESOLVED' || s === 'APPROVED'
    ? 'success'
    : s === 'PENDING_APPROVAL'
      ? 'warning'
      : s === 'REOPENED'
        ? 'info'
        : 'default'
async function refresh() {
  loading.value = true
  error.value = ''
  try {
    const [list, m, report] = await Promise.all([
      api<CaseRow[]>('ledger.reconcile.case.list', { limit: 200, status: status.value || '' }),
      api<Metrics>('ledger.reconcile.case.metrics'),
      api<DailyReport[]>('ledger.reconcile.case.report', { from_date: '', to_date: '' })
    ])
    rows.value = list
    metrics.value = m
    daily.value = report
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}
async function createCase() {
  if (!runNo.value.trim() || !itemID.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api('ledger.reconcile.case.create-from-item', {
      run_no: runNo.value.trim(),
      reconciliation_item_id: itemID.value
    })
    feedback.success('对账差异案件已创建')
    runNo.value = ''
    itemID.value = null
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function openDetail(row: CaseRow) {
  selected.value = row
  detailOpen.value = true
  note.value = ''
  decisionNote.value = ''
  resolutionNote.value = ''
  try {
    const [history, files] = await Promise.all([
      api<EventRow[]>('ledger.reconcile.case.events', { case_no: row.case_no }),
      api<Evidence[]>('ledger.reconcile.case.evidence', { case_no: row.case_no })
    ])
    events.value = history
    evidence.value = files
  } catch (e) {
    feedback.error((e as Error).message)
  }
}
function key() {
  return crypto.randomUUID().replaceAll('-', '')
}
async function mutate(action: string, extra: Record<string, unknown> = {}) {
  if (!selected.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api(action, {
      case_no: selected.value.case_no,
      expected_version: selected.value.version,
      request_key: key(),
      ...extra
    })
    feedback.success('案件处理结果已保存')
    await refresh()
    const latest = rows.value.find(x => x.case_no === selected.value?.case_no)
    if (latest) {
      selected.value = latest
      events.value = await api<EventRow[]>('ledger.reconcile.case.events', {
        case_no: latest.case_no
      })
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function onFile(event: Event) {
  const input = event.target as HTMLInputElement,
    file = input.files?.[0]
  if (!file || !selected.value) return
  busy.value = true
  error.value = ''
  try {
    await uploadEvidence(selected.value.case_no, selected.value.version, file)
    feedback.success('凭证已上传')
    evidence.value = await api<Evidence[]>('ledger.reconcile.case.evidence', {
      case_no: selected.value.case_no
    })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
    input.value = ''
  }
}
async function downloadFile(file: Evidence) {
  if (!selected.value) return
  try {
    await downloadEvidence(selected.value.case_no, file.id, file.filename)
  } catch (e) {
    feedback.error((e as Error).message)
  }
}
const evidenceColumns: DataTableColumns<Evidence> = [
  { title: '文件名', key: 'filename' },
  { title: '类型', key: 'mime_type' },
  { title: '大小（字节）', key: 'byte_size' },
  { title: 'SHA-256', key: 'sha256', ellipsis: { tooltip: true } },
  { title: '上传者', key: 'uploaded_by' },
  {
    title: '操作',
    key: 'action',
    render: r =>
      h(
        NButton,
        { text: true, type: 'primary', onClick: () => downloadFile(r) },
        () => '校验并下载'
      )
  }
]
const reportColumns: DataTableColumns<DailyReport> = [
  { title: '日期', key: 'date' },
  { title: '新增案件', key: 'created' },
  { title: '已解决', key: 'resolved' },
  { title: '待审批', key: 'pending_approval' },
  { title: '超时案件', key: 'overdue' },
  { title: '平均解决时长（秒）', key: 'avg_resolution_seconds' }
]
const eventColumns: DataTableColumns<EventRow> = [
  { title: '动作', key: 'action' },
  { title: '操作者', key: 'actor_id' },
  { title: '状态变化', key: 'state', render: r => statusLabel(r.from_status) + ' → ' + statusLabel(r.to_status) },
  { title: '原因', key: 'reason' },
  { title: '时间', key: 'created_at' }
]
const columns: DataTableColumns<CaseRow> = [
  { title: '案件号', key: 'case_no', width: 210, ellipsis: { tooltip: true } },
  { title: '来源对账', key: 'run_no', width: 150, ellipsis: { tooltip: true } },
  { title: '支付单号', key: 'pay_no', width: 170, ellipsis: { tooltip: true } },
  {
    title: '差异金额（分）',
    key: 'delta',
    render: r => String(r.expected_amount - r.actual_amount)
  },
  { title: '币种', key: 'currency', width: 70 },
  {
    title: '状态',
    key: 'status',
    render: r => h(NTag, { type: tagType(r.status) }, () => statusLabel(r.status))
  },
  { title: '经办人', key: 'assignee_id', render: r => r.assignee_id || '未认领' },
  { title: '更新时间', key: 'updated_at', width: 180 },
  {
    title: '操作',
    key: 'action',
    render: r =>
      h(NButton, { text: true, type: 'primary', onClick: () => openDetail(r) }, () => '调查 / 审批')
  }
]
onMounted(refresh)
</script>
<template>
  <div class="recon-page">
    <n-alert v-if="error" type="error" closable style="margin-bottom: 12px" @close="error = ''">{{
      error
    }}</n-alert>
    <n-grid
      v-if="metrics"
      :cols="4"
      :x-gap="12"
      :y-gap="12"
      responsive="screen"
      style="margin-bottom: 16px"
    >
      <n-grid-item
        ><n-card><n-statistic label="案件总数" :value="metrics.total" /></n-card
      ></n-grid-item>
      <n-grid-item
        ><n-card><n-statistic label="待审批" :value="metrics.pending_approval" /></n-card
      ></n-grid-item>
      <n-grid-item
        ><n-card><n-statistic label="超过 1 小时" :value="metrics.overdue_1h" /></n-card
      ></n-grid-item>
      <n-grid-item
        ><n-card><n-statistic label="超过 24 小时" :value="metrics.overdue_24h" /></n-card
      ></n-grid-item>
    </n-grid>
    <n-card title="差异案件" :segmented="{ content: true }">
      <n-space align="center" wrap style="margin-bottom: 14px">
        <n-input
          v-model:value="search"
          clearable
          placeholder="搜索案件号 / 支付单号 / 外部引用"
          style="width: 260px"
        />
        <n-select
          v-model:value="status"
          clearable
          :options="statusOptions"
          placeholder="全部状态"
          style="width: 150px"
        />
        <n-button @click="refresh" :loading="loading">刷新</n-button>
      </n-space>
      <n-space v-if="canCreate" align="center" wrap style="margin-bottom: 14px">
        <n-input v-model:value="runNo" placeholder="对账 Run No" style="width: 220px" />
        <n-input-number v-model:value="itemID" :min="1" :precision="0" placeholder="差异明细 ID" />
        <n-button type="primary" :loading="busy" @click="createCase">从差异明细创建案件</n-button>
      </n-space>
      <n-data-table
        :columns="columns"
        :data="visible"
        :loading="loading"
        :pagination="{ pageSize: 12 }"
        :scroll-x="1100"
      />
      <div class="muted">
        当前列表最多读取 200 条案件；积压指标由 Ledger 数据库实时聚合，不使用模拟数据。
      </div>
    </n-card>
    <n-card title="案件 SLA 与财务运营日报"
      ><n-data-table :columns="reportColumns" :data="daily" :pagination="{ pageSize: 10 }" />
      <div class="muted">
        默认 SLA：最近一次处理后 60 分钟预警、24 小时升级；通知由 ledger-sla-worker 通过带幂等键和
        HMAC 签名的 Webhook 投递。
      </div></n-card
    >
    <n-drawer class="secondary-drawer" v-model:show="detailOpen" :width="Math.min(800,viewportWidth())" :mask-closable="!busy" :close-on-esc="!busy">
      <n-drawer-content title="对账差异处理" :closable="!busy">
      <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
      <template v-if="selected">
        <section class="secondary-section"><h3>差异信息</h3><n-descriptions :column="2" size="small" label-placement="left">
          <n-descriptions-item label="状态"
            ><n-tag :type="tagType(selected.status)">{{
              statusLabel(selected.status)
            }}</n-tag></n-descriptions-item
          >
          <n-descriptions-item label="版本">{{ selected.version }}</n-descriptions-item>
          <n-descriptions-item label="来源 Run">{{ selected.run_no }}</n-descriptions-item>
          <n-descriptions-item label="来源明细">{{
            selected.reconciliation_item_id
          }}</n-descriptions-item>
          <n-descriptions-item label="渠道">{{ selected.channel_name || '通道名称暂不可用' }}</n-descriptions-item>
          <n-descriptions-item label="账单日期">{{ selected.statement_date }}</n-descriptions-item>
          <n-descriptions-item label="支付单号">{{ selected.pay_no || '—' }}</n-descriptions-item>
          <n-descriptions-item label="外部引用">{{ selected.external_ref }}</n-descriptions-item>
          <n-descriptions-item label="预期金额（分）">{{
            selected.expected_amount
          }}</n-descriptions-item>
          <n-descriptions-item label="实际金额（分）">{{
            selected.actual_amount
          }}</n-descriptions-item>
        </n-descriptions><div class="secondary-context" style="margin-top:16px"><span>平台 {{ money(selected.expected_amount) }}</span><span>上游 {{ money(selected.actual_amount) }}</span><strong>差额 {{ money(selected.expected_amount-selected.actual_amount) }}</strong></div></section><section class="secondary-section"><h3>处理操作</h3><p class="secondary-hint">核对原始账单及交易事实后提交独立审批，案件状态不直接改写资金账务。</p>
        <n-space
          v-if="canManage && ['OPEN', 'INVESTIGATING', 'REOPENED'].includes(selected.status)"
          style="margin-top: 16px"
        >
          <n-button
            :loading="busy"
            @click="
              mutate('ledger.reconcile.case.assign', { assignee_id: 'admin_' + props.identity.id })
            "
            >认领案件</n-button
          >
          <n-input v-model:value="note" placeholder="调查备注" style="width: 280px" />
          <n-button
            :disabled="!note.trim()"
            :loading="busy"
            @click="mutate('ledger.reconcile.case.add-note', { reason: note })"
            >添加备注</n-button
          >
          <n-button
            type="warning"
            :disabled="selected.status !== 'INVESTIGATING'"
            :loading="busy"
            @click="
              mutate('ledger.reconcile.case.submit-approval', {
                reason: '请独立审批该案件处理方案'
              })
            "
            >提交审批</n-button
          >
        </n-space>
        <n-space
          v-if="canApprove && selected.status === 'PENDING_APPROVAL'"
          style="margin-top: 12px"
        >
          <n-input
            v-model:value="decisionNote"
            placeholder="审批 / 驳回理由"
            style="width: 320px"
          />
          <n-button
            type="success"
            :disabled="!decisionNote.trim()"
            :loading="busy"
            @click="mutate('ledger.reconcile.case.approve', { decision_note: decisionNote })"
            >批准</n-button
          >
          <n-button
            type="error"
            :disabled="!decisionNote.trim()"
            :loading="busy"
            @click="mutate('ledger.reconcile.case.reject', { decision_note: decisionNote })"
            >驳回</n-button
          >
        </n-space>
        <n-space v-if="canManage && selected.status === 'APPROVED'" style="margin-top: 12px">
          <n-input v-model:value="resolutionType" placeholder="处理类型" style="width: 190px" />
          <n-input v-model:value="resolutionNote" placeholder="解决说明" style="width: 300px" />
          <n-button
            type="success"
            :disabled="!resolutionNote.trim()"
            :loading="busy"
            @click="
              mutate('ledger.reconcile.case.resolve', {
                resolution_type: resolutionType,
                reason: resolutionNote
              })
            "
            >标记解决</n-button
          >
        </n-space>
        <n-space v-if="canManage && selected.status === 'RESOLVED'" style="margin-top: 12px">
          <n-input v-model:value="note" placeholder="重开原因" style="width: 300px" />
          <n-button
            type="warning"
            :disabled="!note.trim()"
            :loading="busy"
            @click="mutate('ledger.reconcile.case.reopen', { reason: note })"
            >重新打开</n-button
          >
        </n-space>
        </section><section class="secondary-section"><h3>审计事件</h3>
        <n-data-table :columns="eventColumns" :data="events" :pagination="{ pageSize: 6 }" />
        </section><section class="secondary-section"><h3>案件凭证</h3>
        <input
          v-if="canEvidence && selected.status !== 'RESOLVED'"
          type="file"
          accept=".pdf,.png,.jpg,.jpeg,.txt,.csv,application/pdf,image/png,image/jpeg,text/plain,text/csv"
          :disabled="busy"
          @change="onFile"
        />
        <n-data-table :columns="evidenceColumns" :data="evidence" :pagination="{ pageSize: 5 }" />
        <div class="muted">
          文件存入受控私有目录；下载前重新计算 SHA-256 并与 Ledger 元数据比对。
        </div>
        </section>
      </template>
      <template #footer><n-button :disabled="busy" @click="detailOpen = false">关闭</n-button></template>
    </n-drawer-content></n-drawer>
  </div>
</template>
<style scoped>
.muted {
  color: #71817a;
  font-size: 12px;
  margin-top: 10px;
}
.recon-page {
  display: grid;
  gap: 14px;
}
</style>
