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
test('finance-enabled forecasts distinguish earned revenue, receipts, stock consumption and costs', () => {
  const inputs = { periodCosts: '50.000', inventoryRevenue: '0' }
  const rental = projectBusiness('rental.basic', 7, '1', '10000', '3', inputs)
  assert.deepEqual(rental.profit, { revenue: 30000, inventoryCost: 0, otherCosts: 50000, costs: 50000, net: -20000 })
  const finance = projectBusiness('finance.basic', 7, '2', '25000', '20', inputs)
  assert.equal(finance.total, 10000)
  assert.equal(finance.profit.net, 0)
  const inventory = projectBusiness('inventory.basic', 7, '10', '9000', '6', { ...inputs, inventoryRevenue: '150.000' })
  assert.equal(inventory.profit.inventoryCost, 54000)
  assert.equal(inventory.profit.net, 46000)
  assert.equal(projectBusiness('finance.basic', 7, '0', '0', '0', { ...inputs, periodCosts: '' }), null)
  assert.equal(projectBusiness('inventory.basic', 7, '0', '9999999999', '900000', { ...inputs, periodCosts: '999999999999999' }), null)
})
