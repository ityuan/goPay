<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NSelect,
  NSpace,
  NSwitch,
  NTabs,
  NTabPane
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import TradeLimitForm from './TradeLimitForm.vue'
const feedback = useOperationMessages()
type Method = { id: number; code: string; name: string; status: number }
type Plugin = {
  code: string
  name: string
  method: string
  implemented: boolean
  fields: { key: string; label: string; secret: boolean; required: boolean }[]
}
const props = defineProps<{ identity: Identity }>()
const emit = defineEmits<{ navigate: [page: string] }>()
const methods = ref<Method[]>([]),
  plugins = ref<Plugin[]>([]),
  code = ref(''),
  name = ref(''),
  method = ref<number | null>(null),
  pluginCode = ref<string | null>(null),
  enabled = ref(false),
  configEnabled = ref(false),
  config = ref<Record<string, string>>({}),
  limit = ref<Record<string, any> | null>(null),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  confirm = ref(false),
  tab = ref('base')
const plugin = computed(() => plugins.value.find(p => p.code === pluginCode.value)),
  methodCode = computed(() => methods.value.find(m => m.id === method.value)?.code)
const methodOptions = computed(() =>
    methods.value.map(m => ({ label: m.name + ' · ' + m.code, value: m.id }))
  ),
  pluginOptions = computed(() =>
    plugins.value
      .filter(p => p.method === methodCode.value)
      .map(p => ({ label: p.name + ' · ' + p.code, value: p.code }))
  )
watch(method, () => {
  pluginCode.value = null
})
watch(pluginCode, () => {
  config.value = {}
  enabled.value = false
})
let disposed = false
async function load() {
  loading.value = true
  error.value = ''
  try {
    const [m, p] = await Promise.all([api<Method[]>('method.list'), api<Plugin[]>('plugin.list')])
    if (!disposed) {
      methods.value = m
      plugins.value = p
    }
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    loading.value = false
  }
}
function payload() {
  if (!has(props.identity, 'channel:write')) throw Error('没有通道写入权限')
  if (
    !/^[A-Za-z0-9_-]{2,64}$/.test(code.value) ||
    !name.value.trim() ||
    !method.value ||
    !plugin.value ||
    plugin.value.method !== methodCode.value ||
    !limit.value
  )
    throw Error('请检查基本信息、插件及交易限制')
  if (enabled.value && !plugin.value.implemented) throw Error('未实现适配器不能启用')
  const out: Record<string, unknown> = {
    id: 0,
    code: code.value,
    name: name.value.trim(),
    method_id: method.value,
    plugin_code: plugin.value.code,
    status: enabled.value ? 1 : 0,
    trade_limit: limit.value,
    version: 0
  }
  if (configEnabled.value) {
    const fields = plugin.value.fields
    if (fields.some(f => f.required && !config.value[f.key]?.trim()))
      throw Error('请填写所有必填插件参数')
    out.plugin_config = Object.fromEntries(
      fields.filter(f => config.value[f.key]?.trim()).map(f => [f.key, config.value[f.key]])
    )
  }
  return out
}
function requestSave() {
  if (busy.value) return
  error.value = ''
  try {
    payload()
    if (enabled.value) {
      confirm.value = true
      return
    }
    void save()
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api('channel.save', payload())
    if (!disposed) {
      config.value = {}
      confirm.value = false
      feedback.success('支付通道已保存')
      emit('navigate', 'channels')
    }
  } catch (e) {
    if (!disposed) {
      error.value = (e as Error).message
      confirm.value = false
    }
  } finally {
    busy.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  disposed = true
  config.value = {}
})
</script>
<template>
  <n-space justify="space-between" class="page-notice"
    ><n-button :disabled="busy" @click="emit('navigate', 'channels')">返回支付通道</n-button
    ><n-button :loading="loading" :disabled="busy" @click="load">刷新字典</n-button></n-space
  ><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
  <n-card title="新增支付通道" class="management-card secondary-surface"
    ><n-tabs v-model:value="tab" type="line"
      ><n-tab-pane name="base" tab="基本信息" display-directive="show"
        ><n-form label-placement="top" class="long-form-grid"
          ><n-form-item label="通道名称" required
            ><n-input v-model:value="name" :disabled="busy" /></n-form-item
          ><n-form-item label="通道编码" required
            ><n-input v-model:value="code" :disabled="busy" /></n-form-item
          ><n-form-item label="支付方式" required
            ><n-select
              v-model:value="method"
              :options="methodOptions"
              :loading="loading"
              :disabled="busy" /></n-form-item
          ><n-form-item label="编译内置插件" required
            ><n-select
              v-model:value="pluginCode"
              :options="pluginOptions"
              :disabled="busy || !method" /></n-form-item></n-form
      ></n-tab-pane>
      <n-tab-pane name="plugin" tab="插件配置" display-directive="show"
        ><n-alert type="info">仅允许编译内置插件；敏感参数提交后加密存储，不回显。</n-alert
        ><n-space style="margin: 16px 0"
          ><n-switch
            v-model:value="configEnabled"
            :disabled="busy || !plugin"
          />录入完整插件参数</n-space
        ><n-form v-if="configEnabled && plugin" label-placement="top"
          ><n-form-item
            v-for="f in plugin.fields"
            :key="f.key"
            :label="f.required ? f.label : f.label + '（可选）'"
            :required="f.required"
            ><n-input
              v-model:value="config[f.key]"
              :type="f.secret ? 'password' : 'text'"
              :disabled="busy" /></n-form-item></n-form
      ></n-tab-pane>
      <n-tab-pane name="limit" tab="交易限制" display-directive="show"
        ><TradeLimitForm :merchant="false" @change="v => (limit = v)" /></n-tab-pane
      ><n-tab-pane name="status" tab="通道状态" display-directive="show"
        ><n-form-item label="启用"
          ><n-switch
            v-model:value="enabled"
            :disabled="busy || !plugin?.implemented" /></n-form-item
        ><n-alert type="warning"
          >尚未实现适配器的通道只能停用保存。没有独立发布审批。</n-alert
        ></n-tab-pane
      ></n-tabs
    ><n-space justify="end" class="secondary-actions"
      ><n-button :disabled="busy" @click="emit('navigate', 'channels')">取消</n-button
      ><n-button type="primary" :loading="busy" :disabled="loading || !limit" @click="requestSave"
        >保存通道</n-button
      ></n-space
    ></n-card
  ><n-modal class="secondary-dialog"
    :show="confirm"
    preset="card"
    title="确认启用通道"
    style="width: min(460px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><n-alert type="warning">启用通道将影响后续真实交易的准入判断，请核对配置。</n-alert
    ><div class="secondary-summary"><dl><dt>通道名称</dt><dd>{{ name }}</dd><dt>通道编码</dt><dd>{{ code }}</dd><dt>支付插件</dt><dd>{{ plugin?.name }}</dd><dt>状态变更</dt><dd>新建 → 启用</dd></dl></div><template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="confirm = false">取消</n-button
        ><n-button type="primary" :loading="busy" @click="save">确认保存</n-button></n-space
      ></template
    ></n-modal
  >
</template>
