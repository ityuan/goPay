<script setup lang="ts">
import RecordDetails from '../shared/RecordDetails.vue'
import { computed, onMounted, ref, watch } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NSelect, NSpace } from 'naive-ui'
import { api } from '../api'
import type { Row } from '../shared/operations'
const props = defineProps<{ pluginCode: string }>()
const choices = ref<{ label: string; value: number }[]>([]),
  channel = ref<number | null>(null),
  pay = ref(''),
  busy = ref(false),
  error = ref(''),
  result = ref<Row | null>(null),
  preflight = ref<Row | null>(null),
  resultOpen = ref(false)
const output = computed(() => result.value ?? preflight.value)
// Keep the API payload unchanged; translate only these two result dialogs.
const readableOutput = computed(() => {
  const value = output.value
  if (!value) return {}
  const outcomes: Record<string, string> = {
    VERIFIED_RESPONSE: '已取得通过校验的上游响应（不代表支付成功）',
    UNCONFIRMED: '尚未取得可确认的上游响应',
    CONFIG_VALIDATED: '本地配置校验通过',
    CONFIG_VALIDATED_EXECUTION_DISABLED: '配置校验通过，暂不具备执行条件',
    CONFIG_INVALID: '插件配置无效，请检查必填参数、密钥和公钥',
    PLUGIN_UNKNOWN: '未找到对应的支付插件'
  }
  const reasons: Record<string, string> = {
    PLUGIN_CONFIGURATION_INVALID: '插件配置校验未通过，请检查参数、密钥和公钥',
    PLUGIN_EXECUTION_NOT_IMPLEMENTED: '当前插件尚未提供交易执行能力',
    CHANNEL_DISABLED: '支付通道已停用',
    HTTPS_CALLBACK_BASE_MISSING_OR_INVALID: '未配置有效的 HTTPS 回调地址'
  }
  const states: Record<string, string> = {
    SUCCESS: '支付成功',
    FAILED: '支付失败',
    CLOSED: '订单已关闭',
    PAYING: '支付中',
    PROCESSING: '处理中',
    CREATED: '订单已创建',
    UNKNOWN: '待确认（渠道尚未确认最终支付结果）'
  }
  const text = (v: unknown) => (v == null || v === '' ? '—' : String(v))
  const boolean = (v: unknown, yes: string, no: string) =>
    typeof v === 'boolean' ? (v ? yes : no) : '—'
  const date = new Date(value.checked_at)
  const fields: Record<string, unknown> = {
    检测结果: outcomes[value.outcome] ?? '未识别的检测结果（' + text(value.outcome) + '）',
    支付通道: value.channel_name || choices.value.find(c => c.value === value.channel_id)?.label || '通道名称暂不可用'
  }
  if (value.channel_code != null) fields['通道编码'] = value.channel_code
  if (value.payment_method != null)
    fields['支付方式'] =
      ({ alipay: '支付宝', wechat: '微信支付' } as Record<string, string>)[value.payment_method] ??
      text(value.payment_method)
  if (value.plugin_code != null)
    fields['支付插件'] =
      ({ alipay_api: '支付宝官方插件', wechat_api: '微信支付官方插件' } as Record<string, string>)[
        value.plugin_code
      ] ?? text(value.plugin_code)
  fields['配置版本'] = value.config_version ?? '—'
  if (value.checked_at != null)
    fields['检测时间（本地）'] = Number.isFinite(date.getTime())
      ? date.toLocaleString('zh-CN', { hour12: false })
      : '—'
  if (value.duration_ms != null) fields['请求耗时'] = value.duration_ms + ' 毫秒'
  if (value.provider_status != null)
    fields['渠道支付状态'] =
      states[value.provider_status] ?? '未识别的渠道状态（' + text(value.provider_status) + '）'
  if (value.scope != null)
    fields['检测范围'] =
      (
        {
          SAVED_EXECUTION_SNAPSHOT: '已有支付单的已保存配置快照',
          LOCAL_CONFIGURATION_ONLY: '仅检查本地已保存配置'
        } as Record<string, string>
      )[value.scope] ?? text(value.scope)
  if (preflight.value) {
    fields['插件配置校验'] = boolean(value.config_valid, '通过', '未通过')
    fields['交易执行条件'] = boolean(value.can_execute, '具备执行条件', '暂不具备执行条件')
    fields['通道启用状态'] = boolean(value.channel_enabled, '已启用', '已停用')
    fields['插件交易能力'] = boolean(value.plugin_implemented, '已实现', '尚未实现')
    fields['HTTPS 回调地址'] = boolean(value.callback_configured, '已配置', '未配置或地址无效')
    if (value.provider_trust_key_count != null)
      fields['有效渠道信任公钥'] = value.provider_trust_key_count + ' 个'
    fields['是否请求上游'] = boolean(value.network_request_performed, '已发送请求', '未发送请求')
    fields['是否创建支付单'] = boolean(value.payment_attempt_created, '已创建', '未创建')
    const items = Array.isArray(value.gate_reasons) ? value.gate_reasons : []
    fields['阻断原因'] = !Array.isArray(value.gate_reasons)
      ? '未提供原因明细'
      : items.length
        ? items.map((r: string) => reasons[r] ?? '未识别的原因（' + r + '）').join('；')
        : '无阻断项'
  }
  return fields
})
const verified = computed(
  () =>
    result.value?.outcome === 'VERIFIED_RESPONSE' ||
    (!result.value && !!preflight.value?.config_valid)
)
watch(channel, () => {
  result.value = null
  preflight.value = null
  pay.value = ''
})
onMounted(async () => {
  try {
    choices.value = (await api<Row[]>('channel.list'))
      .filter(r => r.plugin_code === props.pluginCode)
      .map(r => ({ label: r.name, value: r.id }))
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
    resultOpen.value = true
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
    resultOpen.value = true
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
    ><n-alert v-if="error" type="error">{{ error }}</n-alert>
  </section>
  <n-modal
    class="secondary-dialog"
    :show="resultOpen"
    preset="card"
    :title="result ? '插件连接测试结果' : '插件配置预检结果'"
    style="width: min(700px, 94vw)"
    @update:show="v => (resultOpen = v)"
  >
    <template v-if="output">
      <div class="secondary-result" :class="{ warning: !verified }">
        <svg
          width="28"
          height="28"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          aria-hidden="true"
        >
          <circle cx="12" cy="12" r="9" />
          <path v-if="verified" d="m7 12 3 3 7-7" />
          <path v-else d="M12 7v6m0 3v1" />
        </svg>
        <div>
          <strong>{{
            result
              ? verified
                ? '取得可信上游响应'
                : '连接结果未确认'
              : verified
                ? '本地配置校验通过'
                : '本地配置需完善'
          }}</strong>
          <p>
            {{
              result
                ? '按已有订单快照查询；取得可信响应不代表订单支付成功。'
                : '仅完成本地预检，未向上游发送请求。'
            }}
          </p>
        </div>
        <strong v-if="output.duration_ms != null" style="margin-left: auto"
          >{{ output.duration_ms }} 毫秒</strong
        >
      </div>
      <RecordDetails :value="readableOutput" title="检测结果明细" />
    </template>
    <template #footer
      ><n-space justify="end"
        ><n-button @click="resultOpen = false">关闭</n-button></n-space
      ></template
    >
  </n-modal>
</template>
