import test from 'node:test'
import assert from 'node:assert/strict'
import {statusLabel,statusType,isStatusField} from '../src/shared/operations.ts'
import {adminViews} from '../src/shared/operations.ts'
test('quota list, filters and detail use readable labels and preserve enum values',()=>{
 const states=adminViews['quota-reservations'].filters?.find(f=>f.key==='state')?.options
 assert.deepEqual(states,['RESERVED','CONFIRMED','RELEASED'])
 assert.deepEqual(states?.map(s=>statusLabel(s,'quota')),['已预占','已确认占用','已释放'])
 assert.equal(statusType('CONFIRMED'),'success')
 assert.equal(statusType('RESERVED'),'warning')
 assert.equal(statusType('RELEASED'),'default')
})
test('detail state fields are recognized without changing HTTP status codes',()=>{
 for(const key of ['status','state','State','Status','provider_state','provider_status','verification_status','scan_status','case_state','outcome','decision','from_state','to_state','from_status','resulting_state'])assert.equal(isStatusField(key),true,key)
 for(const key of ['http_status','last_http_status','http_code','status_code','state_version','amount'])assert.equal(isStatusField(key),false,key)
 assert.equal(statusLabel('PENDING','notify'),'待投递')
 assert.equal(statusLabel('PENDING','verification'),'验证中')
 assert.equal(statusLabel('REFUND','transfer-provider'),'已退回')
 assert.equal(statusLabel(1),'启用');assert.equal(statusLabel(0),'停用')
 assert.equal(statusLabel(null),'—');assert.equal(statusLabel('FUTURE_STATE'),'未知状态（FUTURE_STATE）')
})
test('known transfer, reconciliation, accounting and operational states have Chinese labels',()=>{
 for(const code of ['CONFIRMED','RELEASED','REVERSED','DRAFT','PENDING_APPROVAL','APPROVED','REJECTED','CANCELLED','OPEN','INVESTIGATING','ESCALATED','REVIEWED','RESOLVED','REOPENED','REQUESTED','REVIEWED_WAITING_EXECUTOR','EXECUTING','WAIT_USER_CONFIRM','QUEUED','RUNNING','RETRY','REVIEW_REQUIRED','BELOW_MINIMUM','ACTIVE','REVOKED','UNVERIFIED','VERIFIED','CLEAN','INFECTED','ERROR','SENDING','DELIVERED','DEAD','READY','DISABLED','UNAVAILABLE','NO_TERMINAL_FACT','UNCONFIRMED','TRADE_SUCCESS','WAIT_BUYER_PAY']){
  assert.match(statusLabel(code),/[\u4e00-\u9fff]/,code)
  assert.ok(!statusLabel(code).includes('未知状态'),code)
 }
})
