<script setup lang="ts">
import { useOperationNotice } from '../shared/operationMessages'
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NSpace,
  NSwitch,
  NCheckbox,
  NCheckboxGroup,
  type DataTableColumns
} from 'naive-ui'
import { portal, type PortalIdentity } from './portal'
import MerchantMFA from './MerchantMFA.vue'
import type { Row } from '../shared/operations'
const props = defineProps<{ kind: string; identity: PortalIdentity; token: string }>()
const emit = defineEmits<{ logout: [] }>()
const rows = ref<Row[]>([]),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  action = ref(''),
  password = ref(''),
  newPassword = ref(''),
  name = ref(''),
  expires = ref(''),
  username = ref(''),
  selected = ref<Row | null>(null),
  enabled = ref(true),
  issued = ref<Row | null>(null)
const factor = ref(''),
  networks = ref(''),
  scopeOptions = [
    { value: 'overview:read', label: '运营概览' },
    { value: 'orders:read', label: '订单与支付' },
    { value: 'refunds:read', label: '退款查询' },
    { value: 'notifications:read', label: '通知' },
    { value: 'funds:read', label: '资金与流水' },
    { value: 'channels:read', label: '收款通道' },
    { value: 'transfers:read', label: '转账申请查询' }
  ],
  scopes = ref<string[]>(scopeOptions.map(x => x.value))
const owner = computed(() => props.identity.role === 'OWNER'),
  allowed = computed(
    () => props.kind === 'security' || props.kind === 'collection-channels' || owner.value
  )
