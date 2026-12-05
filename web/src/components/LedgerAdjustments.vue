<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, h, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NDataTable,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NTag,
  NGrid,
  NGridItem,
  NStatistic,
  type DataTableColumns
} from 'naive-ui'
import {statusLabel} from '../shared/operations'
import { api, has, type Identity } from '../api'
const feedback = useOperationMessages()

type Account = { id: number; account_key: string; account_type: string; currency: string }
type Line = {
  account_id: number
  direction: 'DEBIT' | 'CREDIT'
  amount: number
  currency: string
  memo: string
}
type Adjustment = {
  adjustment_no: string
  adjustment_type: string
  source_journal_no: string
  case_no: string
  currency: string
  total_amount: number
  reason: string
  status: string
  maker_id: string
  checker_id: string
  journal_no: string
  version: number
  created_at: string
  lines: Line[]
}
const props = defineProps<{ identity: Identity }>()
type Report = {
  total: number
  draft: number
  pending_approval: number
  approved: number
  rejected: number
  posted: number
  cancelled: number
  posted_amount: number
  posted_reversals: number
  oldest_pending_minutes: number
}
const rows = ref<Adjustment[]>([]),
  accounts = ref<Account[]>([]),
  report = ref<Report | null>(null),
  selected = ref<Adjustment | null>(null),
  loading = ref(false),
  busy = ref(false),
  error = ref('')
const type = ref('MANUAL_ADJUSTMENT'),
  source = ref(''),
  caseNo = ref(''),
  reason = ref(''),
  currency = ref('CNY'),
  amount = ref<number | null>(null)
const debitAccount = ref<number | null>(null),
  creditAccount = ref<number | null>(null),
  decisionNote = ref('')
