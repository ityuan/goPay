import {APIError} from '../api'
export type PortalIdentity={id:number;merchant_id:number;merchant_name?:string;username:string;role:'OWNER'|'READER';status:number;scopes:string[]}
export async function portal<T>(action:string,body:Record<string,unknown>={},token=''):Promise<T>{
 const headers:Record<string,string>={'Content-Type':'application/json'};if(token)headers.Authorization='Bearer '+token
 const res=await fetch('/portal/v1/'+encodeURIComponent(action),{method:'POST',headers,body:JSON.stringify(body),cache:'no-store',credentials:'omit',redirect:'error'})
 const data=await res.json().catch(()=>null);if(!res.ok||data?.code!==0)throw new APIError(res.status,data?.message??'商户账号接口失败');return data.data as T
}
export function portalRead(token:string,path:string,body:Record<string,unknown>){
 if(path.startsWith('/open/v1/payments/'))return portal('payment-detail',{order_no:decodeURIComponent(path.slice('/open/v1/payments/'.length))},token)
 if(path.startsWith('/open/v1/refunds/'))return portal('refund-detail',{merchant_refund_no:decodeURIComponent(path.slice('/open/v1/refunds/'.length))},token)
 if(!/^\/open\/v1\/[a-z-]+$/.test(path))throw Error('不支持的查询')
 return portal(path.slice('/open/v1/'.length),body,token)
}
