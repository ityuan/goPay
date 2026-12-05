import assert from 'node:assert/strict'
import test from 'node:test'
import { readSession, writeSession } from '../src/session.ts'

test('tab sessions survive reads, separate account areas and clear on logout', () => {
  const data = new Map<string, string>()
  Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, value: {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value),
    removeItem: (key: string) => data.delete(key)
  } })
  try {
    writeSession('admin', 'admin-token')
    writeSession('merchant', 'merchant-token')
    assert.equal(readSession('admin'), 'admin-token')
    assert.equal(readSession('merchant'), 'merchant-token')
    writeSession('admin', '')
    assert.equal(readSession('admin'), '')
    assert.equal(readSession('merchant'), 'merchant-token')
  } finally { Reflect.deleteProperty(globalThis, 'sessionStorage') }
})
test('unavailable browser storage does not break login', () => {
  Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, get() { throw Error('blocked') } })
  try {
    assert.equal(readSession('admin'), '')
    assert.doesNotThrow(() => writeSession('admin', 'token'))
    assert.doesNotThrow(() => writeSession('admin', ''))
  } finally { Reflect.deleteProperty(globalThis, 'sessionStorage') }
})
