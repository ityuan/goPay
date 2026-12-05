<script setup lang="ts">
import { computed, onErrorCaptured, ref, watch } from 'vue'
import { NAlert, NQrCode } from 'naive-ui'
import CopyButton from '../shared/CopyButton.vue'
const props = defineProps<{ value: string; size: number }>()
const failed = ref(false)
// QR version 40 at medium error correction carries at most 2331 UTF-8 bytes.
const tooLong = computed(() => new TextEncoder().encode(props.value).length > 2331)
watch(
  () => props.value,
  () => {
    failed.value = false
  }
)
onErrorCaptured(() => {
  failed.value = true
  return false
})
</script>
<template>
  <div class="payment-link-qr">
    <n-alert v-if="tooLong || failed" type="warning">
      {{
        tooLong ? '支付链接较长，无法完整生成二维码。' : '二维码生成失败。'
      }}请复制链接继续支付，或使用下方的支付按钮。
      <CopyButton :value="value" label="复制支付链接" />
    </n-alert>
    <n-qr-code
      v-else
      :value="value"
      :size="size"
      :padding="16"
      error-correction-level="M"
      type="svg"
      aria-label="支付链接二维码"
    />
  </div>
</template>
<style scoped>
.payment-link-qr {
  max-width: 100%;
  display: flex;
  justify-content: center;
}
.payment-link-qr .n-alert {
  text-align: left;
  font-size: 13px;
}
.payment-link-qr :deep(.n-qr-code) {
  min-width: 0;
  max-width: 100%;
  height: auto !important;
  box-sizing: border-box;
}
.payment-link-qr :deep(.n-qr-code > svg) {
  width: 100%;
  height: auto;
  display: block;
}
</style>
