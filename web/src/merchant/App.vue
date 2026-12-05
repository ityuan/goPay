<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NInput, NModal, NSpace, NTag } from 'naive-ui'
import { merchantViews, type Row, type Loader } from '../shared/operations'
import {
  importSigningKey,
  signedRead,
  signedRefund,
  signingMaterial,
  type RefundRequest
} from './hmac'
import CopyButton from '../shared/CopyButton.vue'
import DataWorkspace from '../shared/DataWorkspace.vue'
import Overview from '../shared/Overview.vue'
import RefundCreate from './RefundCreate.vue'
import PortalSettings from './PortalSettings.vue'
import TransferWorkspace from '../components/TransferWorkspace.vue'
import { portal, portalRead, type PortalIdentity } from './portal'
import { APIError } from '../api'
import { readSession, writeSession } from '../session'
const props = defineProps<{ pageKey: string }>()
const emit = defineEmits<{ navigate: [page: string] }>()
const apiKey = ref(''),
  secret = ref(''),
  connected = ref(false),
  key = shallowRef<CryptoKey | null>(null),
  busy = ref(false),
  error = ref(''),
  mobile = ref(false)
const mode = ref<'portal' | 'hmac'>('portal'),
  portalToken = ref(''),
  who = ref<PortalIdentity | null>(null),
  merchantCode = ref(''),
  username = ref(''),
  password = ref(''),
  factor = ref('')
const preview = ref<{ canonical: string; signature: string } | null>(null),
  previewOpen = ref(false),
  previewBusy = ref(false)
const groups = [
  { label: '工作台', keys: ['overview'] },
  {
    label: '交易管理',
    keys: ['payments', 'refunds', 'transfers', 'notifications', 'collection-channels']
  },
  { label: '资金管理', keys: ['balance', 'journals', 'payouts'] },
  {
    label: '开发者中心',
    keys: ['credentials', 'integration', 'signing', 'security', 'subaccounts']
  }
]
const titles: Record<string, string> = {
  overview: '商户工作台',
  transfers: '转账申请',
  integration: '接入文档',
  signing: '签名调试',
  credentials: 'API 凭证',
  security: '账户安全',
  subaccounts: '子账户管理',
  'collection-channels': '收款通道'
}
const active = computed(() => props.pageKey),
  view = computed(() => merchantViews[active.value])
