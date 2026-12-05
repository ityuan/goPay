<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import {
  NForm,
  NFormItem,
  NInputNumber,
  NSwitch,
  NButton,
  NSpace,
  NDivider,
  NTimePicker,
  NTag,
  NAlert,
  NText
} from 'naive-ui'
const props = defineProps<{ merchant: boolean; initial?: Record<string, any> }>()
const emit = defineEmits<{ change: [value: Record<string, any> | null] }>()
type Form = {
  daily: boolean
  max: number | null
  single: boolean
  min: number | null
  singleMax: number | null
  periods: { start: string; end: string }[]
  inside: boolean
  insideMinutes: number | null
  insideCount: number | null
  outside: boolean
  outsideMinutes: number | null
  outsideCount: number | null
}
const c = props.initial
const yuan = (v: unknown) => (typeof v === 'number' ? v / 100 : 0)
const form = reactive<Form>({
  daily: c?.daily_limit?.enabled ?? false,
  max: yuan(c?.daily_limit?.max_amount),
  single: c?.single_limit?.enabled ?? false,
  min: yuan(c?.single_limit?.min_amount),
  singleMax: yuan(c?.single_limit?.max_amount),
  periods: (c?.trade_periods ?? []).map((p: { start: string; end: string }) => ({ ...p })),
  inside: c?.frequency?.inside?.enabled ?? false,
  insideMinutes: c?.frequency?.inside?.window_minutes || 1,
  insideCount: c?.frequency?.inside?.max_orders || 10,
  outside: c?.frequency?.outside?.enabled ?? false,
  outsideMinutes: c?.frequency?.outside?.window_minutes || 5,
  outsideCount: c?.frequency?.outside?.max_orders || 2
})
const minute = (s: string) =>
  /^([01]\d|2[0-3]):[0-5]\d$/.test(s) ? Number(s.slice(0, 2)) * 60 + Number(s.slice(3)) : -1
const cents = (n: number | null): n is number =>
  n !== null &&
  Number.isFinite(n) &&
  n > 0 &&
  Number.isSafeInteger(Math.round(n * 100)) &&
  Math.abs(n * 100 - Math.round(n * 100)) < 1e-6
