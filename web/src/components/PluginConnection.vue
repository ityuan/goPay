<script setup lang="ts">
import {onMounted,ref} from 'vue'
import {NAlert,NButton,NForm,NFormItem,NInput,NSelect} from 'naive-ui'
import {api} from '../api'
import type {Row} from '../shared/operations'
const props=defineProps<{pluginCode:string}>()
const choices=ref<{label:string;value:number}[]>([]),channel=ref<number|null>(null),pay=ref(''),busy=ref(false),error=ref(''),result=ref<Row|null>(null)
onMounted(async()=>{try{choices.value=(await api<Row[]>('channel.list')).filter(r=>r.plugin_code===props.pluginCode).map(r=>({label:r.name+' (#'+r.id+')',value:r.id}))}catch(e){error.value=(e as Error).message}})
async function run(){if(busy.value||!channel.value||!pay.value.trim())return;busy.value=true;error.value='';result.value=null;try{result.value=await api<Row>('channel.connection-test',{channel_id:channel.value,pay_no:pay.value.trim()})}catch(e){error.value=(e as Error).message}finally{busy.value=false}}
</script>
<template><section class="detail-summary"><h3>插件连接测试</h3><n-alert type="info">使用已有派发支付单的同版本配置快照进行真实签名查单。无交易快照或版本变化时不能测试；不新建交易、不修改订单、不验证当前未快照的密钥。</n-alert><n-form label-placement="top"><n-form-item label="已保存通道"><n-select v-model:value="channel" :options="choices" :disabled="busy"/></n-form-item><n-form-item label="已有支付单号"><n-input v-model:value="pay" :disabled="busy"/></n-form-item></n-form><n-button type="primary" :loading="busy" :disabled="!channel||!pay" @click="run">执行只读连接测试</n-button><n-alert v-if="error" type="error">{{error}}</n-alert><n-alert v-if="result" :type="result.outcome==='VERIFIED_RESPONSE'?'success':'warning'">{{result.outcome}} · {{result.duration_ms??'—'}} ms · 上游状态 {{result.provider_status??'未确认'}}</n-alert></section></template>
