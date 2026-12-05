<script setup lang="ts">
import { computed } from 'vue'
import alipayIcon from '../assets/payment-methods/alipay.svg'
import wechatPayIcon from '../assets/payment-methods/wechat-pay.svg'
const props = defineProps<{ code?: string }>()
const source = computed(() => props.code === 'alipay' ? alipayIcon : props.code === 'wechat' ? wechatPayIcon : '')
</script>
<template>
  <span class="payment-method-icon" :class="[code, { 'brand-icon': source }]" aria-hidden="true">
    <img v-if="source" :src="source" alt="" width="30" height="30" />
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"><rect x="3" y="5" width="18" height="14" rx="2" /><path d="M3 10h18M7 15h4" /></svg>
  </span>
</template>
<style scoped>
.payment-method-icon {
  display: inline-grid;
  place-items: center;
  vertical-align: middle;
  flex-shrink: 0;
  width: 30px;
  height: 30px;
  border-radius: 6px;
  background: #eef4f0;
  color: #32714f;
}
.payment-method-icon.brand-icon { background: transparent; }
.payment-method-icon.bank { background: #eef0fb; color: #5267af; }
.payment-method-icon img { display: block; width: 100%; height: 100%; object-fit: contain; }
.payment-method-icon svg { width: 23px; height: 23px; }
</style>
