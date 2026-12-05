<script setup lang="ts">
import { NButton } from 'naive-ui'
import { useOperationMessages } from './operationMessages'
const props = defineProps<{ value?: string; label?: string }>()
const message = useOperationMessages()
async function copy() {
  if (!props.value) return
  try { await navigator.clipboard.writeText(props.value); message.success('已复制') }
  catch { message.error('复制失败，请手动选中文本复制') }
}
</script>
<template>
  <n-button quaternary size="tiny" :disabled="!value" :title="label ?? '复制'" :aria-label="label ?? '复制'" style="flex-shrink:0;min-width:28px;min-height:28px" @click="copy">
    <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" /></svg>
  </n-button>
</template>