const pageScope: Record<string, string> = {
  overview: 'overview:read',
  orders: 'orders:read',
  payments: 'orders:read',
  refunds: 'refunds:read',
  notifications: 'notifications:read',
  balance: 'funds:read',
  journals: 'funds:read',
  payouts: 'funds:read',
  'collection-channels': 'channels:read',
  transfers: 'transfers:read'
}
function visiblePage(p: string) {
  if (!who.value) return true
  if (['credentials', 'subaccounts'].includes(p)) return who.value.role === 'OWNER'
  return !pageScope[p] || who.value.scopes.includes(pageScope[p])
}
const nav = computed(() =>
  groups.map(g => ({ ...g, keys: g.keys.filter(visiblePage) })).filter(g => g.keys.length)
)
const title = (p: string) => titles[p] ?? merchantViews[p]?.title ?? '页面不可用'
const masked = computed(() =>
  apiKey.value.length > 12 ? apiKey.value.slice(0, 7) + '••••' + apiKey.value.slice(-4) : '••••'
)
const refundRevision = ref(0)
function switchMode(nextMode: 'portal' | 'hmac') {
  if (busy.value) return
  mode.value = nextMode
  error.value = ''
}
async function requestRefund(
  payload: RefundRequest,
  reauth?: { password: string; factor: string }
) {
  if (who.value && portalToken.value) {
    return portal(
      'refund.create',
      { ...payload, password: reauth?.password ?? '', factor: reauth?.factor ?? '' },
      portalToken.value
    )
  }
  if (!key.value || !connected.value) throw Error('请先连接商户测试凭证')
  return signedRefund(apiKey.value, key.value, payload)
}
const load: Loader = async (action, body) => {
  if (who.value && portalToken.value) {
    try {
      return await portalRead(portalToken.value, action, body)
    } catch (e) {
      if (e instanceof APIError && e.status === 401) disconnect()
      throw e
    }
  }
  if (action === '/open/v1/collection-channels') throw Error('HMAC 联调模式不提供通道列表，请使用商户账号登录')
  if (!key.value || !connected.value) throw Error('请先连接商户测试凭证')
  return signedRead(apiKey.value, key.value, action, body)
}
function navigate(p: string) {
  mobile.value = false
  emit('navigate', p)
}
let generation = 0
async function login() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  const id = ++generation
  try {
    const r = await portal<{ token: string; identity: PortalIdentity }>('login', {
      merchant_code: merchantCode.value.trim(),
      username: username.value.trim(),
      password: password.value,
      factor: factor.value.trim()
    })
    if (id !== generation) return
    writeSession('merchant', r.token)
    portalToken.value = r.token
    who.value = r.identity
    connected.value = true
    navigate(visiblePage('overview') ? 'overview' : (nav.value[0]?.keys[0] ?? 'security'))
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    password.value = ''
    factor.value = ''
    if (id === generation) busy.value = false
  }
}
async function logout() {
  const t = portalToken.value
  if (t) {
    try {
      await portal('logout', {}, t)
    } catch {}
  }
  disconnect()
}
async function connect() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  const id = ++generation
  try {
    apiKey.value = apiKey.value.trim()
    if (!/^mpay_[A-Za-z0-9_-]{11,123}$/.test(apiKey.value) || !secret.value)
      throw Error('请输入有效的测试 API Key 和 Secret')
    const imported = await importSigningKey(secret.value)
    secret.value = ''
    await signedRead(apiKey.value, imported, '/open/v1/overview', {})
    if (id !== generation) return
    key.value = imported
    connected.value = true
    navigate('overview')
  } catch (e) {
    if (id === generation) {
      error.value = (e as Error).message
      key.value = null
      connected.value = false
    }
  } finally {
    if (id === generation) {
      secret.value = ''
      busy.value = false
    }
  }
}
function disconnect(preserveSession = false) {
  if (!preserveSession) writeSession('merchant', '')
  generation++
  portalToken.value = ''
  who.value = null
  password.value = ''
  factor.value = ''
  key.value = null
  secret.value = ''
  apiKey.value = ''
  connected.value = false
  busy.value = false
  preview.value = null
  previewOpen.value = false
  previewBusy.value = false
  error.value = ''
}
async function makePreview() {
  if (!key.value || previewBusy.value) return
  const id = generation
  previewBusy.value = true
  error.value = ''
  try {
    const nonce = Array.from(crypto.getRandomValues(new Uint8Array(24)), n =>
      n.toString(16).padStart(2, '0')
    ).join('')
    const result = await signingMaterial(
      'GET',
      '/open/v1/overview',
      '',
      String(Math.floor(Date.now() / 1000)),
      nonce,
      '',
      '',
      key.value
    )
    if (id === generation) {
      preview.value = result
      previewOpen.value = true
    }
  } catch (e) {
    if (id === generation) error.value = (e as Error).message
  } finally {
    if (id === generation) previewBusy.value = false
  }
}
const restoring = ref(!!readSession('merchant'))
onMounted(async () => {
  document.title = 'GoPay · 商户中心'
  const saved = readSession('merchant')
  if (!saved) return
  const id = ++generation
  busy.value = true
  try {
    const current = await portal<PortalIdentity>('authorize', {}, saved)
    if (id !== generation) return
    portalToken.value = saved
    who.value = current
    connected.value = true
  } catch (e) {
    if (id === generation) {
      if (e instanceof APIError && e.status === 401) writeSession('merchant', '')
      error.value = (e as Error).message
    }
  } finally {
    if (id === generation) { restoring.value = false; busy.value = false }
  }
})
onUnmounted(() => disconnect(true))
</script>
<template>
  <main v-if="restoring" class="login-shell"><p role="status">正在恢复登录状态…</p></main>
  <main v-else-if="!connected" class="login-shell">
    <section class="login-story">
      <div class="brand-block" style="padding: 0">
        <span class="brand-symbol">G</span>
        <div>
          <div class="brand-name">GoPay</div>
          <div class="brand-sub">MERCHANT · WORKSPACE</div>
        </div>
      </div>
      <h1>商户收款与资金工作台</h1>
      <p>集中查看收款、退款、通知、账户余额和出款批次。</p>
    </section>
    <section class="login-panel">
      <div class="login-form">
        <h2>{{ mode === 'portal' ? '商户账号登录' : '商户开发联调' }}</h2>
        <n-space class="page-notice"
          ><n-button
            :type="mode === 'portal' ? 'primary' : 'default'"
            :disabled="busy"
            @click="switchMode('portal')"
            >账号登录</n-button
          ><n-button
            :type="mode === 'hmac' ? 'primary' : 'default'"
            :disabled="busy"
            @click="switchMode('hmac')"
            >HMAC 联调</n-button
          ></n-space
        ><template v-if="mode === 'portal'"
          ><n-alert v-if="error" type="error">{{ error }}</n-alert
          ><n-form label-placement="top" @submit.prevent="login"
            ><n-form-item label="商户编号"
              ><n-input v-model:value="merchantCode" :disabled="busy" /></n-form-item
            ><n-form-item label="账号"
              ><n-input v-model:value="username" :disabled="busy" /></n-form-item
            ><n-form-item label="密码"
              ><n-input
                v-model:value="password"
                type="password"
                :disabled="busy"
                @keyup.enter="login" /></n-form-item
            ><n-form-item label="MFA 验证码 / 恢复码（未启用可留空）"
              ><n-input v-model:value="factor" :disabled="busy" @keyup.enter="login" /></n-form-item
            ><n-button
              type="primary"
              block
              :loading="busy"
              :disabled="!merchantCode || !username || !password"
              @click="login"
              >登录商户中心</n-button
            ></n-form
          >
          <p class="muted">
            由平台根管理员开通所有者账号。子账户按授权范围读取，已启用 MFA 时须提供验证因素。
          </p></template
        ><template v-else
          ><n-alert type="warning" class="page-notice"
            >仅限 localhost 测试凭证。不要输入生产 Secret。密钥只在内存中使用，不写入浏览器存储、URL
            或日志。</n-alert
          ><n-alert v-if="error" type="error">{{ error }}</n-alert
          ><n-form label-placement="top" @submit.prevent="connect"
            ><n-form-item label="测试 API Key"
              ><n-input
                v-model:value="apiKey"
                :input-props="{ autocomplete: 'off' }"
                :disabled="busy"
                placeholder="mpay_…" /></n-form-item
            ><n-form-item label="测试 API Secret"
              ><n-input
                v-model:value="secret"
                type="password"
                :input-props="{ autocomplete: 'off' }"
                :disabled="busy"
                @keyup.enter="connect" /></n-form-item
            ><n-button
              type="primary"
              size="large"
              block
              :loading="busy"
              :disabled="!apiKey || !secret"
              @click="connect"
              >连接开发工作台</n-button
            ></n-form
          ></template
        >
        <p><a href="/admin/">前往管理员登录</a></p>
      </div>
    </section>
  </main>
  <div v-else class="workspace">
    <aside class="rail" :class="{ open: mobile }">
      <div class="brand-block">
        <span class="brand-symbol">G</span>
        <div>
          <div class="brand-name">GoPay</div>
          <div class="brand-sub">商户中心</div>
        </div>
      </div>
      <template v-for="g in nav" :key="g.label"
        ><div class="nav-section">{{ g.label }}</div>
        <button
          v-for="p in g.keys"
          :key="p"
          class="nav-button"
          :aria-current="active === p ? 'page' : undefined"
          @click="navigate(p)"
        >
          <span class="nav-dot" />{{ title(p) }}
        </button></template
      >
    </aside>
    <main class="main-pane">
      <header class="topbar">
        <n-space align="center"
          ><n-button class="mobile-only" size="small" @click="mobile = !mobile">菜单</n-button
          ><span class="crumb"
            >商户中心 / <strong>{{ title(active) }}</strong></span
          ></n-space
        ><n-space align="center"
          ><n-tag :type="who ? 'success' : 'warning'" size="small">{{
            who?.role ?? '联调模式'
          }}</n-tag
          ><span>{{ who?.username ?? masked }}</span
          ><n-button size="small" @click="logout">退出</n-button></n-space
        >
      </header>
      <div class="page-body">
        <div v-if="active !== 'overview'" class="page-heading">
          <h1>{{ title(active) }}</h1>
          <p>{{ view?.description ?? '仅展示当前已认证商户的数据。' }}</p>
        </div>
        <n-alert v-if="!visiblePage(active)" type="warning">当前账号没有该模块权限。</n-alert
        ><TransferWorkspace
          v-else-if="active === 'transfers' && who && who.scopes.includes('transfers:read')"
          :token="portalToken"
          :can-create="who.scopes.includes('transfers:write')"
        /><n-alert v-else-if="active === 'transfers'" type="warning"
          >当前账号没有转账申请读取权限；HMAC 联调模式不开放转账。</n-alert
        ><Overview
          v-else-if="active === 'overview'"
          :load="load"
          action="/open/v1/dashboard"
          :can-navigate="visiblePage"
          :load-security="who ? () => portal<Row>('mfa.status',{},portalToken) : undefined"
          @navigate="navigate"
        /><template v-else-if="active === 'refunds' && view"
          ><n-alert
            v-if="who && !who.scopes.includes('refunds:write')"
            type="info"
            class="page-notice"
            >当前账号仅有退款读取权限。</n-alert
          ><RefundCreate
            v-else
            :portal-mode="!!who"
            :submit="requestRefund"
            :load="load"
            @changed="refundRevision++" /><DataWorkspace
            :key="active + '-' + refundRevision"
            :view="view"
            :load="load" /></template
        ><DataWorkspace v-else-if="view" :key="'data-workspace:' + active" :view="view" :load="load" :can-refund="!who || who.scopes.includes('refunds:write')" :submit-refund="requestRefund" :portal-mode="!!who" /><PortalSettings
          v-else-if="
            who &&
            ['credentials', 'security', 'subaccounts', 'collection-channels'].includes(active)
          "
          :key="'portal-settings:' + active"
          :kind="active"
          :identity="who"
          :token="portalToken"
          @logout="disconnect()"
        />
        <section v-else-if="active === 'credentials'" class="surface-card">
          <h3>当前连接凭证</h3>
          <dl class="detail-grid">
            <dt>API Key</dt>
            <dd>{{ masked }}</dd>
            <dt>Secret</dt>
            <dd>仅保留不可导出的内存签名密钥</dd>
          </dl>
          <n-alert type="info"
            >当前商户开放接口不支持凭证自助创建、轮换或停用。请联系平台管理员。</n-alert
          >
        </section>
        <section
          v-else-if="['security', 'subaccounts', 'collection-channels'].includes(active)"
          class="surface-card"
        >
          <n-alert type="warning">{{
            active === 'collection-channels'
              ? '尚无商户收款通道查询接口；平台限额不可由商户修改。'
              : '独立商户账户、MFA 和子账户授权接口尚未实现。当前仅支持本地 HMAC 联调。'
          }}</n-alert>
        </section>
        <section v-else-if="active === 'integration'" class="surface-card">
          <h3>商户接入说明</h3>
          <p>
            商户 API 使用 HMAC-SHA256。服务端从凭证绑定商户身份；GET 无 body，签名包含规范化
            Query。时间戳为 Unix 秒，Nonce 每次唯一。
          </p>
          <dl class="detail-grid">
            <dt>签名请求头</dt>
            <dd>X-Api-Key / X-Timestamp / X-Nonce / X-Signature</dd>
            <dt>签名原文</dt>
            <dd>
              METHOD、PATH、QUERY、TIMESTAMP、NONCE、BODY SHA-256、IDEMPOTENCY-KEY，以换行符分隔。
            </dd>
            <dt>金额</dt>
            <dd>整数最小货币单位（CNY 为分）</dd>
            <dt>支付场景</dt>
            <dd>
              payment_method=alipay 支持 NATIVE / APP / H5；payment_method=wechat 支持 NATIVE / APP
              / H5 / JSAPI。默认 NATIVE，APP/H5/JSAPI
              由商户服务端按终端场景显式指定；payment_method=cashier 仅支持 NATIVE 收银台。
            </dd>
            <dt>微信 JSAPI</dt>
            <dd>
              商户应先通过微信 OAuth 获取当前付款人的 openid，并在 HMAC 签名请求中提交
              payer_openid；系统加密保存，不回显。
            </dd>
            <dt>H5 支付</dt>
            <dd>
              必须提交 HTTPS return_url 和由商户服务端确认的 payer_client_ip；微信 H5
              通道还须配置商户 H5 应用名称，系统将 return_url 作为 H5 app_url。服务端只接受 HTTPS
              微信/支付宝官方支付跳转地址。
            </dd>
            <dt>APP 支付</dt>
            <dd>
              API 返回官方 SDK 所需签名参数；由原生 App 调用支付宝/微信官方
              SDK，客户端回调不能替代服务端查单。
            </dd>
            <dt>收银台选择</dt>
            <dd>
              创建订单时 payment_method=cashier 仅可由付款人选择已授权且符合额度的 NATIVE
              收款方式；APP/H5/JSAPI 应由商户服务端按明确的 payment_method 和 payment_scene
              创建。确认后不可切换。
            </dd>
            <dt>微信商家转账</dt>
            <dd>
              收款账户须登记商户 AppID 下的 OpenID 和实名；独立复核后服务端执行，WAIT_USER_CONFIRM
              状态会返回 package_info。微信小程序/H5 使用 requestMerchantTransfer，APP 使用微信官方
              OpenSDK；客户端返回 ok 只代表确认页面展示成功，最终到账必须以服务端查单为准。
            </dd>
            <dt>支付宝商家转账</dt>
            <dd>
              使用 alipay.fund.trans.uni.transfer 发起、alipay.fund.trans.common.query
              查单；通道须配置已申报的 transfer_scene_name 并开通相应资金转账产品权限。
            </dd>
            <dt>退款</dt>
            <dd>
              商户退款通过退款 API 提交，merchant_refund_no 是幂等业务号；账号模式要求当前密码和 MFA
              重新认证。接口受理不等于退款成功，最终状态以服务端查单为准。
            </dd>
          </dl>
          <p>生产系统必须在商户服务端签名，不将 API Secret 分发到用户浏览器。</p>
        </section>
        <section v-else-if="active === 'signing'" class="surface-card">
          <h3>签名调试（本地生成，不发送请求）</h3>
          <n-alert type="info"
            >生成 GET /open/v1/overview 签名示例，不显示 Secret，不发起支付或退款。</n-alert
          ><n-alert v-if="who" type="info"
            >签名调试仅使用独立 HMAC 联调模式，不从商户账号读取 Secret。</n-alert
          ><n-button
            v-else
            style="margin: 16px 0"
            type="primary"
            :loading="previewBusy"
            @click="makePreview"
            >生成签名</n-button
          ><n-alert v-if="error" type="error">{{ error }}</n-alert
          ><n-modal class="secondary-dialog"
            v-model:show="previewOpen"
            preset="card"
            title="签名调试结果"
            style="width: min(620px, 94vw)"
            ><n-alert type="success" class="page-notice"
              >本地签名已生成；未发送请求、未进行服务端验签，不代表真实交易成功。</n-alert
            ><template v-if="preview"
              ><div class="section-head"><strong>规范化字符串（Canonical String）</strong><CopyButton :value="preview.canonical" /></div>
              <pre class="response-pre">{{ preview.canonical }}</pre>
              <div class="section-head"><strong>请求体 SHA-256</strong><CopyButton :value="preview.canonical.split('\n')[5]" /></div>
              <pre class="response-pre">{{ preview.canonical.split('\n')[5] }}</pre>
              <div class="section-head"><strong>生成签名（HMAC-SHA256）</strong><CopyButton :value="preview.signature" /></div>
              <pre class="response-pre">{{ preview.signature }}</pre></template
            ><template #footer
              ><n-space justify="end"
                ><n-button type="primary" @click="previewOpen = false">关闭</n-button></n-space
              ></template
            ></n-modal
          >
        </section>
        <n-alert v-else type="warning">此商户功能尚未接入，请从菜单选择可用功能。</n-alert>
      </div>
    </main>
  </div>
</template>
