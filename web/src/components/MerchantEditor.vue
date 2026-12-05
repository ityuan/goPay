<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NSpace,
  NSwitch,
  NTabs,
  NTabPane
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import AdminPage from './AdminPage.vue'
import FundsOverview from './FundsOverview.vue'
import MerchantProfile from './MerchantProfile.vue'
import PortalOwner from './PortalOwner.vue'
type Merchant = { id: number; code: string; name: string; status: number }
const props = defineProps<{ merchantId: number; identity: Identity }>()
const emit = defineEmits<{ navigate: [page: string] }>()
const original = ref<Merchant | null>(null),
  form = ref<Merchant | null>(null),
  loading = ref(false),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  confirm = ref(false),
  tab = ref('base')
const writable = computed(() => has(props.identity, 'merchant:write')),
  channelRead = computed(() => has(props.identity, 'channel:read')),
  credentialRead = computed(() => has(props.identity, 'merchant:credential:write'))
let disposed = false
async function load() {
  if (loading.value || busy.value) return
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const v = await api<Merchant>('merchant.get', { id: props.merchantId })
    if (!disposed) {
      original.value = { ...v }
      form.value = { ...v }
    }
  } catch (e) {
    if (!disposed) {
      error.value = (e as Error).message
      form.value = null
    }
  } finally {
    loading.value = false
  }
}
function requestSave() {
  if (!form.value || busy.value || !writable.value) return
  if (original.value?.status === 1 && form.value.status === 0) {
    confirm.value = true
    return
  }
  void save()
}
async function save() {
  if (!form.value || busy.value || !writable.value) return
  const payload = { ...form.value, name: form.value.name.trim() }
  if (!payload.name || new TextEncoder().encode(payload.name).length > 128) {
    error.value = '请输入有效商户名称（最多 128 字节）'
    return
  }
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await api('merchant.save', payload)
    if (!disposed) {
      original.value = payload
      form.value = { ...payload }
      notice.value = '商户基本信息已保存'
      confirm.value = false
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
})
useOperationNotice(notice)
</script>
<template>
  <n-space justify="space-between" class="page-notice"
    ><n-button @click="emit('navigate', 'merchants')" :disabled="busy">返回商户列表</n-button
    ><n-button :loading="loading" :disabled="busy" @click="load"
      >重新读取基本信息</n-button
    ></n-space
  >
  <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
  ><n-card v-if="form" :title="form.code + ' · ' + form.name" class="management-card secondary-surface">
    <n-tabs v-model:value="tab" type="line">
      <n-tab-pane name="base" tab="基本信息"
        ><n-form label-placement="top" class="long-form-grid"
          ><n-form-item label="商户编号"><n-input :value="form.code" disabled /></n-form-item
          ><n-form-item label="商户名称" required
            ><n-input v-model:value="form.name" :disabled="!writable || busy" /></n-form-item
          ><n-form-item label="启用状态"
            ><n-switch
              :value="form.status === 1"
              :disabled="!writable || busy"
              @update:value="
                v => {
                  if (form) form.status = v ? 1 : 0
                }
              " /></n-form-item></n-form
        ><n-alert type="info"
          >商户编号不可更改；停用只禁止新增交易，存量订单仍由服务端处理。扩展资料单独版本保存。</n-alert
        ><n-space justify="end" style="margin-top: 16px"
          ><n-button v-if="writable" type="primary" :loading="busy" @click="requestSave"
            >保存基本信息</n-button
          ></n-space
        ><MerchantProfile :merchant-id="merchantId" :identity="identity" kind="profile"
      /></n-tab-pane>
      <n-tab-pane name="funds" tab="资金资料"
        ><FundsOverview
          v-if="has(identity, 'ledger:account:read')"
          :merchant-id="merchantId" /><n-alert v-else type="warning">没有资金账户读取权限</n-alert
        ><MerchantProfile
          v-if="has(identity, 'ledger:account:read')"
          :merchant-id="merchantId"
          :identity="identity"
          kind="settlement"
      /></n-tab-pane>
      <n-tab-pane name="payment" tab="支付方式与费率"
        ><AdminPage
          v-if="channelRead"
          page-key="paymentconfigs"
          :identity="identity"
          :initial-merchant-id="merchantId"
        /><n-alert v-else type="warning">没有通道读取权限</n-alert></n-tab-pane
      >
      <n-tab-pane name="authorization" tab="支付通道"
        ><AdminPage
          v-if="channelRead"
          page-key="authorizations"
          :identity="identity"
          :initial-merchant-id="merchantId"
        /><n-alert v-else type="warning">没有通道读取权限</n-alert></n-tab-pane
      >
      <n-tab-pane v-if="identity.root" name="portal" tab="商户账号"
        ><PortalOwner :merchant-id="merchantId" :merchant-name="original?.name" /></n-tab-pane
      ><n-tab-pane name="credentials" tab="API 凭证"
        ><AdminPage
          v-if="credentialRead"
          page-key="credentials"
          :identity="identity"
          :initial-merchant-id="merchantId"
        /><n-alert v-else type="warning">没有凭证管理权限</n-alert></n-tab-pane
      >
    </n-tabs></n-card
  >
  <p v-else-if="loading" class="muted">正在加载商户资料…</p>
  <n-modal class="secondary-dialog"
    :show="confirm"
    preset="card"
    title="确认停用商户"
    style="width: min(460px, 94vw)"
    :mask-closable="false"
    :closable="false"
    ><n-alert type="warning">停用后不能新增收款，已有订单继续按服务端状态处理。</n-alert>
    <div class="secondary-summary"><dl><dt>商户编号</dt><dd>{{ original?.code }}</dd><dt>商户名称</dt><dd>{{ original?.name }}</dd></dl></div><section class="secondary-section"><h3>停用影响</h3><ul class="secondary-hint"><li>停止新增收款和新的通道准入。</li><li>历史订单继续按原状态流转，可查询和对账。</li><li>重新启用后恢复新增交易资格。</li></ul></section>
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="confirm = false">取消</n-button
        ><n-button type="error" :loading="busy" @click="save">确认停用</n-button></n-space
      ></template
    ></n-modal
  >
</template>
