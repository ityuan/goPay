<script setup lang="ts">
import { useOperationError } from '../shared/operationMessages'
import { onMounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, NTag, type DataTableColumns } from 'naive-ui'
import {statusLabel} from '../shared/operations'
import { api } from '../api'
type Item = { name: string; status: string; duration_ms: number }
const rows = ref<Item[]>([]),
  at = ref(''),
  busy = ref(false),
  error = ref('')
const columns: DataTableColumns<Item> = [
  { title: '服务', key: 'name' },
  { title: '状态', key: 'status',render:r=>statusLabel(r.status) },
  { title: '耗时(ms)', key: 'duration_ms' }
]
async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  rows.value = []
  try {
    const r = await api<{ items: Item[]; checked_at: string }>('health.overview')
    rows.value = r.items
    at.value = r.checked_at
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
  <section class="surface-card">
    <n-alert type="info"
      >检查管理 API、五个 RPC
      的数据库就绪情况及对象存储最近监控结果；对象存储未启用不计入故障。未探测交易
      Worker、支付上游、银行或公网入口，不等于生产可用。</n-alert
    >
    <div class="section-head">
      <p>检查时间 {{ at || '—' }}</p>
      <n-button :loading="busy" @click="load">立即检查</n-button>
    </div>
    <n-tag
      v-if="rows.length"
      :type="rows.every(r => r.status === 'READY' || r.status === 'DISABLED') ? 'success' : 'error'"
      >{{ rows.filter(r => r.status === 'READY').length }} /
      {{ rows.filter(r => r.status !== 'DISABLED').length }} 就绪</n-tag
    ><n-data-table :columns="columns" :data="rows" :loading="busy" size="small" />
  </section>
</template>
