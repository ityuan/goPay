<script setup lang="ts">
import { useOperationError } from './operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NEmpty } from 'naive-ui'
import { money, statusLabel, type Loader, type Row } from './operations'
const props = defineProps<{ load: Loader; action: string }>()
const result = ref<Row | null>(null),
  loading = ref(false),
  error = ref(''),
  from = ref(''),
  to = ref('')
let disposed = false
async function refresh() {
  if (loading.value) return
  loading.value = true
  result.value = null
  error.value = ''
  try {
    const body: Record<string, unknown> = {}
    if (from.value) body.from_date = from.value
    if (to.value) body.to_date = to.value
    const data = (await props.load(props.action, body)) as Row
    if (!disposed) result.value = data
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    if (!disposed) loading.value = false
  }
}
const metrics = computed(() => [
  { name: '业务订单', value: result.value?.orders?.count, note: '按创建日期统计，笔数' },
  {
    name: '成功支付金额',
    value: result.value?.successful_payments?.amount,
    money: true,
    note: '成功支付尝试'
  },
  { name: '成功支付笔数', value: result.value?.successful_payments?.count, note: '支付尝试口径' },
  {
    name: '成功退款金额',
    value: result.value?.successful_refunds?.amount,
    money: true,
    note: '退款记录当前状态'
  }
])
const distributions = computed(() =>
  [
    { title: '业务订单状态', map: result.value?.order_statuses },
    { title: '支付尝试状态', map: result.value?.payment_statuses },
    { title: '退款状态', map: result.value?.refund_statuses }
  ].map(g => {
    const entries = Object.entries(g.map ?? {}).map(([state, v]) => ({
      state,
      count: Number((v as Row).count ?? 0)
    }))
    return { ...g, entries, total: entries.reduce((a, b) => a + b.count, 0) }
  })
)
onMounted(refresh)
onUnmounted(() => {
  disposed = true
})
useOperationError(error)
</script>
<template>
  <form class="filterbar" @submit.prevent="refresh">
    <div class="filter-field">
      <label for="overview-from">开始日期</label
      ><input id="overview-from" v-model="from" type="date" />
    </div>
    <div class="filter-field">
      <label for="overview-to">结束日期</label><input id="overview-to" v-model="to" type="date" />
    </div>
    <n-button type="primary" attr-type="submit" :loading="loading">查询统计</n-button
    ><n-button
      :disabled="loading"
      @click="
        from = '';
        to = '';
        refresh();
      "
      >近 30 日</n-button
    >
  </form>

  <p v-if="result" class="muted" style="font-size: 12px">
    {{ result.from_date }} 至 {{ result.to_date }}（UTC，创建日期）
  </p>
  <div class="metric-grid">
    <article v-for="m in metrics" :key="m.name" class="surface-card" style="margin: 0">
      <div class="metric-label">{{ m.name }}</div>
      <div class="metric-value">
        {{ m.value == null ? '—' : m.money ? money(m.value) : m.value.toLocaleString('zh-CN') }}
      </div>
      <div class="metric-note">{{ m.note }}</div>
    </article>
  </div>
  <section v-for="g in distributions" :key="g.title" class="surface-card">
    <h3 style="font-size: 15px; margin: 0 0 12px">{{ g.title }}</h3>
    <n-empty
      v-if="!g.entries.length"
      :description="loading ? '正在读取统计' : error ? '统计暂不可用' : '暂无交易数据'"
    />
    <div v-for="item in g.entries" :key="item.state" class="status-bar">
      <span>{{ statusLabel(item.state) }}</span>
      <div class="bar-track">
        <div
          class="bar-fill"
          :style="{ width: (g.total ? (100 * item.count) / g.total : 0) + '%' }"
        />
      </div>
      <strong style="text-align: right">{{ item.count.toLocaleString('zh-CN') }}</strong>
    </div>
  </section>
</template>
