export type ConfigDraft = string | number | null | (number | null)[]
export type ConfigSpec = {kind:'text'|'number'|'intervals'|'boolean';label:string;help:string;unit?:string;min?:number;max?:number;maxlength?:number;placeholder?:string}
export const configSpecs:Record<string,ConfigSpec>={
 'site.name':{kind:'text',label:'平台名称',help:'显示在平台中的名称，最多 128 字节，中文约 42 个字。',maxlength:128,placeholder:'请输入平台名称'},
 'business.timezone':{kind:'text',label:'业务时区',help:'影响通道额度的业务日划分，当前仅供查看。'},
 'payment.callback_base':{kind:'text',label:'支付回调地址',help:'填写可公网访问的 HTTPS 基础地址，不包含用户名、密码、查询参数或片段。',maxlength:1800,placeholder:'https://pay.example.com'},
 'payment.expire_seconds':{kind:'number',label:'支付有效期',help:'新订单的默认有效期及上限。保存后对新订单生效，已创建订单的到期时间保持不变。',unit:'秒',min:60,max:86400},
 'transfer.enabled':{kind:'boolean',label:'转账开关',help:'当前仅供查看，不能在此页面启用转账。'},
 'security.session_minutes':{kind:'number',label:'登录会话有效期',help:'允许设置 5–1440 分钟。',unit:'分钟',min:5,max:1440},
 'notify.retry_seconds':{kind:'intervals',label:'通知重试间隔',help:'按重试顺序填写等待时长。可设置 1–12 项，每项为 1–86400 秒，且必须依次递增。',unit:'秒',min:1,max:86400}
}
export function initialConfigDraft(key:string,value:unknown):ConfigDraft{
 const kind=configSpecs[key]?.kind
 if(kind==='text')return typeof value==='string'?value:''
 if(kind==='number')return typeof value==='number'?value:null
 if(kind==='intervals')return Array.isArray(value)?value.map(v=>typeof v==='number'?v:null):[]
 return null
}
export function validateConfigDraft(key:string,value:ConfigDraft):unknown{
 const spec=configSpecs[key];if(!spec||spec.kind==='boolean'||key==='business.timezone')throw Error('此配置仅供查看')
 if(spec.kind==='text'){
  if(typeof value!=='string'||!value.trim()||new TextEncoder().encode(value).length>(spec.maxlength??128))throw Error(spec.label+'不能为空，且不能超过 '+(spec.maxlength??128)+' 字节')
  if(key==='payment.callback_base'){
   let url:URL;try{url=new URL(value)}catch{throw Error('请输入有效的 HTTPS 回调地址')}
   if(value!==value.trim()||/[\r\n]/.test(value)||url.protocol!=='https:'||!url.hostname||url.username||url.password||url.search||url.hash)throw Error('回调地址须为 HTTPS，且不含首尾空格、账号、密码、查询参数或片段')
  }
  return value
 }
 if(spec.kind==='number'){
  if(typeof value!=='number'||!Number.isInteger(value)||value<(spec.min??0)||value>(spec.max??Infinity))throw Error(spec.label+'须为 '+spec.min+'–'+spec.max+' '+spec.unit+'的整数')
  return value
 }
 if(!Array.isArray(value)||value.length<1||value.length>12)throw Error('请配置 1–12 项通知重试间隔')
 let previous=0
 for(let i=0;i<value.length;i++){
  const interval=value[i]
  if(typeof interval!=='number'||!Number.isInteger(interval)||interval<1||interval>86400)throw Error('第 '+(i+1)+' 项重试间隔须为 1–86400 秒的整数')
  if(interval<=previous)throw Error('通知重试间隔必须依次递增，请检查第 '+(i+1)+' 项')
  previous=interval
 }
 return [...value]
}
export function readableConfigValue(key:string,value:unknown):string{
 if(value===null||value===undefined||value==='')return '未配置'
 if(typeof value==='boolean')return value?'已开启':'已关闭'
 if(key==='business.timezone')return value==='Asia/Shanghai'?'北京时间（Asia/Shanghai）':value==='UTC'?'世界协调时（UTC）':String(value)
 if(key==='notify.retry_seconds'&&Array.isArray(value))return value.map((v,i)=>'第 '+(i+1)+' 次：'+v+' 秒').join(' → ')
 if(typeof value==='number'){
  const unit=configSpecs[key]?.unit
  if(unit==='秒'&&value>0&&value%60===0)return value+' 秒（'+value/60+' 分钟）'
  return String(value)+(unit?' '+unit:'')
 }
 if(Array.isArray(value))return value.map(v=>readableConfigValue('',v)).join('、')||'未配置'
 if(typeof value==='object')return Object.entries(value as Record<string,unknown>).map(([name,v])=>name+'：'+readableConfigValue('',v)).join('；')||'未配置'
 return String(value)
}
