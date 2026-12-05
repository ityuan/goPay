<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NSelect } from 'naive-ui'
import { api } from '../api'
import type { Loader, Row } from './operations'
const props = defineProps<{
  value: number | null
  kind: 'merchant' | 'channel'
  load?: Loader
  action?: string
  disabled?: boolean
  placeholder?: string
  id?: string
}>()
const emit = defineEmits<{ 'update:value': [value: number | null] }>()
const rows = ref<Row[]>([]), loading = ref(false), error = ref('')
let disposed = false
const options = computed(() => [...new Map(rows.value.map(row => {
  const id = Number(row.id ?? row.channel_id)
  const name = row.name ?? row.channel_name ?? ''
  const code = row.code ?? row.channel_code ?? row.merchant_code ?? ''
  return [id, { label: (props.kind === 'channel' ? [name, code] : [name, code, '#' + id]).filter(Boolean).join(' · ') || '名称暂不可用', value: id }] as const
}).filter(([id]) => Number.isSafeInteger(id) && id > 0)).values()])
async function refresh() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    const result = await (props.load ?? api)(props.action ?? (props.kind === 'merchant' ? 'merchant.list' : 'channel.list'), {})
    if (!Array.isArray(result)) throw Error('选项数据格式错误')
    if (!disposed) rows.value = result
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally { if (!disposed) loading.value = false }
}
onMounted(refresh)
onUnmounted(() => { disposed = true })
</script>
<template>
  <div style="min-width: 220px">
    <n-select :value="value" :input-props="{ id }" :options="options" filterable clearable
      :loading="loading" :disabled="disabled || loading"
      :placeholder="placeholder ?? (kind === 'merchant' ? '全部商户' : '全部通道')"
      @update:value="value => emit('update:value', value)">
      <template #empty>{{ error ? '选项加载失败' : '暂无可选记录' }}</template>
    </n-select>
    <n-alert v-if="error" type="warning" style="margin-top: 6px">{{ error }}
      <n-button text @click="refresh">重试</n-button>
    </n-alert>
  </div>
</template>
