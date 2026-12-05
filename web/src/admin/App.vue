<script setup lang="ts">
import { useOperationMessages } from '../shared/operationMessages'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NSpace, NTag } from 'naive-ui'
import { api, has, hasToken, setToken, type Identity } from '../api'
import { pages } from '../pages'
import { adminViews, type Loader } from '../shared/operations'
import AdminPage from '../components/AdminPage.vue'
import ReconciliationCases from '../components/ReconciliationCases.vue'
import LedgerAdjustments from '../components/LedgerAdjustments.vue'
import DataWorkspace from '../shared/DataWorkspace.vue'
import Overview from '../shared/Overview.vue'
import RoleMatrix from '../components/RoleMatrix.vue'
import StatementWorkspace from '../components/StatementWorkspace.vue'
import MerchantEditor from '../components/MerchantEditor.vue'
import ChannelCreate from '../components/ChannelCreate.vue'
import FundsOverview from '../components/FundsOverview.vue'
import SystemConfig from '../components/SystemConfig.vue'
import AdminMFA from '../components/AdminMFA.vue'
import FileCatalog from '../components/FileCatalog.vue'
import ServiceHealth from '../components/ServiceHealth.vue'
import SettlementTasks from '../components/SettlementTasks.vue'
import SettlementPlans from '../components/SettlementPlans.vue'
import TransferWorkspace from '../components/TransferWorkspace.vue'
const feedback = useOperationMessages()
const props = defineProps<{ pageKey: string }>()
const emit = defineEmits<{ navigate: [page: string] }>()
const identity = ref<Identity | null>(null),
  username = ref(''),
  password = ref(''),
  factor = ref(''),
  error = ref(''),
  busy = ref(false),
  mobile = ref(false)
const groups = [
  { label: '工作台', keys: ['dashboard'] },
  { label: '商户管理', keys: ['merchants', 'paymentconfigs', 'authorizations', 'credentials'] },
  {
    label: '支付中心',
    keys: [
      'methods',
      'plugins',
      'channels',
      'groups',
      'channel-stats',
      'channel-pending',
      'quota-reservations'
    ]
  },
  {
    label: '交易管理',
    keys: [
      'payorders',
      'refunds',
      'transfers',
      'exceptions',
      'callbacks',
      'notifications'
    ]
  },
  {
    label: '财务管理',
    keys: [
      'funds-overview',
      'accounts',
      'journals',
      'holds',
      'settlements',
      'settlement-tasks',
      'settlement-plans',
      'reconciliations',
      'reconciliation-cases',
      'ledger-adjustments',
      'trial-balance',
      'payouts'
    ]
  },
  {
    label: '系统管理',
    keys: [
      'configs',
      'admins',
      'roles',
      'role-matrix',
      'files',
      'service-health',
      'account-security'
    ]
  }
]
const statementRevision = ref(0)
const special: Record<string, { title: string; permission: string; desc: string }> = {
  transfers: {
    title: '转账申请',
    permission: 'trade:read',
    desc: '独立申请与复核；复核后由受控 Worker 预占 Ledger 应付余额并调用已配置的支付机构转账接口。执行开关默认关闭，最终状态以服务端查单为准。'
  },
  'settlement-tasks': {
    title: '清算任务',
    permission: 'ledger:settlement:read',
    desc: '仅对已完整匹配的标准账单调度过账。'
  },
  'settlement-plans': {
    title: '商户结算计划',
    permission: 'ledger:payout:read',
    desc: '按商户结算策略生成快照；人工复核后仅预占 Ledger 应付余额，不执行银行转账。'
  },
  'service-health': {
    title: '服务状态',
    permission: 'system:health:read',
    desc: 'RPC 与数据库实际就绪检查，不代表上游或资金可用。'
  },
  files: {
    title: '文件管理',
    permission: 'system:file:read',
    desc: '经权限、类型校验及主备存储的通用文件目录。'
  },
  'funds-overview': {
    title: '资金总览',
    permission: 'ledger:account:read',
    desc: '实时复式账面科目汇总，不等于真实银行余额。'
  },
  'role-matrix': {
    title: '角色权限矩阵',
    permission: 'system:role:read',
    desc: '按角色查看实际权限分配。'
  },
  'account-security': { title: '账户资料与安全', permission: '', desc: '当前登录身份及会话保护。' },
  dashboard: {
    title: '运营概述',
    permission: 'trade:read',
    desc: '订单、支付与退款的真实运营数据。'
  },
  'reconciliation-cases': {
    title: '对账差异案件',
    permission: 'ledger:reconcile:read',
    desc: '认领、调查、审批、凭证和处理记录。'
  },
  'ledger-adjustments': {
    title: 'Ledger 调账与冲正',
    permission: 'ledger:adjustment:read',
    desc: '复式记账、审批与过账控制。'
  }
}
function editorMerchant(k: string) {
  const m = /^merchant-edit-(\d+)$/.exec(k)
  const id = m ? Number(m[1]) : 0
  return Number.isSafeInteger(id) && id > 0 ? id : 0
}
function title(k: string) {
  if (editorMerchant(k)) return '商户详情与配置'
  if (k === 'channel-new') return '新增支付通道'
  return special[k]?.title ?? adminViews[k]?.title ?? pages[k]?.title ?? '页面不可用'
}
function allowed(k: string) {
  if (k === 'configs')
    return (
      !!identity.value &&
      (has(identity.value, 'system:config:read') ||
        has(identity.value, 'system:config:storage:read'))
    )
  if (editorMerchant(k)) return !!identity.value && has(identity.value, 'merchant:read')
  if (k === 'channel-new')
    return (
      !!identity.value &&
      has(identity.value, 'channel:read') &&
      has(identity.value, 'channel:write')
    )
  const p = special[k]?.permission ?? adminViews[k]?.permission ?? pages[k]?.permission
  return !!identity.value && p !== undefined && (p === '' || has(identity.value, p))
}
const active = computed(() => props.pageKey),
  view = computed(() => adminViews[active.value]),
  nav = computed(() =>
    groups.map(g => ({ ...g, keys: g.keys.filter(allowed) })).filter(g => g.keys.length)
  ),
  desc = computed(
    () =>
      special[active.value]?.desc ??
      view.value?.description ??
      pages[active.value]?.desc ??
      '请选择有权限的功能。'
  )
