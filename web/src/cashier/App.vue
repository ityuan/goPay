<script setup lang="ts">
import { NAlert, NCard } from 'naive-ui'
import Cashier from '../components/Cashier.vue'
defineProps<{ token: string }>()
</script>
<template>
  <Cashier v-if="token" :key="token" :token="token" />
  <main v-else class="missing-payment">
    <n-card title="GoPay 安全收银台"
      ><n-alert type="warning"
        >支付链接缺失或格式无效。请返回商户获取新的有效链接，不要重复付款。</n-alert
      ></n-card
    >
  </main>
</template>
<style scoped>
.missing-payment {
  max-width: 520px;
  margin: 12vh auto;
  padding: 20px;
}
</style>
