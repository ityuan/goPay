import { readSession, writeSession } from './session'
export type Identity={id:number;username:string;root:boolean;permissions:string[]}
let token=readSession('admin')
export function setToken(t:string,persist=true){token=t;if(persist)writeSession('admin',t)}
export function hasToken(){return !!token}
export class APIError extends Error{constructor(public status:number,message:string){super(message)}}
export async function api<T>(action:string,body:unknown={}):Promise<T>{
 const headers:Record<string,string>={'Content-Type':'application/json'}
 if(token)headers.Authorization='Bearer '+token
 const res=await fetch('/admin/v1/'+encodeURIComponent(action),{method:'POST',headers,body:JSON.stringify(body),cache:'no-store',credentials:'omit'})
 const data=await res.json()
 if(!res.ok){if(res.status===401&&action!=='login'){setToken('');window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,data.message??'请求失败')}
 return data.data as T
}
export const has=(i:Identity,p:string,root=false)=>i.root||(!root&&i.permissions.includes(p))

export async function uploadEvidence(caseNo:string,version:number,file:File):Promise<unknown>{
 const form=new FormData();form.append('case_no',caseNo);form.append('expected_version',String(version));form.append('file',file)
 const headers:Record<string,string>={};if(token)headers.Authorization='Bearer '+token
 const res=await fetch('/admin/v1/ledger.reconcile.case.upload',{method:'POST',headers,body:form,cache:'no-store',credentials:'omit'})
 const data=await res.json()
 if(!res.ok){if(res.status===401){setToken('');window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,data.message??'凭证上传失败')}
 return data.data
}
export async function downloadEvidence(caseNo:string,id:number,filename:string):Promise<void>{
 const headers:Record<string,string>={};if(token)headers.Authorization='Bearer '+token
 const query=new URLSearchParams({case_no:caseNo,id:String(id)})
 const res=await fetch('/admin/v1/ledger.reconcile.case.download?'+query.toString(),{method:'GET',headers,cache:'no-store',credentials:'omit'})
 if(!res.ok){const data=await res.json().catch(()=>({message:'凭证下载失败'}));if(res.status===401){setToken('');window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,data.message??'凭证下载失败')}
 const blob=await res.blob(),url=URL.createObjectURL(blob),a=document.createElement('a')
 a.href=url;a.download=filename;document.body.appendChild(a);a.click();a.remove();URL.revokeObjectURL(url)
}

export async function uploadCatalogFile(file:File){const form=new FormData();form.append('file',file);const res=await fetch('/admin/v1/file.upload',{method:'POST',headers:{Authorization:'Bearer '+token},body:form,credentials:'omit',cache:'no-store'});const data=await res.json();if(!res.ok){if(res.status===401){setToken('');window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,data.message??'文件上传未确认')}return data.data}
export async function downloadCatalogFile(id:string,filename:string){const res=await fetch('/admin/v1/file.download?'+new URLSearchParams({file_id:id}),{headers:{Authorization:'Bearer '+token},credentials:'omit',cache:'no-store'});if(!res.ok){if(res.status===401){setToken('');window.dispatchEvent(new Event('gopay-session-expired'))}throw new APIError(res.status,'文件下载失败（HTTP '+res.status+'）')}const blob=await res.blob(),url=URL.createObjectURL(blob),a=document.createElement('a');a.href=url;a.download=filename;document.body.appendChild(a);a.click();a.remove();URL.revokeObjectURL(url)}