const load: Loader = (action, body) => api(action, body)
function navigate(k: string) {
  mobile.value = false
  emit('navigate', k)
}
const restoring = ref(hasToken())
let disposed = false
async function login() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const r = await api<{ token: string; identity: Identity }>('login', {
      username: username.value,
      password: password.value,
      factor: factor.value.trim()
    })
    if (disposed) return
    setToken(r.token)
    identity.value = r.identity
    password.value = ''
    factor.value = ''
    if (!allowed(active.value)) navigate(nav.value[0]?.keys[0] ?? 'dashboard')
  } catch (e) {
    if (!disposed) error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
function clear() {
  setToken('')
  identity.value = null
  password.value = ''
  factor.value = ''
  mobile.value = false
}
async function logout() {
  try {
    await api('logout')
  } catch {
  } finally {
    clear()
  }
}
function expired() {
  clear()
  feedback.error('会话已过期，请重新登录')
}
onMounted(async () => {
  document.title = 'GoPay · 管理平台'
  window.addEventListener('gopay-session-expired', expired)
  if (restoring.value) {
    busy.value = true
    try {
      const current = await api<Identity>('me')
      if (!disposed) identity.value = current
    } catch (e) {
      if (!disposed) error.value = (e as Error).message
    } finally {
      if (!disposed) { restoring.value = false; busy.value = false }
    }
  }
})
onUnmounted(() => {
  disposed = true
  window.removeEventListener('gopay-session-expired', expired)
  setToken('', false)
  identity.value = null
})
watch(active, () => {
  mobile.value = false
})
</script>
<template>
  <main v-if="restoring" class="login-shell"><p role="status">正在恢复登录状态…</p></main>
  <main v-else-if="!identity" class="login-shell">
    <section class="login-story">
      <div class="brand-block" style="padding: 0">
        <span class="brand-symbol">G</span>
        <div>
          <div class="brand-name">GoPay</div>
          <div class="brand-sub">ADMIN · PLATFORM</div>
        </div>
      </div>
      <h1>统一支付管理平台</h1>
      <p>连接商户、通道与交易，集中管理支付运营、账户资金及财务对账。</p>
      <p style="font-size: 12px">开发环境 · 未通过真实资金验收</p>
    </section>
    <section class="login-panel">
      <div class="login-form">
        <h2>管理员登录</h2>
        <p class="muted">使用已创建的管理员账号进入控制台。</p>
        <n-alert v-if="error" type="error">{{ error }}</n-alert
        ><n-form label-placement="top" @submit.prevent="login"
          ><n-form-item label="账号"
            ><n-input
              v-model:value="username"
              placeholder="管理员账号"
              :input-props="{ autocomplete: 'username' }" /></n-form-item
          ><n-form-item label="密码"
            ><n-input
              v-model:value="password"
              type="password"
              :input-props="{ autocomplete: 'current-password' }"
              @keyup.enter="login" /></n-form-item
          ><n-form-item label="MFA 验证码 / 恢复码（未启用可留空）"
            ><n-input
              v-model:value="factor"
              :input-props="{ autocomplete: 'one-time-code' }"
              @keyup.enter="login" /></n-form-item
          ><n-button
            type="primary"
            block
            size="large"
            :loading="busy"
            :disabled="!username || !password"
            @click="login"
            >登录管理平台</n-button
          ></n-form
        >
        <p class="muted" style="font-size: 12px">
          已启用 MFA 的账户必须提交验证码或一次性恢复码。首次安装通过服务端 CLI 创建管理员。
        </p>
        <a href="/merchant/">前往商户中心</a>
      </div>
    </section>
  </main>
  <div v-else class="workspace">
    <aside class="rail" :class="{ open: mobile }">
      <div class="brand-block">
        <span class="brand-symbol">G</span>
        <div>
          <div class="brand-name">GoPay</div>
          <div class="brand-sub">平台管理</div>
        </div>
      </div>
      <template v-for="g in nav" :key="g.label"
        ><div class="nav-section">{{ g.label }}</div>
        <button
          v-for="k in g.keys"
          :key="k"
          class="nav-button"
          :aria-current="active === k ? 'page' : undefined"
          @click="navigate(k)"
        >
          <span class="nav-dot" />{{ title(k) }}
        </button></template
      >
    </aside>
    <main class="main-pane">
      <header class="topbar">
        <n-space align="center"
          ><n-button class="mobile-only" size="small" @click="mobile = !mobile">菜单</n-button
          ><span class="crumb"
            >平台管理 / <strong>{{ title(active) }}</strong></span
          ></n-space
        ><n-space align="center"
          ><n-tag size="small" type="warning">开发环境</n-tag><span>{{ identity.username }}</span
          ><n-button size="small" @click="logout">退出</n-button></n-space
        >
      </header>
      <div class="page-body">
        <div v-if="active !== 'dashboard'" class="page-heading">
          <h1>{{ title(active) }}</h1>
          <p>{{ desc }}</p>
        </div>
        <n-alert v-if="!allowed(active)" type="warning"
          >当前账号没有此页面权限，或此路由尚未实现。</n-alert
        ><template v-else
          ><MerchantEditor
            v-if="editorMerchant(active)"
            :key="'merchant-editor:' + active"
            :merchant-id="editorMerchant(active)"
            :identity="identity"
            @navigate="navigate" /><ChannelCreate
            v-else-if="active === 'channel-new'"
            :identity="identity"
            @navigate="navigate" /><FundsOverview
            v-else-if="active === 'funds-overview'" /><Overview
            v-else-if="active === 'dashboard'"
            :load="load"
            action="dashboard.overview"
            :admin="true"
            :can-navigate="allowed"
            @navigate="navigate" /><ReconciliationCases
            v-else-if="active === 'reconciliation-cases'"
            :identity="identity" /><LedgerAdjustments
            v-else-if="active === 'ledger-adjustments'"
            :identity="identity" /><RoleMatrix v-else-if="active === 'role-matrix'" />
          <section v-else-if="active === 'account-security'" class="surface-card">
            <h3>当前账户</h3>
            <dl class="detail-grid">
              <dt>登录账号</dt>
              <dd>{{ identity.username }}</dd>
              <dt>账户类型</dt>
              <dd>{{ identity.root ? '根管理员' : '委派管理员' }}</dd>
            </dl>
            <AdminMFA @reauth="clear" />
          </section>
          <template v-else-if="(active === 'reconciliations' || active === 'settlements') && view"
            ><StatementWorkspace
              :identity="identity"
              @changed="statementRevision++" /><DataWorkspace
              :key="active + '-' + statementRevision"
              :view="view"
              :load="load" /></template
          ><DataWorkspace
            v-else-if="view"
            :key="'data-workspace:' + active"
            :view="view"
            :load="load"
            :can-retry="has(identity, 'trade:notify:retry')"
            :can-query="has(identity, 'trade:query')"
            :can-refund="identity.root"
            :can-manage-exception="has(identity, 'trade:exception:manage')" /><TransferWorkspace
            v-else-if="active === 'transfers'"
            :admin="true"
            :can-review="has(identity, 'trade:transfer:review')" /><SettlementTasks
            v-else-if="active === 'settlement-tasks'"
            :identity="identity" /><SettlementPlans
            v-else-if="active === 'settlement-plans'"
            :identity="identity" /><ServiceHealth
            v-else-if="active === 'service-health'" /><FileCatalog
            v-else-if="active === 'files'"
            :identity="identity" /><SystemConfig
            v-else-if="active === 'configs'"
            :identity="identity" /><AdminPage
            v-else-if="pages[active]"
            :key="'admin-page:' + active"
            :page-key="active"
            :identity="identity"
            @navigate="navigate"
        /></template>
      </div>
    </main>
  </div>
</template>
