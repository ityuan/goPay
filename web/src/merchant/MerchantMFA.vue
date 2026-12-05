<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NQrCode, NSpace } from 'naive-ui'
import { portal } from './portal'
const feedback = useOperationMessages()
const props = defineProps<{ token: string }>()
const emit = defineEmits<{ reauth: [] }>()
const state = ref<{ enabled: boolean; recovery_remaining: number } | null>(null),
  secret = ref(''),
  password = ref(''),
  factor = ref(''),
  codes = ref<string[]>([]),
  busy = ref(false),
  error = ref(''),
  changed = ref(false)
let disposed = false
const uri = computed(() =>
  secret.value
    ? 'otpauth://totp/GoPay%20Merchant?secret=' +
      encodeURIComponent(secret.value) +
      '&issuer=GoPay&algorithm=SHA1&digits=6&period=30'
    : ''
)
async function load() {
  busy.value = true
  try {
    state.value = await portal<{ enabled: boolean; recovery_remaining: number }>(
      'mfa.status',
      {},
      props.token
    )
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function run(action: 'begin' | 'confirm' | 'disable') {
  if (busy.value || !password.value) return
  busy.value = true
  error.value = ''
  try {
    const r = await portal<{ secret?: string; recovery_codes?: string[] }>(
      'mfa.' + action,
      { password: password.value, factor: factor.value.trim() },
      props.token
    )
    if (disposed) return
    if (action === 'begin') {
      secret.value = r.secret ?? ''
    } else {
      secret.value = ''
      codes.value = r.recovery_codes ?? []
      changed.value = true
      feedback.success('MFA 设置已更新，请按提示保存恢复码并重新登录')
    }
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    password.value = ''
    factor.value = ''
    busy.value = false
  }
}
function finish() {
  codes.value = []
  emit('reauth')
}
onMounted(load)
onUnmounted(() => {
  disposed = true
  secret.value = ''
  password.value = ''
  factor.value = ''
  codes.value = []
})
</script>
<template>
  <section class="detail-summary">
    <h3>双因素认证（TOTP）</h3>
    <n-alert v-if="error" type="error">{{ error }}</n-alert
    ><template v-if="changed"
      ><n-alert type="warning"
        >MFA
        设置已更新，所有旧会话已撤销。请保存一次性恢复码后重新登录；丢失全部因素需人工恢复流程。</n-alert
      >
      <pre v-if="codes.length" class="response-pre">{{ codes.join('\n') }}</pre>
      <n-button type="primary" @click="finish">已保存，重新登录</n-button></template
    ><template v-else-if="state"
      ><p>
        {{ state.enabled ? '已启用' : '尚未启用' }} · 未使用恢复码 {{ state.recovery_remaining }} 个
      </p>
      <n-alert type="info"
        >验证器验证码每 30
        秒变化，已使用的时间步不能再次登录。恢复码仅显示一次，每个只能使用一次。</n-alert
      ><template v-if="secret"
        ><p>使用验证器扫描二维码，或手动输入密钥（10 分钟有效）。</p>
        <n-qr-code :value="uri" :size="180" />
        <pre class="response-pre">{{ secret }}</pre></template
      ><n-form label-placement="top" style="max-width: 440px"
        ><n-form-item label="当前密码"
          ><n-input
            v-model:value="password"
            type="password"
            :input-props="{ autocomplete: 'current-password' }"
            :disabled="busy" /></n-form-item
        ><n-form-item v-if="state.enabled || secret" label="验证码（停用时可用恢复码）"
          ><n-input v-model:value="factor" :disabled="busy" /></n-form-item></n-form
      ><n-space
        ><n-button
          v-if="!state.enabled && !secret"
          type="primary"
          :disabled="!password"
          :loading="busy"
          @click="run('begin')"
          >开始绑定</n-button
        ><n-button
          v-if="secret"
          type="primary"
          :disabled="!password || !factor"
          :loading="busy"
          @click="run('confirm')"
          >验证并启用</n-button
        ><n-button v-if="secret" :disabled="busy" @click="secret = ''">取消绑定</n-button
        ><n-button
          v-if="state.enabled"
          type="warning"
          :disabled="!password || !factor"
          :loading="busy"
          @click="run('disable')"
          >验证并停用 MFA</n-button
        ></n-space
      ></template
    >
    <p v-else-if="busy" class="muted">读取 MFA 状态…</p>
  </section>
</template>
