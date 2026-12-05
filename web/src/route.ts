export type Area='admin'|'merchant'|'cashier'
export type Route={area:Area;page:string;token:string}
export function parseLocation(path:string,hash:string):Route {
 const parts=hash.replace(/^#\/?/,'').split('/')
 const named=['admin','merchant','cashier'].includes(parts[0])
 const pathArea=path.split('/')[1]
 const area:Area=named?parts[0] as Area:pathArea==='merchant'||pathArea==='cashier'?pathArea:'admin'
 const page=(named?parts[1]||'':parts[0]||'').split('?')[0]
 if(area==='cashier')return {area,page:'payment',token:/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(page)&&page.length<=1024?page:''}
 return {area,page:/^[a-z0-9-]+$/.test(page)?page:area==='admin'?'dashboard':'overview',token:''}
}
export function pageHash(area:Exclude<Area,'cashier'>,page:string){return '#/'+area+'/'+page}