const canCreate = computed(() => has(props.identity, 'ledger:adjustment:create'))
const canApprove = computed(() => has(props.identity, 'ledger:adjustment:approve'))
const canPost = computed(() => has(props.identity, 'ledger:adjustment:post'))
const isReversal = computed(() => type.value === 'JOURNAL_REVERSAL')
const accountOptions = computed(() =>
  accounts.value
    .filter(a => a.currency === currency.value)
    .map(a => ({ label: `${a.id} · ${a.account_key} (${a.account_type})`, value: a.id }))
)
const key = () => crypto.randomUUID().replaceAll('-', '')
async function refresh() {
  loading.value = true
  error.value = ''
  try {
    const [list, summary, accountList] = await Promise.all([
      api<Adjustment[]>('ledger.adjustment.list', { status: '', adjustment_type: '' }),
      api<Report>('ledger.adjustment.report'),
      api<Account[]>('ledger.adjustment.accounts', { currency: currency.value })
    ])
    rows.value = list
    report.value = summary
    accounts.value = accountList
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}
async function create() {
  if (busy.value || !reason.value.trim()) return
  if (isReversal.value && !source.value.trim()) return
  if (
    !isReversal.value &&
    (!amount.value ||
      amount.value <= 0 ||
      !debitAccount.value ||
      !creditAccount.value ||
      debitAccount.value === creditAccount.value)
  )
    return
  busy.value = true
  error.value = ''
  try {
    const body: any = {
      request_key: key(),
      adjustment_type: type.value,
      source_journal_no: isReversal.value ? source.value.trim() : '',
      case_no: caseNo.value.trim(),
      currency: currency.value,
      total_amount: amount.value || 0,
      reason: reason.value.trim()
    }
    if (!isReversal.value)
      body.lines = [
        {
          account_id: debitAccount.value,
          direction: 'DEBIT',
          amount: amount.value,
          currency: currency.value,
          memo: 'Manual adjustment'
        },
        {
          account_id: creditAccount.value,
          direction: 'CREDIT',
          amount: amount.value,
          currency: currency.value,
          memo: 'Manual adjustment'
        }
      ]
    selected.value = await api<Adjustment>('ledger.adjustment.create', body)
    feedback.success('调账申请已创建')
    source.value = ''
    caseNo.value = ''
    reason.value = ''
    amount.value = null
    await refresh()
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function act(action: string, extra: Record<string, unknown> = {}) {
  if (!selected.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    selected.value = await api<Adjustment>('ledger.adjustment.' + action, {
      adjustment_no: selected.value.adjustment_no,
      expected_version: selected.value.version,
      request_key: key(),
      reason: decisionNote.value,
      ...extra
    })
    feedback.success('处理结果已保存')
    decisionNote.value = ''
    await refresh()
    selected.value =
      rows.value.find(x => x.adjustment_no === selected.value?.adjustment_no) || selected.value
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
const columns: DataTableColumns<Adjustment> = [
  { title: '申请编号', key: 'adjustment_no', width: 190 },
  { title: '类型', key: 'adjustment_type', width: 170 },
  { title: '币种 / 金额（分）', key: 'total', render: r => r.currency + ' / ' + r.total_amount },
  {
    title: '状态',
    key: 'status',
    render: r =>
      h(
        NTag,
        {
          type:
            r.status === 'POSTED'
              ? 'success'
              : r.status === 'PENDING_APPROVAL'
                ? 'warning'
                : 'default'
        },
        () => statusLabel(r.status)
      )
  },
  { title: 'Maker', key: 'maker_id' },
  { title: 'Checker', key: 'checker_id' },
  { title: 'Journal', key: 'journal_no' },
  { title: '版本', key: 'version' },
  {
    title: '操作',
    key: 'action',
    render: r =>
      h(
        NButton,
        {
          text: true,
          type: 'primary',
          onClick: () => {
            selected.value = r
            decisionNote.value = ''
          }
        },
        () => '查看 / 处理'
      )
  }
]
const lineColumns: DataTableColumns<Line> = [
  { title: '账户 ID', key: 'account_id' },
  { title: '方向', key: 'direction' },
  { title: '金额（最小货币单位）', key: 'amount' },
  { title: '币种', key: 'currency' },
  { title: '备注', key: 'memo' }
]
onMounted(refresh)
</script>
<template>
  <div style="display: grid; gap: 14px">
    <n-alert v-if="error" type="error" closable @close="error = ''">{{ error }}</n-alert>
    <n-card title="Ledger 调账与冲正申请" :segmented="{ content: true }">
      <n-space wrap align="center" style="margin-bottom: 12px">
        <n-select
          v-model:value="type"
          :options="[
            { label: '人工调账', value: 'MANUAL_ADJUSTMENT' },
            { label: '全额 Journal 冲正', value: 'JOURNAL_REVERSAL' }
          ]"
          style="width: 190px"
        />
        <n-input
          v-if="isReversal"
          v-model:value="source"
          placeholder="原始 Journal No"
          style="width: 230px"
        />
        <n-input
          v-else
          v-model:value="caseNo"
          placeholder="关联案件号（可选）"
          style="width: 190px"
        />
        <n-input v-model:value="reason" placeholder="调整原因 / 业务依据" style="width: 260px" />
      </n-space>
      <n-space v-if="!isReversal" wrap align="center" style="margin-bottom: 12px">
        <n-select
          v-model:value="currency"
          :options="[{ label: 'CNY', value: 'CNY' }]"
          style="width: 100px"
        />
        <n-input-number v-model:value="amount" :min="1" :precision="0" placeholder="金额（分）" />
        <n-select
          v-model:value="debitAccount"
          :options="accountOptions"
          filterable
          placeholder="借方账户"
          style="width: 260px"
        />
        <n-select
          v-model:value="creditAccount"
          :options="accountOptions"
          filterable
          placeholder="贷方账户"
          style="width: 260px"
        />
      </n-space>
      <n-button v-if="canCreate" type="primary" :loading="busy" @click="create"
        >创建 DRAFT 申请</n-button
      >
      <n-button style="margin-left: 8px" @click="refresh" :loading="loading">刷新</n-button>
      <p style="color: #71817a; font-size: 12px">
        金额单位为分。冲正分录由 Ledger 根据原 Journal
        自动生成；人工调账必须借贷平衡。创建不会改变账户余额。
      </p>
    </n-card>
    <n-grid v-if="report" :cols="4" :x-gap="12" :y-gap="12" responsive="screen"
      ><n-grid-item
        ><n-card
          ><n-statistic label="待审批" :value="report.pending_approval" /></n-card></n-grid-item
      ><n-grid-item
        ><n-card><n-statistic label="已过账" :value="report.posted" /></n-card></n-grid-item
      ><n-grid-item
        ><n-card
          ><n-statistic
            label="过账总额（分）"
            :value="report.posted_amount" /></n-card></n-grid-item
      ><n-grid-item
        ><n-card
          ><n-statistic
            label="最老待处理（分钟）"
            :value="report.oldest_pending_minutes" /></n-card></n-grid-item></n-grid
    >\n
    <n-card title="调账申请队列"
      ><n-data-table
        :columns="columns"
        :data="rows"
        :loading="loading"
        :pagination="{ pageSize: 10 }"
        :scroll-x="1100"
    /></n-card>
    <n-card v-if="selected" :title="'申请详情 · ' + selected.adjustment_no">
      <p>
        状态：{{ statusLabel(selected.status) }}　版本：{{ selected.version }}　Maker：{{
          selected.maker_id
        }}　Checker：{{ selected.checker_id }}
      </p>
      <p>
        类型：{{ selected.adjustment_type }}　来源 Journal：{{
          selected.source_journal_no || '—'
        }}　案件：{{ selected.case_no || '—' }}
      </p>
      <p>
        金额：{{ selected.currency }} {{ selected.total_amount }}（分）　原因：{{ selected.reason }}
      </p>
      <n-data-table :columns="lineColumns" :data="selected.lines || []" :pagination="false" />
      <n-space wrap style="margin-top: 14px">
        <n-button
          v-if="canCreate && ['DRAFT', 'REJECTED'].includes(selected.status)"
          :loading="busy"
          type="warning"
          @click="act('submit', { reason: '提交独立审批' })"
          >提交审批</n-button
        >
        <n-input
          v-if="canApprove && selected.status === 'PENDING_APPROVAL'"
          v-model:value="decisionNote"
          placeholder="审批意见"
          style="width: 240px"
        />
        <n-button
          v-if="canApprove && selected.status === 'PENDING_APPROVAL'"
          type="success"
          :disabled="!decisionNote.trim()"
          :loading="busy"
          @click="act('approve', { decision_note: decisionNote })"
          >批准</n-button
        >
        <n-button
          v-if="canApprove && selected.status === 'PENDING_APPROVAL'"
          type="error"
          :disabled="!decisionNote.trim()"
          :loading="busy"
          @click="act('reject', { decision_note: decisionNote })"
          >驳回</n-button
        >
        <n-button
          v-if="canPost && selected.status === 'APPROVED'"
          type="primary"
          :loading="busy"
          @click="act('post')"
          >执行 Ledger 过账</n-button
        >
        <n-button
          v-if="canCreate && selected.status === 'DRAFT'"
          type="error"
          secondary
          :loading="busy"
          @click="act('cancel')"
          >取消草稿</n-button
        >
        <n-button @click="selected = null">关闭</n-button>
      </n-space>
      <n-alert type="warning" style="margin-top: 12px"
        >过账会在单个 MySQL 事务内写入 Journal、Entry、账户累计额、申请状态和审计事件；冲正同时将原
        账务凭证标记为“已冲正”。不可撤销。</n-alert
      >
    </n-card>
  </div>
</template>
