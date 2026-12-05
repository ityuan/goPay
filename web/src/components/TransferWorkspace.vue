<script setup lang="ts">
import RecordDetails from '../shared/RecordDetails.vue'
import { useOperationMessages } from '../shared/operationMessages'
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NModal,
  NSelect,
  NSpace,
  type DataTableColumns
} from 'naive-ui'
import { api } from '../api'
import { portal } from '../merchant/portal'
import { money,statusLabel, type Row } from '../shared/operations'
import {
  buildTransferPayload,
  createTransferSubmissionGate,
  type TransferPayload
} from './transferForm'
const feedback = useOperationMessages()
import { merchantLabel } from '../shared/merchantDisplay'
import { navigationFilters } from '../shared/dashboardModel'
const initialState=ref(navigationFilters().state??'')
const props = defineProps<{
  admin?: boolean
  token?: string
  canCreate?: boolean
  canReview?: boolean
}>()
const rows = ref<Row[]>([]),
  beneficiaries = ref<Row[]>([]),
  channels = ref<Row[]>([]),
  busy = ref(false),
  error = ref(''),
  detail = ref<Row | null>(null),
  action = ref(''),
  reference = ref(''),
  beneficiary = ref(''),
  amount = ref(''),
  reason = ref(''),
  password = ref(''),
  factor = ref(''),
  request = ref(''),
  selected = ref<Row | null>(null),
  selectedBeneficiary = ref<Row | null>(null),
  submitted = ref<TransferPayload | null>(null)
const submitGate = createTransferSubmissionGate()
const beneficiaryRef = ref(''),
  providerCode = ref('alipay'),
  channelId = ref<number | null>(null),
  accountType = ref('ALIPAY_LOGONID'),
  account = ref(''),
  accountName = ref('')
