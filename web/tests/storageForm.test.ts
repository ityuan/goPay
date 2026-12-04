import test from 'node:test'
import assert from 'node:assert/strict'
import {buildStorageRequest,storageLocationChanged,type Settings,type View} from '../src/components/storageForm.ts'
function fixture():View{
 const primary={endpoint:'http://127.0.0.1:9000',bucket:'gopay-primary',region:'us-east-1',access_key:'',secret_key:'',encryption:'AES256',kms_key_id:''}
 const backup={...primary,bucket:'gopay-backup'}
 return {settings:{enabled:false,primary,backup,inherit_credentials:true,retention_days:2555,monitor_interval_seconds:300},revision:7,primary_access_configured:true,primary_secret_configured:true,backup_access_configured:false,backup_secret_configured:false}
}
const copy=(s:Settings):Settings=>JSON.parse(JSON.stringify(s)) as Settings
test('direct save sends no existing credentials and retains hidden concurrency token',()=>{
 const view=fixture(),draft=copy(view.settings)
 draft.enabled=true
 const out=buildStorageRequest(view,draft,false)
 assert.equal(out.revision,7)
 assert.equal(out.settings.primary.secret_key,'')
 assert.equal(out.settings.enabled,true)
 assert.equal(view.settings.enabled,false)
 assert.equal('version' in out,false)
})
test('inheritance does not accidentally overwrite backup credentials',()=>{
 const view=fixture(),draft=copy(view.settings)
 draft.backup.secret_key='draft-only-secret'
 const out=buildStorageRequest(view,draft,false)
 assert.equal(out.settings.backup.secret_key,'')
 assert.equal(draft.backup.secret_key,'draft-only-secret')
 draft.inherit_credentials=false
 assert.equal(buildStorageRequest(view,draft,false).settings.backup.secret_key,'draft-only-secret')
})
test('policy bounds and topology change detection',()=>{
 const view=fixture(),draft=copy(view.settings)
 draft.retention_days=364
 assert.throws(()=>buildStorageRequest(view,draft,false))
 draft.retention_days=2555;draft.monitor_interval_seconds=29
 assert.throws(()=>buildStorageRequest(view,draft,false))
 draft.monitor_interval_seconds=300;draft.backup.bucket=draft.primary.bucket
 assert.throws(()=>buildStorageRequest(view,draft,false))
 draft.backup.bucket='new-backup'
 assert.equal(storageLocationChanged(view.settings,draft),true)
 assert.equal(buildStorageRequest(view,draft,true).confirm_location_change,true)
})
