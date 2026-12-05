<script setup lang="ts">
import { reactive, ref } from 'vue'
import {
  NAlert,
  NButton,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NSpace,
  NSwitch
} from 'naive-ui'
import { api } from '../api'
import { useOperationMessages } from '../shared/operationMessages'
const props = defineProps<{ show: boolean; canSettle?: boolean }>()
const emit = defineEmits<{ 'update:show': [value: boolean]; created: [] }>()
const feedback = useOperationMessages(),
  busy = ref(false),
  error = ref('')
const form = reactive({
  code: '',
  name: '',
  contact_name: '',
  contact_phone: '',
  contact_email: '',
  settlement_cycle_days: 1,
  fee_percent: 0.6,
  status: 0
})
async function save() {
  if (busy.value) return
  error.value = ''
  if (!form.name.trim() || !form.code.trim()) {
    error.value = '请填写商户名称与编号'
    return
  }
  if (
    !Number.isFinite(form.fee_percent) ||
    form.fee_percent < 0 ||
    form.fee_percent > 100 ||
    Math.abs(form.fee_percent * 100 - Math.round(form.fee_percent * 100)) > 1e-6
  ) {
    error.value = '费率必须为 0–100%，最多两位小数'
    return
  }
  busy.value = true
  try {
    const { fee_percent, ...body } = form
    await api('merchant.create', { ...body, settlement_cycle_days: props.canSettle ? body.settlement_cycle_days : 0, default_fee_bp: Math.round(fee_percent * 100) })
    feedback.success('商户已创建')
    emit('update:show', false)
    emit('created')
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <n-modal
    class="secondary-dialog"
    :show="props.show"
    preset="card"
    title="新增商户"
    style="width: min(520px, 94vw)"
    :mask-closable="false"
    :closable="!busy"
    @close="emit('update:show', false)"
  >
    <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert>
    <n-form label-placement="left" label-width="110" :disabled="busy">
      <n-form-item label="商户名称" required
        ><n-input v-model:value="form.name" maxlength="128" placeholder="请输入商户名称"
      /></n-form-item>
      <n-form-item label="商户编号" required
        ><n-input v-model:value="form.code" maxlength="64" placeholder="字母、数字、下划线或连字符"
      /></n-form-item>
      <n-form-item label="联系人"
        ><n-input v-model:value="form.contact_name" maxlength="64" placeholder="请输入联系人姓名"
      /></n-form-item>
      <n-form-item label="联系电话"
        ><n-input v-model:value="form.contact_phone" maxlength="32" placeholder="请输入联系电话"
      /></n-form-item>
      <n-form-item label="联系邮箱"
        ><n-input v-model:value="form.contact_email" maxlength="254" placeholder="请输入邮箱地址"
      /></n-form-item>
      <n-form-item v-if="canSettle" label="结算周期" required
        ><n-input-number
          v-model:value="form.settlement_cycle_days"
          :min="1"
          :max="90"
          :precision="0"
          style="width: 100%"
          ><template #suffix>天</template></n-input-number
        ></n-form-item
      >
      <n-form-item label="默认费率" required
        ><n-input-number
          v-model:value="form.fee_percent"
          :min="0"
          :max="100"
          :precision="2"
          style="width: 100%"
          ><template #suffix>%</template></n-input-number
        ></n-form-item
      >
      <n-form-item label="启用状态"
        ><n-switch :value="form.status === 1" @update:value="v => (form.status = v ? 1 : 0)"
      /></n-form-item>
    </n-form>
    <template #footer
      ><n-space justify="end"
        ><n-button :disabled="busy" @click="emit('update:show', false)">取消</n-button
        ><n-button type="primary" :loading="busy" @click="save">保存</n-button></n-space
      ></template
    >
  </n-modal>
</template>
