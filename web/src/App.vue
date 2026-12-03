<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref} from 'vue'
import {NConfigProvider,NLayout,NLayoutSider,NLayoutHeader,NLayoutContent,NMenu,NCard,NAlert,NGrid,NGridItem,NStatistic,NTag,NButton,NForm,NFormItem,NInput,NSpace,NText,type MenuOption} from 'naive-ui'
import {api,has,setToken,type Identity} from './api'
import {pages} from './pages'
import AdminPage from './components/AdminPage.vue'
import Cashier from './components/Cashier.vue'
import ReconciliationCases from './components/ReconciliationCases.vue'
import LedgerAdjustments from './components/LedgerAdjustments.vue'
const cashierToken=window.location.hash.startsWith('#/cashier/')?window.location.hash.slice('#/cashier/'.length):''
const identity=ref<Identity|null>(null),active=ref('dashboard'),username=ref(''),password=ref(''),error=ref(''),busy=ref(false)
const groups=[{label:'商户管理',key:'merchant-menu',children:['merchants','paymentconfigs','authorizations','credentials']},{label:'支付中心',key:'payment-menu',children:['methods','plugins','channels','groups']},{label:'交易管理',key:'trade-menu',children:['bizorders','payorders']},{label:'系统管理',key:'system-menu',children:['configs','admins','roles']},{label:'财务管理',key:'finance-menu',children:[]}]
const menus=computed<MenuOption[]>(()=>[{label:'运营概览',key:'dashboard'},...groups.map(g=>({label:g.label,key:g.key,children:[...g.children,...(g.key==='finance-menu'&&identity.value&&has(identity.value,'ledger:reconcile:read')?['reconciliation-cases']:[]),...(g.key==='finance-menu'&&identity.value&&has(identity.value,'ledger:adjustment:read')?['ledger-adjustments']:[])].filter(k=>k==='reconciliation-cases'||k==='ledger-adjustments'||(identity.value&&pages[k]&&has(identity.value,pages[k].permission))).map(k=>({label:k==='reconciliation-cases'?'差异案件':k==='ledger-adjustments'?'Ledger 调账与冲正':pages[k].title,key:k}))})).filter(g=>g.children.length>0)])
async function login(){if(busy.value)return;busy.value=true;error.value='';try{const r=await api<{token:string;identity:Identity}>('login',{username:username.value,password:password.value});setToken(r.token);identity.value=r.identity;password.value='';active.value='dashboard'}catch(e){error.value=(e as Error).message}finally{busy.value=false}}
function clear(){setToken('');identity.value=null;password.value='';active.value='dashboard'}
async function logout(){try{await api('logout')}catch{/* clear local state even if server unavailable */}finally{clear()}}
function expired(){clear();error.value='会话已过期，请重新登录'}
onMounted(()=>window.addEventListener('gopay-session-expired',expired));onUnmounted(()=>window.removeEventListener('gopay-session-expired',expired))
</script>
<template>
<n-config-provider :theme-overrides="{common:{primaryColor:'#18A058',primaryColorHover:'#36AD6A',borderRadius:'6px'}}">
<Cashier v-if="cashierToken" :token="cashierToken"/>
<div v-else-if="!identity" class="login"><n-card class="login-card" title="GoPay · 管理员登录"><p>全新分布式支付中台</p><n-alert v-if="error" type="error">{{error}}</n-alert><n-form label-placement="top" @submit.prevent="login"><n-form-item label="账号"><n-input v-model:value="username" placeholder="管理员账号"/></n-form-item><n-form-item label="密码"><n-input v-model:value="password" type="password" placeholder="密码" @keyup.enter="login"/></n-form-item><n-button type="primary" block :loading="busy" @click="login">登录</n-button></n-form><p class="muted">首次安装通过服务端 CLI 创建管理员。</p></n-card></div>
<n-layout v-else has-sider style="min-height:100vh">
<n-layout-sider bordered :width="224" style="background:#142B27">
 <div class="brand">GoPay <n-tag size="small" type="success">开发</n-tag></div>
 <n-menu v-model:value="active" :options="menus" :theme-overrides="{itemTextColor:'#dce8e1',itemTextColorActive:'#18a058',itemTextColorHover:'#ffffff',arrowColor:'#dce8e1'}"/>
</n-layout-sider>
<n-layout><n-layout-header bordered class="header"><span>平台管理 / {{active==='dashboard'?'运营概览':active==='reconciliation-cases'?'差异案件':active==='ledger-adjustments'?'Ledger 调账与冲正':pages[active]?.title}}</span><n-space align="center"><n-text>{{identity.username}}</n-text><n-button size="small" @click="logout">退出登录</n-button></n-space></n-layout-header>
<n-layout-content class="content">
<n-alert type="warning" title="开发环境">管理配置使用真实数据库；支付、退款、转账尚未开放。禁止生产使用。</n-alert>
<n-card v-if="active==='dashboard'" title="运营概览" style="margin-top:16px"><n-grid :cols="4" :x-gap="16"><n-grid-item v-for="name in ['今日金额','支付订单','成功率','商户数量']" :key="name"><n-card><n-statistic :label="name" value="—"/></n-card></n-grid-item></n-grid><p class="muted">交易统计尚未接入，不展示模拟金额。</p></n-card>
<ReconciliationCases v-else-if="active==='reconciliation-cases'&&has(identity,'ledger:reconcile:read')" :identity="identity"/>
<LedgerAdjustments v-else-if="active==='ledger-adjustments'&&has(identity,'ledger:adjustment:read')" :identity="identity"/>
<AdminPage v-else-if="pages[active]&&has(identity,pages[active].permission)" :key="active" :page-key="active" :identity="identity"/>
</n-layout-content></n-layout></n-layout>
</n-config-provider>
</template>
<style>body{margin:0;font-family:system-ui,sans-serif;background:#f4f7f5}.brand{color:white;padding:22px;font-size:20px;font-weight:700}.header{padding:14px 24px;display:flex;align-items:center;justify-content:space-between}.content{padding:20px;background:#f4f7f5;min-height:90vh}.login{display:grid;place-items:center;min-height:100vh;background:#eaf7ef}.login-card{max-width:420px;width:calc(100% - 32px)}.muted{color:#71817a}</style>
