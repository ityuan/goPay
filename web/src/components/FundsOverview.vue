<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, NEmpty, type DataTableColumns } from 'naive-ui'
import EntitySelect from '../shared/EntitySelect.vue'
import { api } from '../api'
import { money, type Row } from '../shared/operations'
const props = defineProps<{ merchantId?: number }>()
const merchant = ref<number | null>(props.merchantId ?? null),
  result = ref<Row | null>(null),
  loading = ref(false),
  error = ref('')
let generation = 0
const metrics = computed(() => {
  const r = result.value
  if (!r) return []
  return [
    { label: '商户应付账面净额', value: r.merchant_payable, note: '贷方累计减借方累计' },
    ...(r.merchant_id === 0
      ? [
          { label: '通道应收账面净额', value: r.channel_receivable, note: '借方累计减贷方累计' },
          { label: '银行科目账面净额', value: r.bank_book_balance, note: '非实际银行账户余额' }
        ]
      : [])
  ]
})
const columns: DataTableColumns<Row> = [
  { title: '会计科目类别', key: 'account_type' },
  { title: '账户数量', key: 'count' },
  { title: '借方累计', key: 'debit_total', render: r => money(r.debit_total) },
  { title: '贷方累计', key: 'credit_total', render: r => money(r.credit_total) },
  { title: '借减贷净额', key: 'net_debit', render: r => money(r.net_debit) }
]
async function load() {
  if (loading.value) return
  const id = ++generation
  result.value = null
  error.value = ''
  const mid = props.merchantId ?? merchant.value ?? 0
  if (!Number.isSafeInteger(mid) || mid < 0) {
    error.value = '商户 ID 无效'
    return
  }
  loading.value = true
  try {
    const v = await api<Row>('ledger.funds.overview', { merchant_id: mid, currency: 'CNY' })
    if (id === generation) result.value = v
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) loading.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  generation++
})
</script>
<template>
  <section class="surface-card">
    <n-alert type="info" class="page-notice"
      >以下为全部启用会计账户的同一数据库快照，非真实银行余额、可出款金额或第三方清算回单。应付账面净额不等于可用余额；实际资金验收留待本地运行。</n-alert
    >
    <div class="filterbar">
      <div v-if="!merchantId" class="filter-field">
        <label>商户（空为全平台）</label
        ><EntitySelect v-model:value="merchant" kind="merchant" :disabled="loading" />
      </div>
      <n-button type="primary" :loading="loading" @click="load">查询资金总览</n-button>
    </div>
    <n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template v-if="result"
      ><p class="muted">
        账面快照：{{ result.as_of }} · {{ result.currency }} · {{ result.account_count }} 个账户
      </p>
      <div class="metric-grid">
        <article v-for="m in metrics" :key="m.label" class="surface-card">
          <div class="metric-label">{{ m.label }}</div>
          <div class="metric-value">{{ money(m.value) }}</div>
          <p class="muted">{{ m.note }}</p>
        </article>
      </div>
      <section class="detail-summary">
        <h3>科目汇总</h3>
        <n-data-table
          :columns="columns"
          :data="result.accounts ?? []"
          :pagination="false"
          :scroll-x="660"
          size="small"
        /></section></template
    ><n-empty v-else-if="!loading && !error" description="暂无账面数据" />
  </section>
</template>
