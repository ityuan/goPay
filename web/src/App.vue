<script setup lang="ts">
import { defineAsyncComponent, onMounted, onUnmounted, ref } from 'vue'
import { NConfigProvider, NMessageProvider } from 'naive-ui'
import { parseLocation, pageHash } from './route'
import './styles/theme.css'
import './styles/secondary.css'
const Admin = defineAsyncComponent(() => import('./admin/App.vue'))
const Merchant = defineAsyncComponent(() => import('./merchant/App.vue'))
const Cashier = defineAsyncComponent(() => import('./cashier/App.vue'))
const route = ref(parseLocation(location.pathname, location.hash))
function sync() {
  route.value = parseLocation(location.pathname, location.hash)
}
function navigate(page: string) {
  if (route.value.area !== 'cashier') {
    location.hash = pageHash(route.value.area, page)
    sync()
  }
}
onMounted(() => window.addEventListener('hashchange', sync))
onUnmounted(() => window.removeEventListener('hashchange', sync))
const theme = {
  common: {
    primaryColor: '#079447',
    primaryColorHover: '#0ca653',
    primaryColorPressed: '#087a3c',
    primaryColorSuppl: '#079447',
    borderRadius: '6px',
    fontFamily: 'Inter, system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif'
  }
}
</script>
<template>
  <n-config-provider :theme-overrides="theme">
    <n-message-provider :max="4" placement="top">
    <Admin v-if="route.area === 'admin'" :page-key="route.page" @navigate="navigate" />
    <Merchant v-else-if="route.area === 'merchant'" :page-key="route.page" @navigate="navigate" />
    <Cashier v-else :key="route.token" :token="route.token" />
    </n-message-provider>
  </n-config-provider>
</template>
