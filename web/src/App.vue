<script setup lang="ts">
import { ref } from 'vue'
import { NConfigProvider,NLayout,NLayoutSider,NLayoutHeader,NLayoutContent,NMenu,NCard,NAlert,NGrid,NGridItem,NStatistic,NTabs,NTabPane,NTag } from 'naive-ui'
import TradeLimitForm from './components/TradeLimitForm.vue'
const active=ref('dashboard')
const options=[{label:'工作台',key:'dashboard'},{label:'支付中心',key:'payment',children:[{label:'平台通道交易限制',key:'platform'}]},{label:'商户管理',key:'merchant',children:[{label:'商户通道交易限制',key:'merchant-limit'}]}]
</script>
<template>
<n-config-provider :theme-overrides="{common:{primaryColor:'#18A058',primaryColorHover:'#36AD6A',borderRadius:'6px'}}">
<n-layout has-sider style="min-height:100vh">
<n-layout-sider bordered :width="224" style="background:#142B27">
<div class="brand">GoPay <n-tag size="small" type="success">开发</n-tag></div>
<n-menu v-model:value="active" :options="options" :theme-overrides="{itemTextColor:'#dce8e1',itemTextColorActive:'#18a058',itemTextColorHover:'#ffffff'}"/>
</n-layout-sider>
<n-layout><n-layout-header bordered class="header">平台管理 · GoPay</n-layout-header>
<n-layout-content class="content">
<n-alert type="warning" title="开发原型">当前仅本地表单演示，未连接管理 API，不保存真实配置。</n-alert>
<n-card v-if="active==='dashboard'" title="运营概览" class="panel"><n-grid :cols="4" :x-gap="16"><n-grid-item v-for="name in ['今日金额','支付订单','成功率','商户数量']" :key="name"><n-card><n-statistic :label="name" value="—"/></n-card></n-grid-item></n-grid></n-card>
<n-card v-else :title="active==='platform'?'平台通道交易限制':'商户通道交易限制'" class="panel">
<TradeLimitForm :key="active" :merchant="active==='merchant-limit'"/>
</n-card>
</n-layout-content></n-layout></n-layout>
</n-config-provider>
</template>
<style>body{margin:0;font-family:system-ui,sans-serif;background:#f4f7f5}.brand{color:white;padding:22px;font-size:20px;font-weight:700}.header{padding:18px 24px}.content{padding:20px;background:#f4f7f5;min-height:90vh}.panel{margin-top:16px}</style>
