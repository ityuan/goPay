<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NSelect, NSpace } from 'naive-ui'
import { api } from '../api'
import type { Row } from '../shared/operations'
const props = defineProps<{ pluginCode: string }>()
const choices = ref<{ label: string; value: number }[]>([]),
  channel = ref<number | null>(null),
  pay = ref(''),
  busy = ref(false),
  error = ref(''),
  result = ref<Row | null>(null),
  preflight = ref<Row | null>(null)
watch(channel, () => {
  result.value = null
  preflight.value = null
  pay.value = ''
})
onMounted(async () => {
  try {
    choices.value = (await api<Row[]>('channel.list'))
      .filter(r => r.plugin_code === props.pluginCode)
      .map(r => ({ label: r.name + ' (#' + r.id + ')', value: r.id }))
  } catch (e) {
    error.value = (e as Error).message
  }
})
async function runPreflight() {
  if (busy.value || !channel.value) return
  busy.value = true
  error.value = ''
  preflight.value = null
  result.value = null
  try {
    preflight.value = await api<Row>('channel.connection-preflight', { channel_id: channel.value })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function run() {
  if (busy.value || !channel.value || !pay.value.trim()) return
  busy.value = true
  error.value = ''
  result.value = null
  preflight.value = null
  try {
    result.value = await api<Row>('channel.connection-test', {
      channel_id: channel.value,
      pay_no: pay.value.trim()
    })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="detail-summary">
    <h3>插件连接测试</h3>
    <n-alert type="info"
      >本地预检只解密并校验已保存的插件配置、信任公钥和 HTTPS
      回调配置，不向上游发送请求、不创建支付单。真实连接测试仍要求已有派发支付单及同版本快照。</n-alert
    ><n-form label-placement="top"
      ><n-form-item label="已保存通道"
        ><n-select v-model:value="channel" :options="choices" :disabled="busy" /></n-form-item
      ><n-form-item label="已有支付单号"
        ><n-input v-model:value="pay" :disabled="busy" /></n-form-item></n-form
    ><n-space
      ><n-button type="primary" :loading="busy" :disabled="!channel" @click="runPreflight"
        >本地配置预检</n-button
      ><n-button :loading="busy" :disabled="!channel || !pay" @click="run"
        >执行已有订单只读查单</n-button
      ></n-space
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><n-alert
      v-if="preflight"
      :type="
        preflight.config_valid && preflight.can_execute
          ? 'success'
          : preflight.config_valid
            ? 'warning'
            : 'error'
      "
      >{{ preflight.outcome }} · 配置 {{ preflight.config_valid ? '有效' : '无效' }} · 可执行
      {{ preflight.can_execute ? '是' : '否' }} · 网络请求
      {{ preflight.network_request_performed ? '已发送' : '未发送' }}
      <pre class="response-pre">{{ JSON.stringify(preflight, null, 2) }}</pre></n-alert
    ><n-alert v-if="result" :type="result.outcome === 'VERIFIED_RESPONSE' ? 'success' : 'warning'"
      >{{ result.outcome }} · {{ result.duration_ms ?? '—' }} ms · 上游状态
      {{ result.provider_status ?? '未确认' }}</n-alert
    >
  </section>
</template>
