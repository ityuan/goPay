<script setup lang="ts">
import {onMounted,ref} from 'vue'
import {NAlert,NButton,NDataTable,NTag,type DataTableColumns} from 'naive-ui'
import {api} from '../api'
type Item={name:string;status:string;duration_ms:number}
const rows=ref<Item[]>([]),at=ref(''),busy=ref(false),error=ref('')
const columns:DataTableColumns<Item>=[{title:'服务',key:'name'},{title:'状态',key:'status'},{title:'耗时(ms)',key:'duration_ms'}]
async function load(){if(busy.value)return;busy.value=true;error.value='';rows.value=[];try{const r=await api<{items:Item[];checked_at:string}>('health.overview');rows.value=r.items;at.value=r.checked_at}catch(e){error.value=(e as Error).message}finally{busy.value=false}}
onMounted(load)
</script>
<template><section class="surface-card"><n-alert type="info">仅探测管理 API 与五个 RPC 的数据库就绪情况；未探测 Worker 心跳、支付上游、Redis、对象存储、银行或公网入口，不等于生产可用。</n-alert><n-alert v-if="error" type="error">{{error}}</n-alert><div class="section-head"><p>检查时间 {{at||'—'}}</p><n-button :loading="busy" @click="load">立即检查</n-button></div><n-tag v-if="rows.length" :type="rows.every(r=>r.status==='READY')?'success':'error'">{{rows.filter(r=>r.status==='READY').length}} / {{rows.length}} 就绪</n-tag><n-data-table :columns="columns" :data="rows" :loading="busy" size="small"/></section></template>