const rate = (n: number | null): n is number => n !== null && Number.isSafeInteger(n) && n > 0
const error = computed(() => {
  if (form.daily && !cents(form.max)) return '每日金额上限必须为正数，最多两位小数'
  if (form.single && (!cents(form.min) || !cents(form.singleMax) || form.min > form.singleMax))
    return '单笔金额区间无效'
  const segments: number[][] = []
  for (const p of form.periods) {
    const a = minute(p.start),
      b = minute(p.end)
    if (a < 0 || b < 0 || a === b) return '时段必须为有效 HH:mm 且起止不同'
    if (a < b) segments.push([a, b])
    else {
      segments.push([a, 1440])
      if (b > 0) segments.push([0, b])
    }
  }
  segments.sort((a, b) => a[0] - b[0])
  if (segments.some((s, i) => i > 0 && s[0] < segments[i - 1][1])) return '交易时段不可重叠'
  if (
    form.inside &&
    (!rate(form.insideMinutes) || form.insideMinutes > 1440 || !rate(form.insideCount))
  )
    return '时段内限频无效'
  if (
    form.outside &&
    (!rate(form.outsideMinutes) || form.outsideMinutes > 1440 || !rate(form.outsideCount))
  )
    return '时段外限频无效'
  return ''
})
watch(
  [form, error],
  () => {
    if (error.value) {
      emit('change', null)
      return
    }
    emit('change', {
      daily_limit: {
        enabled: form.daily,
        max_amount: form.daily ? Math.round((form.max ?? 0) * 100) : 0
      },
      single_limit: {
        enabled: form.single,
        min_amount: form.single ? Math.round((form.min ?? 0) * 100) : 0,
        max_amount: form.single ? Math.round((form.singleMax ?? 0) * 100) : 0
      },
      trade_periods: form.periods.map(p => ({ ...p })),
      frequency: {
        inside: {
          enabled: form.inside,
          window_minutes: form.insideMinutes ?? 0,
          max_orders: form.insideCount ?? 0
        },
        outside: {
          enabled: form.outside,
          window_minutes: form.outsideMinutes ?? 0,
          max_orders: form.outsideCount ?? 0
        }
      }
    })
  },
  { deep: true, immediate: true }
)
</script>
<template>
  <n-alert v-if="merchant" type="info">仅控制当前商户与当前通道，平台限制始终同时生效。</n-alert>
  <n-form label-placement="top" class="secondary-surface" style="max-width: 850px">
    <n-divider title-placement="left">日限额</n-divider>
    <n-form-item label="启用日限额"><n-switch v-model:value="form.daily" /></n-form-item>
    <n-form-item v-if="form.daily" label="每日准入金额上限（元）"
      ><n-input-number v-model:value="form.max" :min="0" :precision="2" style="width: 100%"
    /></n-form-item>
    <n-alert type="warning"
      >成功金额与在途预占共同占用日额度；明确失败或关单才释放，未知跨日保留，退款不返还成功额度。</n-alert
    >
    <n-divider title-placement="left">单笔限额</n-divider>
    <n-form-item label="启用单笔限额"><n-switch v-model:value="form.single" /></n-form-item>
    <n-space v-if="form.single"
      ><n-form-item label="最小金额（含，元）"
        ><n-input-number v-model:value="form.min" :min="0" :precision="2" /></n-form-item
      ><n-form-item label="最大金额（含，元）"
        ><n-input-number v-model:value="form.singleMax" :min="0" :precision="2" /></n-form-item
    ></n-space>
    <n-divider title-placement="left">每日交易时段</n-divider>
    <div v-for="(p, i) in form.periods" :key="i" class="period-row">
      <span class="secondary-hint">时段 {{ i + 1 }}</span>
      <n-time-picker
        :formatted-value="p.start"
        value-format="HH:mm"
        format="HH:mm"
        :clearable="false"
        @update:formatted-value="v => (p.start = v ?? '')"
        aria-label="开始时间"
      />
      <span class="secondary-hint">至</span>
      <n-time-picker
        :formatted-value="p.end"
        value-format="HH:mm"
        format="HH:mm"
        :clearable="false"
        @update:formatted-value="v => (p.end = v ?? '')"
        aria-label="结束时间"
      />
      <n-tag v-if="p.start > p.end" type="info" size="small" round>次日</n-tag>
      <n-button quaternary type="error" aria-label="删除该时段" @click="form.periods.splice(i, 1)"
        >删除</n-button
      >
    </div>
    <n-button dashed @click="form.periods.push({ start: '00:00', end: '01:00' })"
      >添加时段</n-button
    >
    <p>空列表表示全天；开始晚于结束表示跨午夜；结束不包含，禁止重叠。</p>
    <n-divider title-placement="left">下单频率</n-divider>
    <n-form-item label="交易时段限频"><n-switch v-model:value="form.inside" /></n-form-item
    ><n-space v-if="form.inside"
      ><n-input-number v-model:value="form.insideMinutes" :min="1" :max="1440" /><n-text
        >分钟最多</n-text
      ><n-input-number v-model:value="form.insideCount" :min="1" /><n-text>单</n-text></n-space
    >
    <n-form-item label="非交易时段限频"><n-switch v-model:value="form.outside" /></n-form-item
    ><n-space v-if="form.outside"
      ><n-input-number v-model:value="form.outsideMinutes" :min="1" :max="1440" /><n-text
        >分钟最多</n-text
      ><n-input-number v-model:value="form.outsideCount" :min="1" /><n-text>单</n-text></n-space
    >
    <p>时段外仍可交易；共用滚动窗口历史，修改、启停、失败、退款均不清零。</p>
    <n-alert v-if="error" type="error">{{ error }}</n-alert>
  </n-form>
</template>

<style scoped>
.period-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.period-row .n-time-picker {
  width: 132px;
}
</style>
