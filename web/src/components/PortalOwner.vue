<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, onMounted, ref } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui'
import { api } from '../api'
import type { Row } from '../shared/operations'
const props = defineProps<{ merchantId: number;merchantName?:string }>()
const rows = ref<Row[]>([]),
  username = ref(''),
  password = ref(''),
  passwordAgain = ref(''),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  confirm = ref(false)
const owner = computed(() => rows.value.find(x => x.role === 'OWNER'))
async function load() {
  busy.value = true
  error.value = ''
  try {
    rows.value = await api<Row[]>('portal.admin.users', { merchant_id: props.merchantId })
    username.value = owner.value?.username ?? ''
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function save() {
  if (busy.value) return
  if (password.value !== passwordAgain.value || new TextEncoder().encode(password.value).length < 12) { error.value = '两次密码需一致，且至少 12 字节'; return }
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await api('portal.admin.owner.save', {
      merchant_id: props.merchantId,
      username: username.value.trim(),
      password: password.value
    })
    confirm.value = false
    await load()
    notice.value = '账号密码已设置，旧会话已撤销'
  } catch (e) {
    error.value = (e as Error).message
    confirm.value = false
  } finally {
    password.value = ''
    passwordAgain.value = ''
    busy.value = false
  }
}
onMounted(load)
useOperationNotice(notice)
</script>
<template>
  <section class="surface-card">
    <n-alert type="info"
      >仅根管理员可开通或重置商户所有者账号。子账户由商户所有者管理，密码重置撤销旧会话。</n-alert
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    >
    <p>已有子账户：{{ rows.filter(r => r.role === 'READER').length }}</p>
    <n-form label-placement="top" style="max-width: 460px"
      ><n-form-item label="所有者账号"
        ><n-input v-model:value="username" :disabled="!!owner || busy" /></n-form-item
      ><n-form-item label="新密码（至少 12 字节）"
        ><n-input v-model:value="password" type="password" show-password-on="click" :disabled="busy" /></n-form-item
      ><n-form-item label="确认新密码"><n-input v-model:value="passwordAgain" type="password" show-password-on="click" :disabled="busy" /></n-form-item></n-form
    ><n-button type="primary" :disabled="!username || !password || password !== passwordAgain || busy" @click="confirm = true">{{
      owner ? '重置所有者密码' : '开通所有者账号'
    }}</n-button
    ><n-modal class="secondary-dialog"
      :show="confirm"
      preset="card"
      title="确认账号变更"
      style="width: min(460px, 94vw)"
      :closable="false"
      :mask-closable="false"
      ><n-alert type="warning">重置后，旧密码和现有登录会话立即失效。请通过安全渠道交付新密码。</n-alert><div class="secondary-summary"><dl><dt>商户名</dt><dd>{{ merchantName || owner?.merchant_name || '商户名称暂不可用' }}</dd><dt>所有者账号</dt><dd>{{ username }}</dd></dl></div>
      <template #footer
        ><n-space justify="end"
          ><n-button :disabled="busy" @click="confirm = false">取消</n-button
          ><n-button type="primary" :loading="busy" @click="save">确认</n-button></n-space
        ></template
      ></n-modal
    >
  </section>
</template>
