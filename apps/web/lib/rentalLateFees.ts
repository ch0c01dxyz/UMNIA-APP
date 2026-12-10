export interface LateFeePolicy {
  method: 'fixed' | 'asset_percent' | 'rent_percent'
  rate_value: number
  set_rule: 'cost_share' | 'whole_set'
  rounding_enabled: boolean
  courier_date_basis: 'received' | 'dispatched'
}

export interface LateFeeSettings extends LateFeePolicy {
  workspace_id: string
  revision: number
}

const MAX_RATE = 2147483647

function validRate(rate: unknown): rate is number {
  return typeof rate === 'number' && Number.isInteger(rate) && rate >= 0 && rate <= MAX_RATE
}

function validMethod(method: unknown): method is LateFeePolicy['method'] {
  return method === 'fixed' || method === 'asset_percent' || method === 'rent_percent'
}

function validPolicy(row: Partial<Record<keyof LateFeePolicy, unknown>>): boolean {
  return validMethod(row.method) && validRate(row.rate_value) &&
    (row.set_rule === 'cost_share' || row.set_rule === 'whole_set') && typeof row.rounding_enabled === 'boolean' &&
    (row.courier_date_basis === 'received' || row.courier_date_basis === 'dispatched')
}

export function isLateFeeSettings(data: unknown, workspaceId: string): data is LateFeeSettings {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return false
  const row = data as Record<string, unknown>
  return typeof workspaceId === 'string' && workspaceId.length > 0 && row.workspace_id === workspaceId &&
    typeof row.revision === 'number' && Number.isSafeInteger(row.revision) && row.revision >= 0 &&
    validPolicy(row)
}

export function readDailyRate(method: LateFeePolicy['method'], raw: string): number | null {
  if (typeof raw !== 'string' || !validMethod(method)) return null
  if (method === 'fixed') {
    if (!/^(?:\d{1,10}|\d{1,3}(?:\.\d{3}){1,3})$/.test(raw)) return null
    const amount = Number(raw.replaceAll('.', ''))
    return validRate(amount) ? amount : null
  }
  const match = /^(\d{1,8})(?:[,.](\d{1,2}))?$/.exec(raw)
  if (!match) return null
  const basisPoints = Number(match[1] + (match[2] ?? '').padEnd(2, '0'))
  return validRate(basisPoints) ? basisPoints : null
}

const idNumber = new Intl.NumberFormat('id-ID')
const HUNDREDTHS = 100n
const BASIS_POINTS_PER_UNIT = 10_000n
const EXAMPLE_INCREMENT = 1_000n
const rupiah = (amount: bigint): string => 'Rp' + idNumber.format(amount)

function formatHundredths(value: bigint, grouped: boolean): string {
  const whole = value / HUNDREDTHS
  const integer = grouped ? idNumber.format(whole) : String(whole)
  const decimals = String(value % HUNDREDTHS).padStart(2, '0').replace(/0+$/, '')
  return decimals ? `${integer},${decimals}` : integer
}

export function formatDailyRate(method: LateFeePolicy['method'], rateValue: number): string {
  if (!validMethod(method) || !validRate(rateValue)) throw new RangeError('Invalid daily rate')
  return method === 'fixed' ? String(rateValue) : formatHundredths(BigInt(rateValue), false)
}

export interface LateFeeExample {
  formula: string
  subtotal: string
  result: string
}

function exampleRate(policy: LateFeePolicy): bigint {
  if (!validPolicy(policy)) throw new RangeError('Invalid late-fee preview policy')
  return BigInt(policy.rate_value)
}

function showExample(formula: string, numerator: bigint, denominator: bigint, rounded: boolean): LateFeeExample {
  // The two-decimal caption is never fed back into the illustrative rounding step.
  const subtotal = numerator % denominator === 0n ? rupiah(numerator / denominator) :
    `≈ Rp${formatHundredths((numerator * HUNDREDTHS + denominator / 2n) / denominator, true)}`
  if (!rounded) return { formula, subtotal, result: subtotal }
  const step = EXAMPLE_INCREMENT * denominator
  const twiceRemainder = 2n * (numerator % step)
  if (twiceRemainder === step) return { formula, subtotal, result: 'Tepat di tengah; aturan pembulatan belum ditentukan.' }
  const increments = numerator / step + (twiceRemainder > step ? 1n : 0n)
  return { formula, subtotal, result: rupiah(increments * EXAMPLE_INCREMENT) }
}

// One-day illustration from the Surabaya pilot; no rental or payment is posted.
export function broochExample(policy: LateFeePolicy): LateFeeExample {
  const rate = exampleRate(policy)
  if (policy.method === 'fixed') return showExample(`1 barang × 1 hari × ${rupiah(rate)}`, rate, 1n, policy.rounding_enabled)
  const broochCost = 200_000n
  const setCost = 3_050_000n
  const setRent = 400_000n
  const whole = policy.set_rule === 'whole_set'
  const percent = formatHundredths(rate, true) + '%'
  if (policy.method === 'asset_percent') {
    const cost = whole ? setCost : broochCost
    const formula = `${percent} × ${rupiah(cost)} (modal ${whole ? 'set' : 'bros'}) × 1 hari`
    return showExample(formula, cost * rate, BASIS_POINTS_PER_UNIT, policy.rounding_enabled)
  }
  const base = `${percent} × ${rupiah(setRent)} (harga sewa set yang disepakati)`
  if (whole) return showExample(`${base} × 1 hari`, setRent * rate, BASIS_POINTS_PER_UNIT, policy.rounding_enabled)
  const formula = `${base} × (${rupiah(broochCost)} / ${rupiah(setCost)}) × 1 hari`
  return showExample(formula, setRent * rate * broochCost, BASIS_POINTS_PER_UNIT * setCost, policy.rounding_enabled)
}

export function standaloneRentExamples(policy: LateFeePolicy): { oneDay: LateFeeExample, threeDays: LateFeeExample } | null {
  if (policy.method !== 'rent_percent') return null
  const rate = exampleRate(policy)
  const agreedRent = 75_000n
  const dailyNumerator = agreedRent * rate
  const base = `${formatHundredths(rate, true)}% × ${rupiah(agreedRent)} (harga sewa yang disepakati)`
  return {
    oneDay: showExample(`${base} × 1 hari`, dailyNumerator, BASIS_POINTS_PER_UNIT, policy.rounding_enabled),
    threeDays: showExample(`${base} × 3 hari`, dailyNumerator * 3n, BASIS_POINTS_PER_UNIT, policy.rounding_enabled)
  }
}

export function decemberReturnsExample(policy: LateFeePolicy): LateFeeExample | null {
  if (policy.method !== 'fixed') return null
  const rate = exampleRate(policy)
  // These are December calendar dates in Asia/Jakarta, not elapsed 24-hour periods.
  const dueDay = 1
  const daysLate = (returnDay: 1 | 2 | 3): bigint => BigInt(returnDay - dueDay)
  const itemDays = daysLate(2) + daysLate(3)
  const formula = `Jatuh tempo ${dueDay} Desember (Asia/Jakarta): ${rupiah(rate * daysLate(1))} bila kembali hari itu. ` +
    `Kembali 2 Desember: ${daysLate(2)} hari. Kembali 3 Desember: ${daysLate(3)} hari. ` +
    `Perhitungan kedua barang: ${itemDays} hari-barang × ${rupiah(rate)}.`
  return showExample(formula, rate * itemDays, 1n, policy.rounding_enabled)
}
