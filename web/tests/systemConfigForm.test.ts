import test from 'node:test'
import assert from 'node:assert/strict'
import {initialConfigDraft,validateConfigDraft,readableConfigValue} from '../src/components/systemConfigForm.ts'
test('configuration text inputs and readable previews do not require JSON quotes',()=>{
 const url='https://frp.shufuda.com:15443'
 assert.equal(initialConfigDraft('site.name','GoPay'),'GoPay')
 assert.equal(initialConfigDraft('payment.callback_base',url),url)
 assert.equal(validateConfigDraft('payment.callback_base',url),url)
 assert.equal(readableConfigValue('payment.callback_base',url),url)
 assert.equal(readableConfigValue('transfer.enabled',false),'已关闭')
 assert.equal(readableConfigValue('business.timezone','Asia/Shanghai'),'北京时间（Asia/Shanghai）')
 assert.equal(readableConfigValue('payment.expire_seconds',300),'300 秒（5 分钟）')
 assert.equal(readableConfigValue('payment.callback_base',''),'未配置')
})
test('numeric configuration keeps numeric API values and server ranges',()=>{
 for(const value of [60,300,86400])assert.equal(validateConfigDraft('payment.expire_seconds',value),value)
 for(const value of [null,'300',59,86401,300.5])assert.throws(()=>validateConfigDraft('payment.expire_seconds',value))
 for(const value of [5,120,1440])assert.equal(validateConfigDraft('security.session_minutes',value),value)
 for(const value of [4,1441])assert.throws(()=>validateConfigDraft('security.session_minutes',value))
})
test('retry editors clone data and validate count, integer range and increasing order',()=>{
 const original=[10,30,60]
 const draft=initialConfigDraft('notify.retry_seconds',original) as number[]
 draft[1]=40
 assert.deepEqual(original,[10,30,60])
 const prepared=validateConfigDraft('notify.retry_seconds',draft)
 assert.deepEqual(prepared,[10,40,60]);assert.notEqual(prepared,draft)
 for(const value of [[],[null],[0],[86401],[1.5],[30,10],[10,10],Array.from({length:13},(_,i)=>i+1)])assert.throws(()=>validateConfigDraft('notify.retry_seconds',value))
 assert.match(readableConfigValue('notify.retry_seconds',[10,30]),/第 1 次：10 秒 → 第 2 次：30 秒/)
})
test('text validation matches the backend byte limits and HTTPS restrictions',()=>{
 assert.equal(validateConfigDraft('site.name','商'.repeat(42)),'商'.repeat(42))
 for(const value of ['', '   ','商'.repeat(43)])assert.throws(()=>validateConfigDraft('site.name',value))
 for(const value of ['http://example.com','https://user:pw@example.com','https://example.com?a=1','https://example.com#hash',' https://example.com','https://example.com\n','not-a-url'])assert.throws(()=>validateConfigDraft('payment.callback_base',value))
 assert.throws(()=>validateConfigDraft('transfer.enabled',1))
 assert.throws(()=>validateConfigDraft('business.timezone','UTC'))
})
