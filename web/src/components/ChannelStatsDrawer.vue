<script setup lang="ts">
import { useOperationError } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NEmpty,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api } from '../api'
import { money, type Row } from '../shared/operations'
const props = defineProps<{ channelId: number; merchantId: number; channelName?: string; merchantName?:string }>()
const emit = defineEmits<{ close: [] }>()
const quota = ref<Row | null>(null),
  daily = ref<Row[]>([]),
  pending = ref<Row[]>([]),
  busy = ref(false),
  error = ref(''),
  from = ref(''),
  to = ref(''),
  scope = ref('merchant')
let generation = 0
const width = () => Math.min(820, window.innerWidth)
const day = (d: Date) => d.toISOString().slice(0, 10)
const current = computed(() =>
  scope.value === 'platform' ? quota.value?.platform : quota.value?.merchant
)
const stats = computed(() =>
  daily.value.filter(
    r => Number(r.merchant_id) === (scope.value === 'platform' ? 0 : props.merchantId)
  )
)
const pendingRows = computed(() =>
  pending.value.filter(
    r => Number(r.merchant_id) === (scope.value === 'platform' ? 0 : props.merchantId)
  )
)
const columns: DataTableColumns<Row> = [
  { title: '业务日期', key: 'stat_date', render: r => String(r.stat_date ?? '').slice(0, 10) },
  { title: '成功金额', key: 'success_amount', render: r => money(r.success_amount) },
  { title: '成功笔数', key: 'success_count' },
  { title: '准入笔数', key: 'order_count' }
]
const maxAmount = computed(() =>
  Math.max(1, ...stats.value.map(r => Number(r.success_amount) || 0))
)
async function load(days?: number) {
  const id = ++generation
  busy.value = true
  error.value = ''
  quota.value = null
  daily.value = []
  pending.value = []
  try {
    const snapshot = await api<Row>('quota.get', {
      channel_id: props.channelId,
      merchant_id: props.merchantId
    })
    if (id !== generation) return
    if (days) {
      const end = new Date(String(snapshot.business_date) + 'T00:00:00Z')
      if (!Number.isFinite(end.getTime())) throw Error('业务日期无效')
      to.value = day(end)
      end.setUTCDate(end.getUTCDate() - days + 1)
      from.value = day(end)
    }
    if (!from.value || !to.value || from.value > to.value) throw Error('请选择有效统计日期')
    const query = { channel_id: props.channelId, from_date: from.value, to_date: to.value }
    const [platform, merchant] = await Promise.all([
      api<Row>('channel.stats', { ...query, platform_only: true }),
      props.merchantId
        ? api<Row>('channel.stats', { ...query, merchant_id: props.merchantId })
        : Promise.resolve({ daily: [], pending: [] })
    ])
    if (id !== generation) return
    quota.value = snapshot
    daily.value = [...(platform.daily ?? []), ...(merchant.daily ?? [])]
    pending.value = [...(platform.pending ?? []), ...(merchant.pending ?? [])]
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) busy.value = false
  }
}
onMounted(() => {
  scope.value = props.merchantId ? 'merchant' : 'platform'
  void load(7)
})
onUnmounted(() => {
  generation++
})
useOperationError(error)
</script>
<template>
  <n-drawer class="secondary-drawer"
    :show="true"
    :width="width()"
    @update:show="
      v => {
        if (!v) emit('close')
      }
    "
    ><n-drawer-content title="通道使用统计明细" closable>
      <n-alert type="info" class="page-notice"
        >通道：{{ channelName || '通道名称暂不可用' }} ·
        {{
          merchantId ? merchantName || daily.find(r => Number(r.merchant_id) === merchantId)?.merchant_name || pending.find(r => Number(r.merchant_id) === merchantId)?.merchant_name || '商户名称暂不可用' : '平台范围'
        }}。日额度为当前业务日快照，历史统计与当前预占分别展示。</n-alert
      >
      <n-space class="page-notice"
        ><n-button :type="scope === 'platform' ? 'primary' : 'default'" @click="scope = 'platform'"
          >平台额度</n-button
        ><n-button
          v-if="merchantId"
          :type="scope === 'merchant' ? 'primary' : 'default'"
          @click="scope = 'merchant'"
          >商户额度</n-button
        ></n-space
      >

      <p v-if="busy" class="muted">正在读取真实额度和统计…</p>
      <div v-if="current" class="metric-grid">
        <article
          v-for="m in [
            { label: '日限额', value: current.daily_enabled ? money(current.limit) : '不限额' },
            { label: '成功金额', value: money(current.success_amount) },
            { label: '在途预占', value: money(current.pending_amount) },
            {
              label: '剩余额度',
              value: current.remaining == null ? '不限额' : money(current.remaining)
            }
          ]"
          :key="m.label"
          class="surface-card"
        >
          <div class="metric-label">{{ m.label }}</div>
          <div class="metric-value">{{ m.value }}</div>
          <div class="muted">{{ quota?.business_date }}</div>
        </article>
      </div>
      <section class="detail-summary">
        <h3>历史业务日统计</h3>
        <n-space align="center" class="page-notice"
          ><n-button :disabled="busy" @click="load(7)">近 7 日</n-button
          ><n-button :disabled="busy" @click="load(30)">近 30 日</n-button
          ><input v-model="from" type="date" aria-label="开始日期" /><input
            v-model="to"
            type="date"
            aria-label="结束日期"
          /><n-button type="primary" :loading="busy" @click="load()">查询</n-button></n-space
        >
        <div v-if="stats.length" class="stat-bars">
          <div v-for="r in [...stats].reverse()" :key="r.stat_date" class="stat-bar">
            <span>{{ String(r.stat_date).slice(0, 10) }}</span>
            <div class="stat-bar-track">
              <i
                :style="{ width: Math.max(0, (Number(r.success_amount) / maxAmount) * 100) + '%' }"
              />
            </div>
            <strong>{{ money(r.success_amount) }}</strong>
          </div>
        </div>
        <n-data-table
          :columns="columns"
          :data="stats"
          :loading="busy"
          :pagination="{ pageSize: 10 }"
          size="small"
        />
      </section>
      <section class="detail-summary">
        <h3>当前预占记录</h3>
        <p v-for="r in pendingRows" :key="r.merchant_id">
          预占金额：{{ money(r.pending_amount) }} · 笔数：{{ r.pending_count }}
        </p>
        <n-empty v-if="!pendingRows.length && !busy" description="当前范围无预占统计记录" />
      </section> </n-drawer-content
  ></n-drawer>
</template>
