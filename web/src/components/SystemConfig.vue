<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NSpace } from 'naive-ui'
import { has, type Identity } from '../api'
import ConfigBatch from './ConfigBatch.vue'
import StorageConfig from './StorageConfig.vue'
const props = defineProps<{ identity: Identity }>()
const ordinary = [
  { key: 'base', label: '基础配置' },
  { key: 'payment', label: '支付配置' },
  { key: 'security', label: '安全配置' },
  { key: 'notify', label: '通知配置' }
]
const storage = [
  { key: 'storage', label: '对象存储' },
  { key: 'policy', label: '存储策略' },
  { key: 'monitor', label: '服务监控' }
]
const tabs = computed(() => [
  ...(has(props.identity, 'system:config:read') ? ordinary : []),
  ...(has(props.identity, 'system:config:storage:read') ? storage : [])
])
const selected = ref(tabs.value[0]?.key ?? '')
const storageSection = computed<'storage' | 'policy' | 'monitor' | null>(() =>
  selected.value === 'storage' || selected.value === 'policy' || selected.value === 'monitor'
    ? selected.value
    : null
)
</script>
<template>
  <n-alert type="info" class="page-notice"
    >配置直接保存；对象存储在下一次文件操作时读取最新参数，监控在下一轮检查时生效。无需发布或重启服务。</n-alert
  >
  <n-space class="page-notice" wrap
    ><n-button
      v-for="tab in tabs"
      :key="tab.key"
      :type="selected === tab.key ? 'primary' : 'default'"
      @click="selected = tab.key"
      >{{ tab.label }}</n-button
    ></n-space
  >
  <StorageConfig v-if="storageSection" :identity="identity" :section="storageSection" />
  <ConfigBatch v-else-if="selected" :key="selected" :identity="identity" :group="selected" />
  <n-alert v-else type="warning">当前账号没有配置读取权限。</n-alert>
</template>
