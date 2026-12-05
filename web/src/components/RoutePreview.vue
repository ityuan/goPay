<script setup lang="ts">
import EntitySelect from '../shared/EntitySelect.vue'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NInputNumber,
  NSpace,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import { h } from 'vue'
import { api } from '../api'
import type { Row } from '../shared/operations'
const props = defineProps<{ group: Row; methodCode: string }>()
const merchant = ref<number | null>(null),
  amount = ref<number | null>(null),
  result = ref<Row | null>(null),
  error = ref(''),
  busy = ref(false)
const channels = ref<Row[]>([])
onMounted(async()=>{try{const rows=await api<Row[]>('channel.list');if(generation===0)channels.value=rows}catch{/* Names are supplementary; server eligibility remains authoritative. */}})
let generation = 0
const records = computed<Row[]>(() => {
  if (!result.value) return []
  const eligible = result.value.eligible ?? [],
    rejected = result.value.rejected ?? []
  return (props.group.members ?? []).map((m: Row) => {
    const e = eligible.find((r: Row) => r.channel_id === m.channel_id),
      r = rejected.find((r: Row) => r.channel_id === m.channel_id)
    return {
      ...m,
      channel_name:e?.channel_name || r?.channel_name || m.channel_name || channels.value.find(c=>c.id===m.channel_id)?.name || '通道名称暂不可用',
      eligible: !!e,
      probability: e?.probability,
      reason: e ? '通过当前双层限制' : (r?.reason ?? '基础条件不满足（通道、授权、插件或配置）')
    }
  })
})
const columns: DataTableColumns<Row> = [
  { title: '候选通道', key: 'channel_name', minWidth:160 },
  {
    title: '当前资格',
    key: 'eligible',
    render: r =>
      h(NTag, { type: r.eligible ? 'success' : 'warning', size: 'small' }, () =>
        r.eligible ? '可用' : '不可用'
      )
  },
  { title: '权重', key: 'weight' },
  {
    title: '相对概率',
    key: 'probability',
    render: r => (typeof r.probability === 'number' ? (100 * r.probability).toFixed(2) + '%' : '—')
  },
  { title: '规则结果', key: 'reason', minWidth: 200 }
]
async function run() {
  if (busy.value) return
  error.value = ''
  result.value = null
  const mid = merchant.value,
    n = amount.value
  if (
    !mid ||
    !Number.isSafeInteger(mid) ||
    mid < 1 ||
    n == null ||
    !Number.isFinite(n) ||
    n <= 0 ||
    !Number.isSafeInteger(Math.round(n * 100)) ||
    Math.abs(n * 100 - Math.round(n * 100)) > 1e-6 ||
    !props.methodCode
  ) {
    error.value = '请输入商户 ID、有效交易金额，且通道组须有关联支付方式'
    return
  }
  const id = ++generation
  busy.value = true
  try {
    const v = await api<Row>('route.preview', {
      merchant_id: mid,
      group_id: props.group.id,
      payment_method: props.methodCode,
      amount: Math.round(n * 100)
    })
    if (id === generation) result.value = v
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) busy.value = false
  }
}
onUnmounted(() => {
  generation++
})
</script>
<template>
  <section class="detail-summary">
    <h3>真实路由资格预览</h3>
    <n-alert type="info" class="page-notice"
      >服务端按当前商户授权、支付方式、通道状态、插件配置、日额度、单笔额度和频率评估；只读事务，不预占、不派发、不推进轮询。预览不是未来交易保证。</n-alert
    >
    <div class="filterbar">
      <div class="filter-field">
        <label>商户</label
        ><EntitySelect v-model:value="merchant" kind="merchant" :disabled="busy" placeholder="选择商户" />
      </div>
      <div class="filter-field">
        <label>支付方式</label><n-input :value="methodCode" readonly />
      </div>
      <div class="filter-field">
        <label>交易金额（元）</label
        ><n-input-number v-model:value="amount" :min="0.01" :precision="2" :disabled="busy" />
      </div>
      <n-button type="primary" :loading="busy" @click="run">评估</n-button>
    </div>
    <n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template v-if="result"
      ><div class="secondary-context"><strong>评估通过 {{ result.eligible?.length ?? 0 }} 个通道</strong><span>{{ result.strategy === 'WEIGHTED_RANDOM' ? '按相对权重分配概率' : result.strategy === 'FIXED' ? '固定通道' : '轮询路由' }}</span></div><p class="muted">评估时间 {{ result.evaluated_at }} · {{ result.strategy }}</p>
      <n-alert v-if="!result.eligible?.length" type="warning">当前没有符合条件的通道。</n-alert
      ><n-data-table
        :columns="columns"
        :data="records"
        :pagination="false"
        :scroll-x="620"
        size="small"
    /></template>
  </section>
</template>
