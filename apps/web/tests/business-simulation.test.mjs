import assert from 'node:assert/strict'
import { test } from 'node:test'
import { projectBusiness } from '../lib/businessSimulation.ts'
test('module projections use their own units and divide by selected days', () => {
  assert.deepEqual(projectBusiness('rental.basic', 30, '12', '50.000', '2'), { total:1200000, daily:40000, balance:0 })
  assert.deepEqual(projectBusiness('inventory.basic', 7, '10', '25000', '12'), { total:300000, daily:42857, balance:-2 })
  assert.deepEqual(projectBusiness('finance.basic', 30, '10', '12001', '25'), { total:30003, daily:1000, balance:90007 })
})
test('projection rejects bad periods, impossible percentages, invalid money and unsafe totals', () => {
  assert.equal(projectBusiness('rental.basic', 5, '1','100','1'),null)
  assert.equal(projectBusiness('finance.basic', 7, '1','100','101'),null)
  assert.equal(projectBusiness('inventory.basic', 7, '-1','100','1'),null)
  assert.equal(projectBusiness('finance.basic', 7, '1','1.25','25'),null)
  assert.equal(projectBusiness('rental.basic', 90, '99999','9999999999','90'),null)
})
