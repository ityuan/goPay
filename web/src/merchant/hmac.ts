const encoder=new TextEncoder()
const hex=(data:ArrayBuffer|Uint8Array)=>Array.from(data instanceof Uint8Array?data:new Uint8Array(data),n=>n.toString(16).padStart(2,'0')).join('')
const encode=(s:string)=>encodeURIComponent(s).replace(/[!'()*]/g,c=>'%'+c.charCodeAt(0).toString(16).toUpperCase())
export function canonicalQuery(values:Record<string,unknown>){return Object.keys(values).sort().map(k=>encode(k)+'='+encode(String(values[k]))).join('&')}
export async function signingMaterial(method:string,path:string,query:string,timestamp:string,nonce:string,body:string,idempotencyKey:string,key:CryptoKey){const hash=hex(await crypto.subtle.digest('SHA-256',encoder.encode(body)));const canonical=[method.toUpperCase(),path,query,timestamp,nonce,hash,idempotencyKey].join('\n');const signature=hex(await crypto.subtle.sign('HMAC',key,encoder.encode(canonical)));return {canonical,signature}}
export async function importSigningKey(secret:string){if(!['localhost','127.0.0.1','[::1]'].includes(location.hostname)||!window.isSecureContext||!crypto.subtle)throw Error('商户开发联调只允许 localhost 安全环境');return crypto.subtle.importKey('raw',encoder.encode(secret),{name:'HMAC',hash:'SHA-256'},false,['sign'])}
const allowed=new Set(['/open/v1/dashboard','/open/v1/payment-orders','/open/v1/payment-order','/open/v1/overview','/open/v1/orders','/open/v1/payments','/open/v1/refunds','/open/v1/notifications','/open/v1/balance','/open/v1/journals','/open/v1/payouts'])
export async function signedRead(apiKey:string,key:CryptoKey,path:string,values:Record<string,unknown>){if((!allowed.has(path)&&!/^\/open\/v1\/(payments|refunds)\/[A-Za-z0-9_-]{1,128}$/.test(path))||Object.hasOwn(values,'merchant_id'))throw Error('不允许的商户查询');const query=canonicalQuery(values),timestamp=String(Math.floor(Date.now()/1000)),nonce=hex(crypto.getRandomValues(new Uint8Array(24)));const {signature}=await signingMaterial('GET',path,query,timestamp,nonce,'','',key);const res=await fetch(path+(query?'?'+query:''),{method:'GET',cache:'no-store',credentials:'omit',redirect:'error',headers:{'X-Api-Key':apiKey,'X-Timestamp':timestamp,'X-Nonce':nonce,'X-Signature':signature}});const data=await res.json().catch(()=>null);if(!res.ok||data?.code!==0)throw Error(data?.message??'商户接口请求失败（HTTP '+res.status+'）');return data.data}

export type RefundRequest={merchant_order_no:string;merchant_refund_no:string;amount:number;reason:string}
export async function signedRefund(apiKey:string,key:CryptoKey,payload:RefundRequest){
 if(!['localhost','127.0.0.1','[::1]'].includes(location.hostname)||!window.isSecureContext)throw Error('退款联调仅限 localhost 安全环境')
 const path='/open/v1/refunds',body=JSON.stringify({merchant_order_no:payload.merchant_order_no,merchant_refund_no:payload.merchant_refund_no,amount:payload.amount,reason:payload.reason})
 // A stable key derived from the caller's refund number survives page reload.
 // The server binds this key and body hash to the authenticated merchant.
 const idempotencyKey='rf_'+hex(await crypto.subtle.digest('SHA-256',encoder.encode(payload.merchant_refund_no.toLowerCase())))
 const timestamp=String(Math.floor(Date.now()/1000)),nonce=hex(crypto.getRandomValues(new Uint8Array(24)))
 const {signature}=await signingMaterial('POST',path,'',timestamp,nonce,body,idempotencyKey,key)
 const res=await fetch(path,{method:'POST',body,cache:'no-store',credentials:'omit',redirect:'error',headers:{'Content-Type':'application/json','X-Api-Key':apiKey,'X-Timestamp':timestamp,'X-Nonce':nonce,'X-Signature':signature,'Idempotency-Key':idempotencyKey}})
 const data=await res.json().catch(()=>null);if(!res.ok||data?.code!==0)throw Error(data?.message??'退款请求结果未确认（HTTP '+res.status+'）')
 return data.data
}