let disposed = false
async function load() {
  if (!allowed.value || props.kind === 'security') return
  busy.value = true
  error.value = ''
  try {
    const r = await portal<Row[]>(
      props.kind === 'subaccounts' ? 'users' : props.kind,
      {},
      props.token
    )
    if (!disposed) rows.value = r
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
function start(a: string, r?: Row) {
  if (busy.value) return
  action.value = a
  selected.value = r ?? null
  password.value = ''
  factor.value = ''
  networks.value = ''
  scopes.value = r?.scopes ?? scopeOptions.map(x => x.value)
  newPassword.value = ''
  username.value = r?.username ?? ''
  enabled.value = r?.status !== 0
  name.value = ''
  expires.value = ''
  error.value = ''
  notice.value = ''
}
async function submit() {
  if (busy.value || !action.value || !password.value) return
  busy.value = true
  error.value = ''
  try {
    const body: Record<string, unknown> = { password: password.value, factor: factor.value.trim() }
    if (action.value === 'password') body.new_password = newPassword.value
    if (action.value === 'user.save')
      Object.assign(body, {
        id: selected.value?.id ?? 0,
        username: username.value.trim(),
        status: enabled.value ? 1 : 0,
        new_password: newPassword.value,
        scopes: scopes.value
      })
    if (action.value === 'credential.create') {
      body.name = name.value.trim()
      body.ip_prefixes = networks.value.split(/[\s,，]+/).filter(Boolean)
      if (expires.value) {
        const dt = new Date(expires.value)
        if (!Number.isFinite(dt.getTime())) throw Error('无效有效期')
        body.expires_at = dt.toISOString()
      }
    }
    if (action.value === 'credential.revoke') body.id = selected.value?.id
    const a = action.value,
      r = await portal<Row>(a, body, props.token)
    if (disposed) return
    action.value = ''
    if (a === 'password') {
      emit('logout')
      return
    }
    if (a === 'credential.create') issued.value = r
    await load()
    notice.value = '变更已保存'
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    password.value = ''
    factor.value = ''
    newPassword.value = ''
    busy.value = false
  }
}
const columns = computed<DataTableColumns<Row>>(() => {
  if (props.kind === 'collection-channels')
    return [
      { title: '支付方式', key: 'method_name' },
      { title: '通道名称', key: 'channel_name' },
      { title: '费率 (bp)', key: 'fee_bp' },
      {
        title: '配置状态',
        key: 'configured_enabled',
        render: r => (r.configured_enabled ? '已启用' : '未启用')
      }
    ]
  if (props.kind === 'subaccounts')
    return [
      { title: '账号', key: 'username' },
      { title: '角色', key: 'role' },
      { title: '授权范围', key: 'scopes', render: r => (r.scopes ?? []).join('、') },
      { title: '状态', key: 'status', render: r => (r.status === 1 ? '启用' : '停用') },
      {
        title: '操作',
        key: 'op',
        render: r =>
          r.role === 'READER'
            ? h(
                NButton,
                { text: true, type: 'primary', onClick: () => start('user.save', r) },
                () => '编辑 / 重置密码'
              )
            : '—'
      }
    ]
  return [
    { title: '名称', key: 'name' },
    { title: 'API Key', key: 'api_key' },
    {
      title: 'IP 白名单',
      key: 'ip_prefixes',
      render: r => (r.ip_prefixes ?? []).join('、') || '未限制'
    },
    { title: '有效期', key: 'expires_at', render: r => r.expires_at ?? '无期限' },
    {
      title: '状态',
      key: 'status',
      render: r =>
        r.status !== 1
          ? '停用'
          : r.expires_at && Date.parse(r.expires_at) <= Date.now()
            ? '已过期'
            : '启用'
    },
    {
      title: '操作',
      key: 'op',
      render: r =>
        r.status === 1
          ? h(
              NButton,
              { text: true, type: 'error', onClick: () => start('credential.revoke', r) },
              () => '停用'
            )
          : '—'
    }
  ]
})
onMounted(load)
onUnmounted(() => {
  disposed = true
  password.value = ''
  factor.value = ''
  newPassword.value = ''
  issued.value = null
})
useOperationNotice(notice)
</script>
<template>
  <section class="surface-card">
    <n-alert v-if="error" type="error" class="page-notice">{{ error }}</n-alert
    ><n-alert v-if="!allowed" type="warning">仅商户所有者可管理凭证及子账户。</n-alert
    ><template v-else-if="kind === 'security'"
      ><dl class="detail-grid">
        <dt>商户名</dt>
        <dd>{{ identity.merchant_name || '商户名称暂不可用' }}</dd>
        <dt>账号</dt>
        <dd>{{ identity.username }}</dd>
        <dt>角色</dt>
        <dd>{{ identity.role }}</dd>
      </dl>
      <n-alert type="info"
        >会话保存在当前浏览器标签页中，刷新后继续使用，2 小时到期；修改密码撤销旧会话。启用 MFA
        后，登录与敏感操作均要求新验证码或恢复码。</n-alert
      ><n-button type="primary" @click="start('password')">修改密码</n-button
      ><MerchantMFA :token="token" @reauth="emit('logout')" /></template
    ><template v-else
      ><n-alert v-if="kind === 'collection-channels'" type="info" class="page-notice"
        >仅展示该商户自身授权和配置，不代表实时额度、上游在线或可交易。</n-alert
      ><n-alert v-else-if="kind === 'credentials'" type="info" class="page-notice"
        >仅所有者凭当前密码创建/停用。Secret 仅显示一次；创建新 Key 后验证接入再停用旧 Key。IP
        白名单默认校验实际 TCP 对端；仅显式受信代理才解析
        X-Forwarded-For，代理须正确清洗/追加转发链。</n-alert
      ><n-alert v-else type="info" class="page-notice"
        >子账户按显式授权的模块读取所属商户数据；不能管理凭证或其他账号，修改授权后原会话撤销。</n-alert
      ><n-space class="page-notice"
        ><n-button :loading="busy" @click="load">刷新</n-button
        ><n-button v-if="kind === 'credentials'" type="primary" @click="start('credential.create')"
          >创建 API Key</n-button
        ><n-button v-if="kind === 'subaccounts'" type="primary" @click="start('user.save')"
          >新增子账户</n-button
        ></n-space
      ><n-data-table
        :data="rows"
        :columns="columns"
        :loading="busy"
        :pagination="{ pageSize: 20 }"
        size="small"
    /></template>
  </section>
  <n-modal class="secondary-dialog"
    :show="!!action"
    preset="card"
    :title="action === 'credential.create' ? '新建 API Key' : action === 'credential.revoke' ? '停用 API Key' : action === 'user.save' ? '编辑子账户' : '账户安全验证'"
    style="width: min(520px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><n-alert v-if="error" type="error">{{ error }}</n-alert
    ><n-form label-placement="top"
      ><template v-if="action === 'user.save'"
        ><n-form-item label="子账户名称"
          ><n-input v-model:value="username" :disabled="!!selected || busy" /></n-form-item
        ><n-form-item label="启用"
          ><n-switch v-model:value="enabled" :disabled="busy" /></n-form-item
        ><n-form-item label="读取权限（未选择即拒绝）"
          ><n-checkbox-group v-model:value="scopes"
            ><n-space vertical
              ><n-checkbox
                v-for="opt in scopeOptions"
                :key="opt.value"
                :value="opt.value"
                :disabled="busy"
                >{{ opt.label }}</n-checkbox
              ></n-space
            ></n-checkbox-group
          ></n-form-item
        ></template
      ><n-form-item
        v-if="action === 'password' || action === 'user.save'"
        label="新密码（至少 12 字节；编辑子账户可留空）"
        ><n-input v-model:value="newPassword" type="password" :disabled="busy" /></n-form-item
      ><template v-if="action === 'credential.create'"
        ><div class="secondary-context"><strong>HMAC-SHA256</strong><span>商户 API 签名凭证</span></div><n-form-item label="Key 名称"
          ><n-input v-model:value="name" :maxlength="64" :disabled="busy" /></n-form-item
        ><n-form-item label="到期时间（本地时间，可选）"
          ><input v-model="expires" type="datetime-local" :disabled="busy" /></n-form-item
        ><n-form-item label="来源 IP / CIDR（可选，空格或换行分隔）"
          ><n-input
            v-model:value="networks"
            type="textarea"
            placeholder="203.0.113.10/32"
            :disabled="busy" /></n-form-item
      ></template>
      <p v-if="action === 'credential.revoke'">
        确认停用 {{ selected?.api_key }}？可能影响商户接口和通知签名。
      </p>
      <n-form-item label="当前账号密码（重新验证）"
        ><n-input v-model:value="password" type="password" :disabled="busy" /></n-form-item
      ><n-form-item label="MFA 验证码 / 恢复码（未启用可留空）"
        ><n-input v-model:value="factor" :disabled="busy" /></n-form-item></n-form
    ><template #footer
      ><n-space justify="end"
        ><n-button
          :disabled="busy"
          @click="
            action = '';
            password = '';
            factor = '';
            newPassword = '';
          "
          >取消</n-button
        ><n-button type="primary" :loading="busy" :disabled="!password" @click="submit"
          >确认</n-button
        ></n-space
      ></template
    ></n-modal
  >
  <n-modal class="secondary-dialog"
    :show="!!issued"
    preset="card"
    title="一次性 API 凭证"
    style="width: min(560px, 94vw)"
    :closable="false"
    :mask-closable="false"
    ><n-alert type="warning"
      >Secret 仅本次显示，必须保存在商户服务端安全存储，不要写入浏览器代码或日志。</n-alert
    >
    <p>API Key</p>
    <n-input :value="issued?.api_key" readonly />
    <p>API Secret</p>
    <n-input :value="issued?.api_secret" readonly /><template #footer
      ><n-button type="primary" @click="issued = null">已安全保存</n-button></template
    ></n-modal
  >
</template>
