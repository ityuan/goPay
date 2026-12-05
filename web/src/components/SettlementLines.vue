<script setup lang="ts">
import { useOperationError } from '../shared/operationMessages'
import { h, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, NTag, NSpace, type DataTableColumns } from 'naive-ui'
import { api } from '../api'
import { money, statusLabel, statusType, type Row } from '../shared/operations'
const props = defineProps<{ batchNo: string }>()
const rows = ref<Row[]>([]),
  busy = ref(false),
  error = ref(''),
  more = ref(false),
  after = ref(0),
  next = ref(0),
  history = ref<number[]>([])
let generation = 0
const columns: DataTableColumns<Row> = [
  { title: '行号', key: 'line_no', width: 70 },
  { title: '类型', key: 'transaction_type', width: 100 },
  { title: '支付单号', key: 'pay_no', minWidth: 140 },
  { title: '上游支付单号', key: 'provider_trade_no', minWidth: 140 },
  { title: '上游退款单号', key: 'provider_refund_no', minWidth: 140 },
  { title: '账单金额', key: 'amount', width: 120, render: r => money(r.amount) },
  {
    title: '状态',
    key: 'state',
    width: 130,
    render: r => h(NTag, { size: 'small', type: statusType(r.state) }, () => statusLabel(r.state))
  }
]
async function load() {
  const id = ++generation
  busy.value = true
  error.value = ''
  rows.value = []
  more.value = false
  try {
    const v = await api<Row>('ledger.settlement.lines', {
      batch_no: props.batchNo,
      after_line: after.value
    })
    if (id !== generation) return
    rows.value = v.items ?? []
    more.value = !!v.has_more
    next.value = Number(v.next_line ?? 0)
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) busy.value = false
  }
}
function advance() {
  if (busy.value || !more.value || next.value <= after.value) return
  history.value.push(after.value)
  after.value = next.value
  void load()
}
function back() {
  if (busy.value || !history.value.length) return
  after.value = history.value.pop() ?? 0
  void load()
}
onMounted(load)
onUnmounted(() => {
  generation++
})
useOperationError(error)
</script>
<template>
  <section class="detail-summary">
    <h3>清算账单匹配明细</h3>
    <n-data-table
      :columns="columns"
      :data="rows"
      :loading="busy"
      :pagination="false"
      :scroll-x="840"
      size="small"
    /><n-space justify="end" style="margin-top: 12px"
      ><n-button :disabled="busy" @click="load">刷新</n-button
      ><n-button :disabled="busy || !history.length" @click="back">上一页</n-button
      ><n-button :disabled="busy || !more" @click="advance">下一页</n-button></n-space
    >
  </section>
</template>
