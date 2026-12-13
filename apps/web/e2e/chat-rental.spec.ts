import { test, expect } from '@playwright/test'
import { allocationLabel, paymentAllocation, wibInput } from '../lib/chatRental'

test('review allocates cash and transfers against the outstanding charge', () => {
  expect(paymentAllocation('40000','20000','transfer','change')).toEqual({amount_minor:'20000',tendered_minor:'40000',excess_action:'deposit'})
  expect(() => paymentAllocation('40000','20000','cash','')).toThrow('kelebihan')
  const cash = paymentAllocation('40000','20000','cash','change')
  expect(allocationLabel({...cash,method:'cash',currency:'IDR'})).toContain('Kembalian Rp 20.000,00')
  expect(paymentAllocation('15000','20000','cash','deposit')).toEqual({amount_minor:'15000'})
  expect(() => paymentAllocation('10','0','transfer','')).toThrow('lunas')
  expect(() => paymentAllocation('10000000000000000000','1','cash','change')).toThrow()
})

test('review displays server instants in Jakarta time and preserves wall-clock proposals', () => {
  expect(wibInput('2026-12-31T18:00:00Z')).toBe('2027-01-01T01:00')
  expect(wibInput('2027-01-01T01:00')).toBe('2027-01-01T01:00')
  expect(wibInput('besok')).toBe('')
})
