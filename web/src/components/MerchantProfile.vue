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
  NInputNumber,
  NModal,
  NSpace
} from 'naive-ui'
import { api, has, type Identity } from '../api'
import type { Row } from '../shared/operations'
import { merchantWriteRecord } from '../shared/merchantDisplay'
import MerchantPlanHistory from './MerchantPlanHistory.vue'
const props = defineProps<{
  merchantId: number
  identity: Identity
  kind: 'profile' | 'settlement'
}>()
const form = ref<Row | null>(null),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  confirm = ref(false)
const prefix = computed(() =>
  props.kind === 'profile' ? 'merchant.profile.' : 'merchant.settlement-policy.'
)
const writable = computed(() =>
  props.kind === 'profile' ? has(props.identity, 'merchant:write') : props.identity.root
)
let generation = 0
async function load() {
  if (busy.value) return
  const id = ++generation
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await api<Row>(prefix.value + 'get', { merchant_id: props.merchantId })
    if (id === generation) form.value = data
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) busy.value = false
  }
}
async function save() {
  if (!form.value || busy.value || !writable.value) return
  const id = ++generation
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const data = await api<Row>(prefix.value + 'save', {
      ...merchantWriteRecord(form.value),
      merchant_id: props.merchantId
    })
    if (id === generation) {
      form.value = data
      notice.value = '已保存'
      confirm.value = false
    }
  } catch (e) {
    if (id === generation) {
      error.value = (e as Error).message
      confirm.value = false
    }
  } finally {
    if (id === generation) busy.value = false
  }
}
onMounted(load)
onUnmounted(() => generation++)
useOperationNotice(notice)
</script>
<template>
  <section class="detail-summary">
    <n-card :title="kind === 'profile' ? '扩展商户资料' : '结算计划参数'" size="small"
      ><n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
      ><n-alert v-if="kind === 'settlement'" type="warning" class="page-notice"
        >结算计划 Worker
        按周期及最低金额生成应付余额建议快照；快照不冻结、不出款，不替代付款前重新核验。</n-alert
      ><n-form v-if="form" label-placement="top" class="long-form-grid"
        ><template v-if="kind === 'profile'"
          ><n-form-item
            v-for="f in [
              { key: 'legal_name', label: '企业/主体名称', max: 128 },
              { key: 'contact_name', label: '联系人', max: 64 },
              { key: 'contact_email', label: '联系邮箱', max: 254 },
              { key: 'contact_phone', label: '联系电话', max: 32 },
              { key: 'industry', label: '所属行业', max: 128 },
              { key: 'merchant_type', label: '商户类型', max: 64 },
              { key: 'remark', label: '备注', max: 512 }
            ]"
            :key="f.key"
            :label="f.label"
            ><n-input
              v-model:value="form[f.key]"
              :maxlength="f.max"
              :disabled="busy || !writable" :type="f.key==='remark'?'textarea':'text'" /></n-form-item>
          <n-form-item label="默认费率"><n-input-number :value="form.default_fee_bp / 100" :min="0" :max="100" :precision="2" :disabled="busy || !writable" @update:value="v=>{if(form && v!=null)form.default_fee_bp=Math.round(v*100)}"><template #suffix>%</template></n-input-number></n-form-item></template
        ><template v-else
          ><n-form-item label="结算周期（日）"
            ><n-input-number
              v-model:value="form.settlement_cycle_days"
              :min="1"
              :max="90"
              :precision="0"
              :disabled="busy || !writable" /></n-form-item
          ><n-form-item label="最小出款金额（分）"
            ><n-input-number
              v-model:value="form.minimum_payout_minor"
              :min="0"
              :precision="0"
              :disabled="busy || !writable" /></n-form-item></template
      ></n-form>
      <p v-if="form?.version === 0" class="muted">当前尚未配置</p>
      <n-space justify="end"
        ><n-button :disabled="busy" @click="load">重新读取</n-button
        ><n-button
          v-if="writable && form"
          type="primary"
          :loading="busy"
          @click="kind === 'settlement' ? (confirm = true) : save()"
          >保存</n-button
        ></n-space
      ></n-card
    ><MerchantPlanHistory
      v-if="kind === 'settlement' && has(identity, 'ledger:payout:read')"
      :merchant-id="merchantId"
    /><n-modal class="secondary-dialog"
      :show="confirm"
      preset="card"
      title="确认保存结算计划参数"
      style="width: min(480px, 94vw)"
      :mask-closable="false"
      :closable="false"
      ><p>只保存配置，不执行实际出款。</p>
      <template #footer
        ><n-space justify="end"
          ><n-button :disabled="busy" @click="confirm = false">取消</n-button
          ><n-button :loading="busy" type="primary" @click="save">确认</n-button></n-space
        ></template
      ></n-modal
    >
  </section>
</template>
