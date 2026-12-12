export const billingPeriods = {
  day: { unit: '24h', rule: 'elapsed_24h_ceil_v1', label: '24 jam' },
  week: { unit: '7d', rule: 'elapsed_7d_ceil_v1', label: 'minggu' },
  month: { unit: 'calendar_month', rule: 'calendar_month_jakarta_ceil_v1', label: 'bulan kalender' }
} as const

export type BillingPeriod = keyof typeof billingPeriods

export function isBillingPeriod(value: unknown): value is BillingPeriod {
  return value === 'day' || value === 'week' || value === 'month'
}

const rupiah = new Intl.NumberFormat('id-ID', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
export function formatRateAmount(value: string, currency: string): string {
  return currency === 'IDR' ? `Rp ${rupiah.format(BigInt(value))}` : `${value} ${currency}`
}
