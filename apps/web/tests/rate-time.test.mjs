import assert from 'node:assert/strict'
import { test } from 'node:test'
import { formatRateTime, parseRateTime, rateTimePreview } from '../lib/rateTime.ts'

test('midnight WIB crosses to the prior UTC date and round-trips without a browser time zone', () => {
  const midnight = '2028-01-01T00:00'
  assert.equal(parseRateTime(midnight)?.iso, '2027-12-31T17:00:00Z')
  assert.equal(rateTimePreview(midnight), '1 Januari 2028, pukul 00.00 WIB')
  assert.equal(formatRateTime('2028-02-29T23:30:45.123456Z', 'minute'), '1 Maret 2028, pukul 06.30 WIB')
  assert.equal(formatRateTime('2028-02-29T23:30:45.123456Z'), '1 Maret 2028, pukul 06.30 WIB (45,123456 detik)')
})

test('invalid or unrepresentable dates never enter the preview or the request', () => {
  for (const input of ['', '2027-02-29T08:10', '2028-01-01T24:01', '0001-01-01T06:59']) {
    assert.equal(parseRateTime(input), null)
    assert.equal(rateTimePreview(input), '')
  }
  assert.equal(parseRateTime('0026-01-01T07:00')?.iso, '0026-01-01T00:00:00Z')
})
