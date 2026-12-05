<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { h, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NTag,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import { money, type Row } from '../shared/operations'
const feedback = useOperationMessages()
const props = defineProps<{ identity: Identity }>()
const merchants = ref<Row[]>([]),
  merchantId = ref<number | null>(null),
  rows = ref<Row[]>([]),
  busy = ref(false),
  loading = ref(false),
  error = ref(''),
  show = ref(false),
  decision = ref<'PREPARE' | 'REJECT'>('PREPARE'),
  selected = ref<Row | null>(null),
  reason = ref(''),
  requestKey = ref(''),
  pending = ref<Record<string, unknown> | null>(null)
const canReview = has(props.identity, 'ledger:payout:prepare')
const merchantOptions = () =>
  merchants.value
    .filter(m => m.status === 1)
    .map(m => ({ label: String(m.name) + ' · ' + String(m.code), value: Number(m.id) }))
const columns: DataTableColumns<Row> = [
  { title: '策略版本', key: 'policy_version', width: 90 },
  { title: '计划日期', key: 'due_at', minWidth: 170 },
  { title: '周期', key: 'cycle_days', width: 70, render: r => String(r.cycle_days) + ' 天' },
  { title: '账面应付', key: 'payable_minor', render: r => money(r.payable_minor) },
  { title: '已预占', key: 'reserved_minor', render: r => money(r.reserved_minor) },
  { title: '最低出款', key: 'minimum_minor', render: r => money(r.minimum_minor) },
  { title: '建议金额', key: 'suggested_minor', render: r => money(r.suggested_minor) },
  {
    title: '计划状态',
    key: 'state',
    render: r =>
      h(NTag, { type: r.state === 'REVIEW_REQUIRED' ? 'warning' : 'default', size: 'small' }, () =>
        r.state === 'REVIEW_REQUIRED' ? '待复核' : '低于门槛'
      )
  },
  {
    title: '复核/预占状态',
    key: 'action_state',
    render: r =>
      h(
        NTag,
        {
          type:
            r.action_state === 'PREPARED'
              ? 'success'
              : r.action_state === 'REVIEW_REQUIRED'
                ? 'error'
                : r.action_state === 'PREPARING'
                  ? 'warning'
                  : 'default',
          size: 'small'
        },
        () => String(r.action_state || '未处理')
      )
  },
  { title: '出款批次', key: 'payout_batch_no', minWidth: 160 },
  {
    title: '批次状态',
    key: 'payout_state',
    width: 100,
    render: r => String(r.payout_state || '—')
  },
  {
    title: '操作',
    key: 'actions',
    width: 170,
    render: r =>
      h(NSpace, { size: 6 }, () => [
        ...(canReview && r.state === 'REVIEW_REQUIRED' && !r.action_state
          ? [
              h(
                NButton,
                {
                  text: true,
                  type: 'primary',
                  size: 'small',
                  disabled: busy.value,
                  onClick: () => open(r, 'PREPARE')
                },
                () => '准备出款'
              ),
              h(
                NButton,
                {
                  text: true,
                  type: 'error',
                  size: 'small',
                  disabled: busy.value,
                  onClick: () => open(r, 'REJECT')
                },
                () => '驳回'
              )
            ]
          : []),
        ...(canReview && r.action_state === 'PREPARING' && r.decision === 'PREPARE' && r.request_key
          ? [
              h(
                NButton,
                {
                  text: true,
                  type: 'warning',
                  size: 'small',
                  disabled: busy.value,
                  onClick: () => resume(r)
                },
                () => '恢复准备'
              )
            ]
          : [])
      ])
  }
]
async function load() {
  if (!merchantId.value) return
  loading.value = true
  error.value = ''
  try {
    rows.value = await api<Row[]>('ledger.settlement-plan.list', { merchant_id: merchantId.value })
  } catch (e) {
    error.value = (e as Error).message
    rows.value = []
  } finally {
    loading.value = false
  }
}
async function init() {
  if (has(props.identity, 'merchant:read')) {
    try {
      merchants.value = await api<Row[]>('merchant.list')
      const first = merchants.value.find(m => m.status === 1)
      if (first && !merchantId.value) merchantId.value = Number(first.id)
    } catch (e) {
      error.value = (e as Error).message
    }
  }
  if (merchantId.value) await load()
}
function open(row: Row, choice: 'PREPARE' | 'REJECT') {
  selected.value = row
  decision.value = choice
  reason.value = ''
  requestKey.value = crypto.randomUUID().replaceAll('-', '')
  pending.value = null
  error.value = ''
  show.value = true
}
function resume(row: Row) {
  selected.value = row
  decision.value = 'PREPARE'
  reason.value = String(row.action_reason ?? '')
  requestKey.value = String(row.request_key ?? '')
  pending.value = {
    merchant_id: merchantId.value,
    policy_version: row.policy_version,
    due_at: row.due_at,
    request_key: requestKey.value,
    decision: 'PREPARE',
    reason: reason.value
  }
  error.value = ''
  show.value = true
}
async function submit() {
  if (busy.value || !selected.value || !merchantId.value) return
  if (!reason.value.trim()) {
    error.value = '请填写复核依据或驳回原因'
    return
  }
  if (!pending.value) {
    pending.value = {
      merchant_id: merchantId.value,
      policy_version: selected.value.policy_version,
      due_at: selected.value.due_at,
      request_key: requestKey.value,
      decision: decision.value,
      reason: reason.value.trim()
    }
  }
  busy.value = true
  error.value = ''
  try {
    await api('ledger.settlement-plan.review', pending.value)
    feedback.success('复核结果已保存')
    show.value = false
    pending.value = null
    await load()
  } catch (e) {
    error.value = (e as Error).message + '；若结果未知，请使用原请求重试，不要重新生成申请。'
  } finally {
    busy.value = false
  }
}
function close() {
  if (busy.value) return
  show.value = false
  pending.value = null
  selected.value = null
}
onMounted(init)
</script>
<template>
  <section class="surface-card">
    <n-alert type="warning" class="page-notice"
      >本页展示商户结算计划快照。准备出款会按快照金额在 Ledger 中创建 PREPARED
      余额预占；不会调用银行、不会确认到账，也不会生成银行出款成功事实。实际资金转移必须等待独立银行执行与对账验收。</n-alert
    ><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
    ><n-space align="center" style="margin: 16px 0"
      ><n-select
        v-model:value="merchantId"
        :options="merchantOptions()"
        filterable
        placeholder="选择商户"
        style="width: 280px"
        @update:value="load"
      /><n-button :loading="loading" :disabled="!merchantId" @click="load"
        >刷新计划</n-button
      ></n-space
    ><n-data-table
      :columns="columns"
      :data="rows"
      :loading="loading"
      :pagination="{ pageSize: 15 }"
      :scroll-x="1500"
      size="small"
    /><n-alert v-if="!canReview" type="info" class="page-notice"
      >当前账号只有查看权限，没有结算计划复核/预占权限。</n-alert
    >
  </section>
  <n-modal class="secondary-dialog"
    :show="show"
    preset="card"
    :title="decision === 'PREPARE' ? '复核并准备出款' : '驳回结算计划'"
    style="width: min(560px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><n-alert type="warning"
      >操作对象：{{ selected?.merchant_name || merchants.find(m=>Number(m.id)===merchantId)?.name || '商户名称暂不可用' }} · 策略版本 {{ selected?.policy_version }} · 建议金额
      {{ money(selected?.suggested_minor) }}。金额来自已保存快照，不允许在此修改。</n-alert
    >
<div class="secondary-summary"><dl><dt>商户</dt><dd>{{ selected?.merchant_name || merchants.find(m=>Number(m.id)===merchantId)?.name || '商户名称暂不可用' }}</dd><dt>计划日期</dt><dd>{{ selected?.due_at }}</dd><dt>建议金额</dt><dd>{{ money(selected?.suggested_minor) }}</dd><dt>策略版本</dt><dd>{{ selected?.policy_version }}</dd></dl></div><p>复核依据 / 驳回原因</p>
    <n-input
      v-model:value="reason"
      type="textarea"
      :maxlength="256"
      :disabled="busy || !!pending"
    /><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="close">取消</n-button
        ><n-button type="primary" :loading="busy" :disabled="!!pending && busy" @click="submit"
          >确认{{ decision === 'PREPARE' ? '准备出款' : '驳回' }}</n-button
        ></n-space
      ></template
    ></n-modal
  >
</template>
