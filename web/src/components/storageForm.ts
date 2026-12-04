export type Target={endpoint:string;bucket:string;region:string;access_key:string;secret_key:string;encryption:string;kms_key_id:string}
export type Settings={enabled:boolean;primary:Target;backup:Target;inherit_credentials:boolean;retention_days:number|null;monitor_interval_seconds:number|null}
export type View={settings:Settings;revision:number;primary_access_configured:boolean;primary_secret_configured:boolean;backup_access_configured:boolean;backup_secret_configured:boolean}
export const targets=['primary','backup'] as const
export function storageLocationChanged(before:Settings,after:Settings){return targets.some(k=>before[k].endpoint!==after[k].endpoint||before[k].bucket!==after[k].bucket)}
export function buildStorageRequest(view:View,draft:Settings,confirmLocationChange:boolean){
 const settings=JSON.parse(JSON.stringify(draft)) as Settings
 if(settings.retention_days===null||!Number.isInteger(settings.retention_days)||settings.retention_days<365||settings.retention_days>36500)throw Error('文件保留期限须为 365–36500 天')
 if(settings.monitor_interval_seconds===null||!Number.isInteger(settings.monitor_interval_seconds)||settings.monitor_interval_seconds<30||settings.monitor_interval_seconds>3600)throw Error('监控周期须为 30–3600 秒')
 if(settings.primary.bucket===settings.backup.bucket)throw Error('主备 Bucket 必须不同')
 if(settings.inherit_credentials){settings.backup.access_key='';settings.backup.secret_key=''}
 return {settings,revision:view.revision,confirm_location_change:confirmLocationChange}
}
