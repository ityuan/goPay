import test from 'node:test'
import assert from 'node:assert/strict'
import {channelStatsQuery,channelStatsRecord} from '../src/shared/channelStats.ts'
import {adminViews} from '../src/shared/operations.ts'
test('channel statistics separate platform aggregates from merchant counters',()=>{
 assert.deepEqual(channelStatsQuery({channel_id:1}),{channel_id:1,platform_only:true})
 assert.deepEqual(channelStatsQuery({channel_id:1,merchant_id:7,platform_only:true}),{channel_id:1,merchant_id:7})
 assert.deepEqual(channelStatsQuery({}),{platform_only:true})
 for(const key of ['channel-stats','channel-pending'])assert.ok(adminViews[key].columns.some(c=>c.key==='merchant_name'))
})
test('statistics records show names and do not expose aggregate merchant zero',()=>{
 assert.deepEqual(channelStatsRecord({merchant_id:0,success_amount:3}),{merchant_name:'平台汇总',success_amount:3})
 assert.deepEqual(channelStatsRecord({merchant_id:7,merchant_name:'演示商户'}),{merchant_name:'演示商户'})
 assert.equal(channelStatsRecord({merchant_id:7}).merchant_name,'商户名称暂不可用')
})
