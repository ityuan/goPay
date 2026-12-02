export type Identity={id:number;username:string;root:boolean;permissions:string[]}
let token=''
export function setToken(t:string){token=t}
export class APIError extends Error{constructor(public status:number,message:string){super(message)}}
export async function api<T>(action:string,body:unknown={}):Promise<T>{
 const headers:Record<string,string>={'Content-Type':'application/json'}
 if(token)headers.Authorization='Bearer '+token
 const res=await fetch('/admin/v1/'+encodeURIComponent(action),{method:'POST',headers,body:JSON.stringify(body),cache:'no-store',credentials:'omit'})
 const data=await res.json()
 if(!res.ok){if(res.status===401&&action!=='login'){token='';window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,data.message??'请求失败')}
 return data.data as T
}
export const has=(i:Identity,p:string,root=false)=>i.root||(!root&&i.permissions.includes(p))
