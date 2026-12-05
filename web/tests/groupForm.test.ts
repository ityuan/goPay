import assert from 'node:assert/strict'
import test from 'node:test'
import { validateGroup, type GroupDraft } from '../src/components/groupForm.ts'

const channels = [{ id: 1, method_id: 1 }, { id: 2, method_id: 2 }]
const draft: GroupDraft = {
  name: '演示分组', method_id: 1, strategy: 'WEIGHTED_RANDOM', status: 0,
  members: [{ channel_id: 1, weight: 1, sort_order: 1 }], fixed_channel_id: null
}

test('group requires a member even when disabled', () => {
  for (const status of [0, 1]) {
    assert.throws(() => validateGroup({ ...draft, status, members: [] }, channels), /至少添加一个通道/)
  }
})
test('group accepts each supported routing strategy with valid members', () => {
  for (const strategy of ['FIXED', 'ROUND_ROBIN', 'WEIGHTED_RANDOM'])
    assert.doesNotThrow(() => validateGroup({ ...draft, strategy, fixed_channel_id: 1 }, channels))
})
test('group rejects missing, duplicate and mismatched channel members', () => {
  for (const channel_id of [null, 2, 99])
    assert.throws(() => validateGroup({ ...draft, members: [{ ...draft.members[0], channel_id }] }, channels), /当前支付方式/)
  assert.throws(() => validateGroup({ ...draft, members: [draft.members[0], draft.members[0]] }, channels), /不能重复/)
})
test('group validates member weights, sorting and fixed route membership', () => {
  for (const weight of [null, 0, 1000001, 1.5])
    assert.throws(() => validateGroup({ ...draft, members: [{ ...draft.members[0], weight }] }, channels), /权重/)
  assert.throws(() => validateGroup({ ...draft, members: [{ ...draft.members[0], sort_order: null }] }, channels), /排序/)
  assert.throws(() => validateGroup({ ...draft, strategy: 'FIXED' }, channels), /固定通道/)
})
test('group validates required fields and member count', () => {
  assert.throws(() => validateGroup({ ...draft, name: ' ' }, channels), /名称/)
  assert.throws(() => validateGroup({ ...draft, method_id: null }, channels), /支付方式/)
  assert.throws(() => validateGroup({ ...draft, strategy: 'unknown' }, channels), /路由策略/)
  assert.throws(() => validateGroup({ ...draft, members: Array(101).fill(draft.members[0]) }, channels), /100/)
})
