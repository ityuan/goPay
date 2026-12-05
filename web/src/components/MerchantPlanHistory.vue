<script setup lang="ts">
import { useOperationError } from '../shared/operationMessages'
import { onMounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, type DataTableColumns } from 'naive-ui'
import { api } from '../api'
import { money,statusLabel, type Row } from '../shared/operations'
const props = defineProps<{ merchantId: number }>(),
  rows = ref<Row[]>([]),
  busy = ref(false),
  error = ref('')
const columns: DataTableColumns<Row> = [
  { title: '计划时间', key: 'due_at' },
  { title: '策略版本', key: 'policy_version' },
  { title: '应付', key: 'payable_minor', render: r => money(r.payable_minor) },
  { title: '已预占', key: 'reserved_minor', render: r => money(r.reserved_minor) },
  { title: '建议金额', key: 'suggested_minor', render: r => money(r.suggested_minor) },
  { title: '结果', key: 'state',render:r=>statusLabel(r.state) }
]
async function load() {
  busy.value = true
  error.value = ''
  try {
    rows.value = await api<Row[]>('ledger.settlement-plan.list', { merchant_id: props.merchantId })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
onMounted(load)
useOperationError(error)
</script>
<template>
  <section class="detail-summary">
    <h3>周期结算建议快照</h3>
    <n-alert type="info"
      >从当前配置版本生效时间起按 UTC 每 24
      小时计算周期。快照仅供审批参考；不表示实际银行可用资金。</n-alert
    ><n-button :loading="busy" @click="load">刷新</n-button
    ><n-data-table :data="rows" :columns="columns" :loading="busy" :scroll-x="700" size="small" />
  </section>
</template>
