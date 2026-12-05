<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NModal,
  NSelect,
  NDatePicker,
  NForm,
  NFormItem,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import {statusLabel,type Row} from '../shared/operations'
const feedback = useOperationMessages()
const props = defineProps<{ identity: Identity }>()
const rows = ref<Row[]>([]),
  batch = ref<string | null>(null),
  candidates = ref<Row[]>([]),
  due = ref<number | null>(null),
  reason = ref(''),
  show = ref(false),
  busy = ref(false),
  error = ref(''),
  pending = ref<Record<string, unknown> | null>(null)
const columns: DataTableColumns<Row> = [
  { title: '批次', key: 'batch_no' },
  { title: '计划时间', key: 'due_at' },
  { title: '状态', key: 'state',render:r=>statusLabel(r.state) },
  { title: '尝试次数', key: 'attempts' },
  { title: '最近结果', key: 'last_result' },
  { title: '操作员', key: 'actor_id' }
]
async function load() {
  try {
    rows.value = await api<Row[]>('ledger.settlement-task.list')
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function open() {
  batch.value = null
  due.value = Date.now()
  reason.value = ''
  pending.value = null
  error.value = ''
  show.value = true
  candidates.value=[]
  try {candidates.value=(await api<Row[]>('ledger.settlement.list',{state:'MATCHED'})).filter(r=>r.state==='MATCHED'&&r.total_lines>0&&r.total_lines===r.matched_lines)}catch(e){error.value=(e as Error).message}
}
async function create() {
  if (busy.value) return
  try {
    if (!pending.value) {
      const d = due.value === null ? new Date(NaN) : new Date(due.value)
      if (!batch.value?.trim() || !reason.value.trim() || !Number.isFinite(d.getTime()))
        throw Error('请选择计划时间并输入批次及原因')
      pending.value = {
        batch_no: batch.value!.trim(),
        due_at: d.toISOString(),
        reason: reason.value.trim()
      }
    }
    busy.value = true
    error.value = ''
    await api('ledger.settlement-task.create', pending.value)
    feedback.success('清算任务已创建')
    show.value = false
    pending.value = null
    await load()
  } catch (e) {
    error.value = (e as Error).message + '；若提交结果未知，请保持原参数。'
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>
<template>
  <section class="surface-card">
    <n-alert type="warning" class="page-notice"
      >只对人工确认的已完整匹配 GoPay 标准账单执行现有清算过账。Worker
      须单独启动；不调用银行转账。重复提交使用同一批次及原参数。</n-alert
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><n-space
      ><n-button @click="load">刷新任务</n-button
      ><n-button v-if="has(props.identity, 'ledger:settlement:write')" type="primary" @click="open"
        >新建清算任务</n-button
      ></n-space
    ><n-data-table :columns="columns" :data="rows" :pagination="{ pageSize: 20 }" size="small" />
  </section>
  <n-modal class="secondary-dialog"
    :show="show"
    preset="card"
    title="确认清算任务"
    style="width: min(520px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><n-form label-placement="top" :disabled="busy || !!pending">
    <n-form-item label="已完整匹配的账单批次" required><n-select v-model:value="batch" :options="candidates.map(r=>({label:r.batch_no+' · '+String(r.statement_date).slice(0,10),value:r.batch_no}))" filterable placeholder="选择已匹配账单" /></n-form-item>
    <n-form-item label="计划执行时间（本地时间）" required><n-date-picker v-model:value="due" type="datetime" clearable style="width:100%" /></n-form-item>
    <n-form-item label="审批依据及操作原因" required><n-input v-model:value="reason" type="textarea" :maxlength="256" show-count /></n-form-item></n-form>
    <div v-if="batch" class="secondary-context"><strong>{{ batch }}</strong><span>仅安排账单清算过账</span></div>
    <n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="show = false">关闭</n-button
        ><n-button :loading="busy" type="primary" @click="create">确认安排过账</n-button></n-space
      ></template
    ></n-modal
  >
</template>
