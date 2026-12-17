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
  const inputs = { periodCosts: '50.000', variableCosts: '0', inventoryRevenue: '0' }
  const rental = projectBusiness('rental.basic', 7, '1', '10000', '3', inputs)
  assert.deepEqual(rental.profit, { revenue: 30000, inventoryCost: 0, fixed: 50000, variable: 0, costs: 50000, net: -20000, target: 50000n })
  const finance = projectBusiness('finance.basic', 7, '2', '25000', '20', inputs)
  assert.equal(finance.total, 10000)
  assert.equal(finance.profit.net, 0)
  const inventory = projectBusiness('inventory.basic', 7, '10', '9000', '6', { ...inputs, inventoryRevenue: '150.000' })
  assert.equal(inventory.profit.inventoryCost, 54000)
  assert.equal(inventory.profit.net, 46000)
  assert.equal(projectBusiness('finance.basic', 7, '0', '0', '0', { ...inputs, periodCosts: '' }), null)
  assert.equal(projectBusiness('inventory.basic', 7, '0', '9999999999', '900000', { ...inputs, periodCosts: '999999999999999' }), null)
})
test('break-even includes stock once, rounds up and requires a positive contribution', () => {
  const estimate = (variableCosts, periodCosts = '25000') =>
    projectBusiness('rental.basic', 7, '2', '50000', '1', { periodCosts, variableCosts, inventoryRevenue: '0' })
  assert.equal(estimate('25000').profit.target, 33334n)
  assert.equal(estimate('25000', '0').profit.target, 0n)
  assert.equal(estimate('100000').profit.target, null)
  assert.equal(estimate('120000').profit.target, null)
  assert.equal(estimate('-1'), null)
  assert.equal(projectBusiness('rental.basic', 7, '2', '50000', '1').profit, undefined)
  const inputs = { periodCosts: '50000', variableCosts: '10000', inventoryRevenue: '200000' }
  const stock = projectBusiness('inventory.basic', 7, '20', '9000', '10', inputs).profit
  assert.equal(stock.variable, 100000)
  assert.equal(stock.target, 100000n)
  assert.equal(projectBusiness('finance.basic', 7, '0', '50000', '50', inputs).profit.target, null)
})
