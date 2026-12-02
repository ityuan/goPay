<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { NForm,NFormItem,NInputNumber,NSwitch,NButton,NSpace,NDivider,NInput,NAlert,NText } from 'naive-ui'
const props=defineProps<{merchant:boolean}>()
type Form={daily:boolean;max:number|null;single:boolean;min:number|null;singleMax:number|null;periods:{start:string;end:string}[];inside:boolean;insideMinutes:number|null;insideCount:number|null;outside:boolean;outsideMinutes:number|null;outsideCount:number|null}
const form=reactive<Form>({daily:true,max:props.merchant?30000:100000,single:true,min:props.merchant?10:1,singleMax:props.merchant?2000:5000,periods:[{start:'09:00',end:'12:00'},{start:'14:00',end:'23:00'}],inside:true,insideMinutes:1,insideCount:props.merchant?10:60,outside:true,outsideMinutes:5,outsideCount:props.merchant?2:10})
const preview=ref('')
const minute=(s:string)=>/^([01]\d|2[0-3]):[0-5]\d$/.test(s)?Number(s.slice(0,2))*60+Number(s.slice(3)):-1
const cents=(n:number|null):n is number=>n!==null&&Number.isFinite(n)&&n>0&&Number.isSafeInteger(Math.round(n*100))&&Math.abs(n*100-Math.round(n*100))<1e-6
const rate=(n:number|null):n is number=>n!==null&&Number.isSafeInteger(n)&&n>0
const error=computed(()=>{
 if(form.daily&&!cents(form.max))return '每日金额上限必须为正数，最多两位小数'
 if(form.single&&(!cents(form.min)||!cents(form.singleMax)||form.min>form.singleMax))return '单笔金额区间无效'
 const segments:number[][]=[]
 for(const p of form.periods){const a=minute(p.start),b=minute(p.end);if(a<0||b<0||a===b)return '时段必须为有效 HH:mm 且起止不同';if(a<b)segments.push([a,b]);else {segments.push([a,1440]);if(b>0)segments.push([0,b])}}
 segments.sort((a,b)=>a[0]-b[0]);if(segments.some((s,i)=>i>0&&s[0]<segments[i-1][1]))return '交易时段不可重叠'
 if(form.inside&&(!rate(form.insideMinutes)||form.insideMinutes>1440||!rate(form.insideCount)))return '时段内限频无效'
 if(form.outside&&(!rate(form.outsideMinutes)||form.outsideMinutes>1440||!rate(form.outsideCount)))return '时段外限频无效'
 return ''
})
function makePreview(){if(error.value)return;preview.value=JSON.stringify({daily_limit:{enabled:form.daily,max_amount:form.daily?Math.round((form.max??0)*100):0},single_limit:{enabled:form.single,min_amount:form.single?Math.round((form.min??0)*100):0,max_amount:form.single?Math.round((form.singleMax??0)*100):0},trade_periods:form.periods,frequency:{inside:{enabled:form.inside,window_minutes:form.insideMinutes??0,max_orders:form.insideCount??0},outside:{enabled:form.outside,window_minutes:form.outsideMinutes??0,max_orders:form.outsideCount??0}}},null,2)}
</script>
<template>
<n-alert v-if="merchant" type="info">仅控制当前商户与当前通道，平台限制始终同时生效。</n-alert>
<n-form label-placement="top" style="max-width:850px">
<n-divider title-placement="left">日限额</n-divider>
<n-form-item label="启用日限额"><n-switch v-model:value="form.daily"/></n-form-item>
<n-form-item v-if="form.daily" label="每日准入金额上限（元）"><n-input-number v-model:value="form.max" :min="0" :precision="2" style="width:100%"/></n-form-item>
<n-alert type="warning">成功金额与在途预占共同占用日额度；明确失败或关单才释放，未知跨日保留，退款不返还成功额度。</n-alert>
<n-divider title-placement="left">单笔限额</n-divider>
<n-form-item label="启用单笔限额"><n-switch v-model:value="form.single"/></n-form-item>
<n-space v-if="form.single"><n-form-item label="最小金额（含，元）"><n-input-number v-model:value="form.min" :min="0" :precision="2"/></n-form-item><n-form-item label="最大金额（含，元）"><n-input-number v-model:value="form.singleMax" :min="0" :precision="2"/></n-form-item></n-space>
<n-divider title-placement="left">每日交易时段</n-divider>
<n-space v-for="(p,i) in form.periods" :key="i" style="margin-bottom:8px"><n-input v-model:value="p.start" placeholder="HH:mm"/><n-text>至</n-text><n-input v-model:value="p.end" placeholder="HH:mm"/><n-button quaternary type="error" @click="form.periods.splice(i,1)">移除</n-button></n-space>
<n-button dashed @click="form.periods.push({start:'00:00',end:'01:00'})">添加时段</n-button><p>空列表表示全天；开始晚于结束表示跨午夜；结束不包含，禁止重叠。</p>
<n-divider title-placement="left">下单频率</n-divider>
<n-form-item label="交易时段限频"><n-switch v-model:value="form.inside"/></n-form-item><n-space v-if="form.inside"><n-input-number v-model:value="form.insideMinutes" :min="1" :max="1440"/><n-text>分钟最多</n-text><n-input-number v-model:value="form.insideCount" :min="1"/><n-text>单</n-text></n-space>
<n-form-item label="非交易时段限频"><n-switch v-model:value="form.outside"/></n-form-item><n-space v-if="form.outside"><n-input-number v-model:value="form.outsideMinutes" :min="1" :max="1440"/><n-text>分钟最多</n-text><n-input-number v-model:value="form.outsideCount" :min="1"/><n-text>单</n-text></n-space>
<p>时段外仍可交易；共用滚动窗口历史，修改、启停、失败、退款均不清零。</p>
<n-alert v-if="error" type="error">{{error}}</n-alert>
<n-button type="primary" :disabled="!!error" @click="makePreview">校验并预览 JSON</n-button>
<pre v-if="preview" style="white-space:pre-wrap">{{preview}}</pre>
</n-form>
</template>
