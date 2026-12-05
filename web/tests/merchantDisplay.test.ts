import test from 'node:test'
import assert from 'node:assert/strict'
import {merchantDisplayRecord,merchantLabel,merchantWriteRecord} from '../src/shared/merchantDisplay.ts'
import {adminViews,merchantViews} from '../src/shared/operations.ts'
test('merchant names replace both ID formats in display records without changing source identifiers',()=>{
 const row={MerchantID:7,merchant_name:'演示商户',Amount:'9007199254740993'}
 assert.deepEqual(merchantDisplayRecord(row),{merchant_name:'演示商户',Amount:'9007199254740993'})
 assert.equal(row.MerchantID,7)
 assert.equal(merchantLabel({merchant_id:0}),'平台')
 assert.equal(merchantLabel({merchant_id:7}),'商户名称暂不可用')
 assert.equal(merchantLabel({merchant_id:0,merchant_name:'平台汇总'}),'平台汇总')
})
test('admin merchant ID-backed columns show merchant labels; merchant views stay scoped',()=>{
 for(const view of Object.values(adminViews))for(const column of view.columns)if(['merchant_id','MerchantID'].includes(column.key))assert.equal(column.label,'商户名')
 for(const view of Object.values(merchantViews))assert.ok(!view.filters?.some(f=>f.key==='merchant_id'))
})

test('display metadata is stripped from mutation requests while IDs and versions survive',()=>{
 assert.deepEqual(merchantWriteRecord({merchant_id:7,merchant_name:'演示商户',version:2,status:0}),{merchant_id:7,version:2,status:0})
})
