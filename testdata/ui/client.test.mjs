import assert from 'node:assert/strict'
import test from 'node:test'
import { resources } from './client.mjs'

test('sorts the collection without changing availability', () => {
  const first = { id: 'resource-001', available: true }
  const second = { id: 'resource-002', available: false }
  const input = [second, first]
  assert.deepEqual(resources({ resources: input }), [
    { id: 'resource-001', available: true },
    { id: 'resource-002', available: false },
  ])
  assert.equal(input[0], second)
})

test('refuses missing values and ill-typed flags', () => {
  for (const payload of [
    {}, null, { resources: {} }, { resources: [null] },
    { resources: [{ available: true }] },
    { resources: [{ id: 'a' }] },
    { resources: [{ id: 'a', available: 'false' }] },
  ]) assert.throws(() => resources(payload), TypeError)
})
