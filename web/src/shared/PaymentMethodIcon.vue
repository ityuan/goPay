<script setup lang="ts">
defineProps<{ code?: string }>()
</script>
<template>
  <span class="payment-method-icon" :class="code" aria-hidden="true">
    <span v-if="code === 'alipay'">支</span>
    <svg v-else-if="code === 'wechat'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M14 13c-1 2-3 3-6 3l-3 2v-3c-2-1-3-3-3-5 0-4 4-7 8-7s8 3 8 7" /><path d="M22 15c0 2-1 3-2 4v2l-3-1c-4 1-7-2-7-5s3-5 6-5 6 2 6 5Z" /></svg>
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"><rect x="3" y="5" width="18" height="14" rx="2" /><path d="M3 10h18M7 15h4" /></svg>
  </span>
</template>
<style scoped>
.payment-method-icon{display:inline-grid;place-items:center;vertical-align:middle;width:30px;height:30px;border-radius:6px;background:#eef4f0;color:#32714f;font-size:23px;font-weight:650}.payment-method-icon.alipay{background:#e8f5ff;color:#168be0}.payment-method-icon.wechat{background:#e9f8ef;color:#09a34a}.payment-method-icon.bank{background:#eef0fb;color:#5267af}.payment-method-icon svg{width:23px;height:23px}
</style>
