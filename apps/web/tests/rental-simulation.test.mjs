import assert from 'node:assert/strict'
import { test } from 'node:test'
import { calculateTrial, sampleInputs } from '../lib/rentalSimulation.ts'

test('exchange price difference is charged or credited to deposit', () => {
  assert.equal(calculateTrial('exchange', sampleInputs).credit, 5000)
  assert.equal(calculateTrial('exchange', { ...sampleInputs, replacement: '25000' }).charge, 5000)
  assert.equal(calculateTrial('exchange', { ...sampleInputs, replacement: '20000' }).credit, 0)
  const partial = calculateTrial('exchange', { ...sampleInputs, original: '150000', replacement: '100000', paid: '120000' })
  assert.equal(partial.reduction, 30000)
  assert.equal(partial.credit, 20000)
  for (const original of ['-1', '10,50', '', '99999999999']) {
    assert.equal(calculateTrial('exchange', { ...sampleInputs, original }), null)
  }
})

test('late fees count item-days and assessed damage is charged once', () => {
  assert.deepEqual(calculateTrial('return', { ...sampleInputs, items: '2', lateDays: '3', damage: '12.500' }),
    { charge: 72500, credit: 0, late: 60000, damage: 12500 })
  assert.equal(calculateTrial('return', { ...sampleInputs, lateDays: '0' }).charge, 0)
  assert.equal(calculateTrial('return', { ...sampleInputs, items: '0' }), null)
  assert.equal(calculateTrial('return', { ...sampleInputs, lateDays: '-1' }), null)
  assert.equal(calculateTrial('return', { ...sampleInputs, items: '999', lateDays: '999', dailyFee: '9999999999' }), null)
})