const providerOptions = computed(() =>
  Array.from(
    new Set(
      channels.value
        .filter(c => c.configured_enabled && (c.method === 'alipay' || c.method === 'wechat'))
        .map(c => String(c.method))
    ).values()
  ).map(v => ({ label: v === 'alipay' ? '支付宝账户' : '微信支付用户', value: v }))
)
const channelOptions = computed(() =>
  channels.value
    .filter(
      c =>
        c.configured_enabled &&
        c.method === providerCode.value &&
        c.plugin_code === (providerCode.value === 'alipay' ? 'alipay_api' : 'wechat_api')
    )
    .map(c => ({
      label: String(c.channel_name),
      value: Number(c.channel_id)
    }))
)
const accountTypeOptions = computed(() =>
  providerCode.value === 'alipay'
    ? [
        { label: '支付宝登录账号（手机号/邮箱）', value: 'ALIPAY_LOGONID' },
        { label: '支付宝用户 ID', value: 'ALIPAY_USERID' }
      ]
    : [{ label: '微信 OpenID', value: 'WECHAT_OPENID' }]
)
const beneficiaryOptions = computed(() =>
  beneficiaries.value
    .filter(b => b.status === 'ACTIVE')
    .map(b => ({
      label:
        String(b.beneficiary_ref) +
        ' · ' +
        String(b.provider_code) +
        ' · ' +
        String(b.account_mask),
      value: String(b.beneficiary_ref)
    }))
)
const columns: DataTableColumns<Row> = [
  { title: '申请编号', key: 'transfer_no', minWidth: 170 },
  ...(props.admin ? [{ title: '商户名', key: 'merchant_id', width: 150, render: (r: Row) => merchantLabel(r) } as any] : []),
  { title: '商户申请号', key: 'merchant_transfer_no', minWidth: 130 },
  {
    title: '收款渠道',
    key: 'provider_code',
    width: 100,
    render: r =>
      r.provider_code === 'alipay' ? '支付宝' : r.provider_code === 'wechat' ? '微信支付' : '—'
  },
  {
    title: '收款账户',
    key: 'account_mask',
    minWidth: 150,
    render: r =>
      String(r.account_name_mask || '') + ' · ' + String(r.account_mask || r.beneficiary_ref)
  },
  { title: '金额', key: 'amount', render: r => money(r.amount) },
  { title: '账户核验', key: 'verification_status', render:r=>statusLabel(r.verification_status,'verification'), width: 120 },
  { title: '执行状态', key: 'provider_state', render:r=>statusLabel(r.provider_state,'transfer-provider'), width: 130 },
  { title: '申请状态', key: 'state', render:r=>statusLabel(r.state), minWidth: 180 },
  {
    title: '操作',
    key: 'op',
    width: 70,
    render: r =>
      h(NButton, { text: true, type: 'primary', onClick: () => openDetail(r) }, () => '详情')
  }
]
const beneficiaryColumns: DataTableColumns<Row> = [
  { title: '业务引用', key: 'beneficiary_ref' },
  {
    title: '支付渠道',
    key: 'provider_code',
    render: r => (r.provider_code === 'alipay' ? '支付宝' : '微信支付')
  },
  { title: '账户类型', key: 'account_type' },
  { title: '账户', key: 'account_mask' },
  { title: '姓名', key: 'account_name_mask' },
  { title: '核验状态', key: 'verification_status',render:r=>statusLabel(r.verification_status,'verification') },
  { title: '状态', key: 'status',render:r=>statusLabel(r.status) },
  {
    title: '操作',
    key: 'op',
    width: 70,
    render: r =>
      r.status === 'ACTIVE'
        ? h(
            NButton,
            { text: true, type: 'error', onClick: () => startBeneficiaryRevoke(r) },
            () => '停用'
          )
        : '—'
  }
]
onMounted(load)
onUnmounted(() => {
  password.value = ''
  factor.value = ''
  account.value = ''
  accountName.value = ''
})
function clearState(){initialState.value='';void load()}
async function load() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (props.admin) {
      rows.value = await api<Row[]>('transfer.list',{state:initialState.value})
    } else {
      const [t, b, c] = await Promise.all([
        portal<Row[]>('transfers', {state:initialState.value}, props.token),
        portal<Row[]>('beneficiaries', {}, props.token),
        portal<Row[]>('collection-channels', {}, props.token)
      ])
      rows.value = t
      beneficiaries.value = b
      channels.value = c
      if (!channelId.value && channelOptions.value.length)
        channelId.value = channelOptions.value[0].value
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function openDetail(r: Row) {
  selected.value = r
  error.value = ''
  try {
    detail.value = props.admin
      ? await api<Row>('transfer.get', { transfer_no: r.transfer_no })
      : await portal<Row>('transfer-detail', { transfer_no: r.transfer_no }, props.token)
  } catch (e) {
    error.value = (e as Error).message
  }
}
function start(a: string) {
  action.value = a
  reason.value = ''
  password.value = ''
  factor.value = ''
  submitted.value = null
  request.value = crypto.randomUUID().replaceAll('-', '')
  error.value = ''
  if (a === 'create') {
    reference.value = ''
    beneficiary.value = beneficiaryOptions.value[0]?.value ?? ''
    amount.value = ''
  }
  if (a === 'beneficiary-create') {
    beneficiaryRef.value = ''
    account.value = ''
    accountName.value = ''
    providerCode.value = providerOptions.value[0]?.value ?? 'alipay'
    accountType.value = providerCode.value === 'alipay' ? 'ALIPAY_LOGONID' : 'WECHAT_OPENID'
    channelId.value = null
  }
}
function startBeneficiaryRevoke(r: Row) {
  selectedBeneficiary.value = r
  action.value = 'beneficiary-revoke'
  password.value = ''
  factor.value = ''
  error.value = ''
}
function providerChanged(value: string) {
  providerCode.value = value
  accountType.value = value === 'alipay' ? 'ALIPAY_LOGONID' : 'WECHAT_OPENID'
  channelId.value = channelOptions.value[0]?.value ?? null
}
async function submit() {
  if (busy.value || !submitGate.tryEnter()) return
  busy.value = true
  error.value = ''
  try {
    if (action.value === 'create') {
      if (!submitted.value)
        submitted.value = buildTransferPayload({
          merchantTransferNo: reference.value,
          beneficiaryRef: beneficiary.value,
          amount: amount.value,
          reason: reason.value,
          activeBeneficiaryRefs: beneficiaryOptions.value.map(b => b.value)
        })
      await portal(
        'transfer.create',
        { ...submitted.value, password: password.value, factor: factor.value.trim() },
        props.token
      )
    } else if (action.value === 'beneficiary-revoke') {
      if (!selectedBeneficiary.value) throw Error('未选择收款账户')
      await portal(
        'beneficiary.revoke',
        {
          beneficiary_ref: selectedBeneficiary.value.beneficiary_ref,
          version: selectedBeneficiary.value.version,
          password: password.value,
          factor: factor.value.trim()
        },
        props.token
      )
    } else if (action.value === 'beneficiary-create') {
      if (
        !beneficiaryRef.value.trim() ||
        !providerCode.value ||
        !channelId.value ||
        !account.value.trim() ||
        !accountName.value.trim()
      )
        throw Error('请完整填写收款账户资料')
      await portal(
        'beneficiary.create',
        {
          beneficiary_ref: beneficiaryRef.value.trim(),
          provider_code: providerCode.value,
          channel_id: channelId.value,
          account_type: accountType.value,
          account: account.value.trim(),
          account_name: accountName.value.trim(),
          password: password.value,
          factor: factor.value.trim()
        },
        props.token
      )
      account.value = ''
      accountName.value = ''
    } else {
      if (!detail.value || !reason.value.trim()) throw Error('请选择申请并输入审核理由')
      await api('transfer.process', {
        transfer_no: detail.value.request.transfer_no,
        version: detail.value.request.version,
        request_key: request.value,
        action: action.value,
        reason: reason.value.trim()
      })
    }
    feedback.success('操作请求已提交，请以服务端最终状态为准')
    action.value = ''
    submitted.value = null
    detail.value = null
    busy.value = false
    await load()
  } catch (e) {
    error.value = (e as Error).message + '；结果未知请保留原申请号与参数。'
  } finally {
    submitGate.leave()
    busy.value = false
    password.value = ''
    factor.value = ''
  }
}
</script>
<template>
<n-alert v-if="initialState" type="info" style="margin-bottom:12px">看板筛选：{{ initialState==='REQUESTED'?'待复核转账':'处理中转账' }}<n-button text type="primary" :disabled="busy" @click="clearState">清除筛选</n-button></n-alert>
  <section class="surface-card">
    <n-alert type="warning"
      >转账申请须绑定已登记的支付宝账户或微信
      OpenID。账户资料加密保存，仅展示脱敏信息；服务商在实际执行时校验收款人身份。独立复核后，Worker
      才会预占 Ledger
      余额并调用对应官方转账接口。执行开关默认关闭；未知结果只查询原转账单，不自动创建新单。</n-alert
    >
    <n-alert v-if="error" type="error">{{ error }}</n-alert>
    <n-space style="margin: 16px 0">
      <n-button :loading="busy" @click="load">刷新</n-button>
      <n-button v-if="!admin && canCreate" @click="start('beneficiary-create')"
        >登记收款账户</n-button
      >
      <n-button v-if="canCreate" type="primary" @click="start('create')">新建转账申请</n-button>
    </n-space>
    <n-data-table
      :columns="columns"
      :data="rows"
      :loading="busy"
      :scroll-x="1450"
      :pagination="{ pageSize: 20 }"
      size="small"
    />
    <template v-if="!admin">
      <h3 style="margin-top: 24px">已登记收款账户</h3>
      <n-data-table
        :columns="beneficiaryColumns"
        :data="beneficiaries"
        :loading="busy"
        :pagination="{ pageSize: 10 }"
        size="small"
      />
    </template>
  </section>
  <n-modal class="secondary-dialog"
    :show="!!detail && !action"
    preset="card"
    title="转账申请详情"
    style="width: min(720px, 94vw)"
    :mask-closable="false"
    :closable="false"
  >
    <n-alert
      v-if="
        (detail?.request?.state === 'WAIT_USER_CONFIRM' ||
          detail?.request?.provider_state === 'TRANSFERING') &&
        detail?.request?.provider_package
      "
      type="info"
      style="margin-bottom: 12px"
    >
      微信收款确认凭据已生成（待确认或转账中可按微信规则再次拉起）。请在收款人的微信小程序或微信内置浏览器中调用微信官方
      requestMerchantTransfer 接口，传入与发起转账时一致的 mchId、appId 和
      package。前端返回成功只代表页面展示成功，最终到账必须以本系统服务端查单状态为准。
      <p>package_info</p>
      <n-input
        :value="String(detail.request.provider_package)"
        readonly
        type="textarea"
        :autosize="{ minRows: 2, maxRows: 4 }"
      />
    </n-alert>
    <RecordDetails v-if="detail" :value="detail" title="转账信息与处理记录" status-context="transfer" />
    <template #footer
      ><n-space justify="end">
        <n-button
          v-if="
            canReview &&
            detail?.request.state === 'REQUESTED' &&
            Number(detail?.request.beneficiary_id) > 0
          "
          @click="start('review')"
          >复核并执行</n-button
        >
        <n-button v-if="canReview && detail?.request.state === 'REQUESTED'" @click="start('reject')"
          >驳回</n-button
        >
        <n-button v-if="canReview && detail?.request.state === 'REQUESTED'" @click="start('cancel')"
          >取消申请</n-button
        >
        <n-button @click="detail = null">关闭</n-button>
      </n-space></template
    >
  </n-modal>
  <n-modal class="secondary-dialog"
    :show="!!action"
    preset="card"
    :title="
      action === 'beneficiary-create'
        ? '登记收款账户'
        : action === 'create'
          ? '创建转账申请'
          : '确认转账申请操作'
    "
    style="width: min(560px, 94vw)"
    :closable="false"
    :mask-closable="false"
  >
    <n-alert type="info">{{
      action === 'beneficiary-create'
        ? '账户信息加密存储。仅服务商在实际转账时返回的成功事实会将账户标记为已核验。'
        : action === 'create'
          ? '申请创建后需由不同管理员复核；复核只启动受控 Worker，不直接标记到账。'
          : '复核/驳回写入审计；复核后不可取消，后续以服务商查单为准。'
    }}</n-alert>
    <template v-if="action === 'beneficiary-revoke'"
      ><p>
        将停用：{{ selectedBeneficiary?.beneficiary_ref }} · {{ selectedBeneficiary?.account_mask }}
      </p></template
    >
    <template v-else-if="action === 'beneficiary-create'">
      <p>收款账户业务引用</p>
      <n-input v-model:value="beneficiaryRef" :disabled="busy" />
      <p>支付服务商</p>
      <n-select
        :value="providerCode"
        :options="providerOptions"
        :disabled="busy"
        @update:value="providerChanged"
      />
      <p>支付渠道</p>
      <n-select
        v-model:value="channelId"
        :options="channelOptions"
        :disabled="busy || !channelOptions.length"
        placeholder="选择已授权渠道"
      />
      <p>账户类型</p>
      <n-select v-model:value="accountType" :options="accountTypeOptions" :disabled="busy" />
      <p>支付宝账号 / 微信 OpenID</p>
      <n-input v-model:value="account" type="password" show-password-on="click" :disabled="busy" />
      <p>收款人实名</p>
      <n-input v-model:value="accountName" :disabled="busy" />
    </template>
    <template v-else-if="action === 'create'">
      <section class="secondary-section"><h3>转账信息</h3><p>商户唯一申请号</p>
      <n-input v-model:value="reference" :disabled="busy || !!submitted" />
      <p>收款账户</p>
      <n-select
        v-model:value="beneficiary"
        :options="beneficiaryOptions"
        :disabled="busy || !!submitted"
        placeholder="选择已登记账户"
      />
      <p>金额（元）</p>
      <n-input v-model:value="amount" :disabled="busy || !!submitted" placeholder="0.00"><template #suffix>元</template></n-input></section>
    </template>
    <p v-if="action !== 'beneficiary-create'">申请或审核原因</p>
    <n-input
      v-if="action !== 'beneficiary-create'"
      v-model:value="reason"
      type="textarea"
      :maxlength="256"
      :disabled="busy || !!submitted"
    />
    <section v-if="!admin" class="secondary-section"><h3>身份验证</h3><p>当前密码</p>
    <n-input v-model:value="password" type="password" :disabled="busy" />
    <p>MFA 验证码 / 恢复码（未启用可留空）</p>
    <n-input v-model:value="factor" :disabled="busy" /></section>
    <n-alert v-if="error" type="error">{{ error }}</n-alert>
    <template #footer
      ><n-space justify="end"
        ><n-button
          :disabled="busy"
          @click="
            action = '';
            password = '';
            factor = '';
            account = '';
            accountName = '';
          "
          >关闭</n-button
        ><n-button
          :loading="busy"
          :disabled="
            (!props.admin && !password) ||
            (action === 'create' && !reason.trim()) ||
            (action === 'beneficiary-create' &&
              (!beneficiaryRef.trim() || !channelId || !account.trim() || !accountName.trim()))
          "
          type="primary"
          @click="submit"
          >确认</n-button
        ></n-space
      ></template
    >
  </n-modal>
</template>
