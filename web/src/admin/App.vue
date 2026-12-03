<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import {NAlert,NButton,NForm,NFormItem,NInput,NSpace,NTag} from 'naive-ui'
import {api,has,setToken,type Identity} from '../api'
import {pages} from '../pages'
import {adminViews,type Loader} from '../shared/operations'
import AdminPage from '../components/AdminPage.vue'
import ReconciliationCases from '../components/ReconciliationCases.vue'
import LedgerAdjustments from '../components/LedgerAdjustments.vue'
import DataWorkspace from '../shared/DataWorkspace.vue'
import Overview from '../shared/Overview.vue'
const props=defineProps<{pageKey:string}>()
const emit=defineEmits<{navigate:[page:string]}>()
const identity=ref<Identity|null>(null),username=ref(''),password=ref(''),error=ref(''),busy=ref(false),mobile=ref(false)
const groups=[{label:'工作台',keys:['dashboard']},{label:'商户管理',keys:['merchants','paymentconfigs','authorizations','credentials']},{label:'支付中心',keys:['methods','plugins','channels','groups','channel-stats','channel-pending']},{label:'交易管理',keys:['bizorders','payorders','refunds','notifications']},{label:'财务管理',keys:['accounts','journals','reconciliations','reconciliation-cases','ledger-adjustments','trial-balance','payouts']},{label:'系统管理',keys:['configs','admins','roles']}]
const special:Record<string,{title:string;permission:string;desc:string}>={dashboard:{title:'运营概览',permission:'trade:read',desc:'订单、支付与退款的真实运营数据。'},'reconciliation-cases':{title:'对账差异案件',permission:'ledger:reconcile:read',desc:'认领、调查、审批、凭证和处理记录。'},'ledger-adjustments':{title:'Ledger 调账与冲正',permission:'ledger:adjustment:read',desc:'复式记账、审批与过账控制。'}}
function title(k:string){return special[k]?.title??adminViews[k]?.title??pages[k]?.title??'页面不可用'}
function allowed(k:string){const p=special[k]?.permission??adminViews[k]?.permission??pages[k]?.permission;return !!identity.value&&p!==undefined&&has(identity.value,p)}
const active=computed(()=>props.pageKey),view=computed(()=>adminViews[active.value]),nav=computed(()=>groups.map(g=>({...g,keys:g.keys.filter(allowed)})).filter(g=>g.keys.length)),desc=computed(()=>special[active.value]?.desc??view.value?.description??pages[active.value]?.desc??'请选择有权限的功能。')
const load:Loader=(action,body)=>api(action,body)
function navigate(k:string){mobile.value=false;emit('navigate',k)}
let disposed=false
async function login(){if(busy.value)return;busy.value=true;error.value='';try{const r=await api<{token:string;identity:Identity}>('login',{username:username.value,password:password.value});if(disposed)return;setToken(r.token);identity.value=r.identity;password.value='';if(!allowed(active.value))navigate(nav.value[0]?.keys[0]??'dashboard')}catch(e){if(!disposed)error.value=(e as Error).message}finally{busy.value=false}}
function clear(){setToken('');identity.value=null;password.value='';mobile.value=false}
async function logout(){try{await api('logout')}catch{}finally{clear()}}
function expired(){clear();error.value='会话已过期，请重新登录'}
onMounted(()=>{document.title='GoPay · 管理平台';window.addEventListener('gopay-session-expired',expired)})
onUnmounted(()=>{disposed=true;window.removeEventListener('gopay-session-expired',expired);clear()});watch(active,()=>{mobile.value=false})
</script>
<template><main v-if="!identity" class="login-shell"><section class="login-story"><div class="brand-block" style="padding:0"><span class="brand-symbol">G</span><div><div class="brand-name">GoPay</div><div class="brand-sub">ADMIN · PLATFORM</div></div></div><h1>统一支付管理平台</h1><p>连接商户、通道与交易，集中管理支付运营、账户资金及财务对账。</p><p style="font-size:12px">开发环境 · 未通过真实资金验收</p></section><section class="login-panel"><div class="login-form"><h2>管理员登录</h2><p class="muted">使用已创建的管理员账号进入控制台。</p><n-alert v-if="error" type="error">{{error}}</n-alert><n-form label-placement="top" @submit.prevent="login"><n-form-item label="账号"><n-input v-model:value="username" placeholder="管理员账号" :input-props="{autocomplete:'username'}"/></n-form-item><n-form-item label="密码"><n-input v-model:value="password" type="password" :input-props="{autocomplete:'current-password'}" @keyup.enter="login"/></n-form-item><n-button type="primary" block size="large" :loading="busy" :disabled="!username||!password" @click="login">登录管理平台</n-button></n-form><p class="muted" style="font-size:12px">MFA 尚未接入；首次安装通过服务端 CLI 创建管理员。</p><a href="/merchant/">前往商户中心</a></div></section></main>
<div v-else class="workspace"><aside class="rail" :class="{open:mobile}"><div class="brand-block"><span class="brand-symbol">G</span><div><div class="brand-name">GoPay</div><div class="brand-sub">平台管理</div></div></div><template v-for="g in nav" :key="g.label"><div class="nav-section">{{g.label}}</div><button v-for="k in g.keys" :key="k" class="nav-button" :aria-current="active===k?'page':undefined" @click="navigate(k)"><span class="nav-dot"/>{{title(k)}}</button></template></aside><main class="main-pane"><header class="topbar"><n-space align="center"><n-button class="mobile-only" size="small" @click="mobile=!mobile">菜单</n-button><span class="crumb">平台管理 / <strong>{{title(active)}}</strong></span></n-space><n-space align="center"><n-tag size="small" type="warning">开发环境</n-tag><span>{{identity.username}}</span><n-button size="small" @click="logout">退出</n-button></n-space></header><div class="page-body"><div class="page-heading"><h1>{{title(active)}}</h1><p>{{desc}}</p></div><n-alert v-if="!allowed(active)" type="warning">当前账号没有此页面权限，或此路由尚未实现。</n-alert><template v-else><Overview v-if="active==='dashboard'" :load="load" action="trade.stats.overview"/><ReconciliationCases v-else-if="active==='reconciliation-cases'" :identity="identity"/><LedgerAdjustments v-else-if="active==='ledger-adjustments'" :identity="identity"/><DataWorkspace v-else-if="view" :key="active" :view="view" :load="load" :can-retry="has(identity,'trade:notify:retry')"/><AdminPage v-else-if="pages[active]" :key="active" :page-key="active" :identity="identity"/></template></div></main></div></template>
