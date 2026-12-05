<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { NPopover } from 'naive-ui'
const props = defineProps<{ text: string; maxWidth?: string; monospace?: boolean }>()
const target = ref<HTMLElement | null>(null)
const overflow = ref(false)
let observer: ResizeObserver | undefined
function measure() {
  overflow.value = !!target.value && target.value.scrollWidth > target.value.clientWidth
}
watch(() => props.text, () => nextTick(measure))
onMounted(() => {
  observer = new ResizeObserver(measure)
  if (target.value) observer.observe(target.value)
  measure()
})
onUnmounted(() => observer?.disconnect())
</script>
<template>
  <n-popover trigger="hover" placement="top-start" :disabled="!overflow" :show-arrow="true">
    <template #trigger>
      <span ref="target" class="overflow-text" :class="{ monospace }"
        :style="{ maxWidth: maxWidth ?? '100%' }">{{ text }}</span>
    </template>
    <div class="full-text">{{ text }}</div>
  </n-popover>
</template>
<style scoped>
.overflow-text{display:block;min-width:0;width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.monospace{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12px;font-variant-numeric:tabular-nums}
.full-text{max-width:min(520px,80vw);white-space:pre-wrap;overflow-wrap:anywhere;font-size:13px;line-height:1.6;user-select:text}
</style>
