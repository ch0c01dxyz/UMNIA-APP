const DATETIME_LOCAL_RE = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/
export function parseRateTime(s: string): { micros: bigint, iso: string } | null {
  const m = DATETIME_LOCAL_RE.exec(s)
  if (!m) return null
  const y = Number(m[1])
  const mo = Number(m[2])
  const d = Number(m[3])
  const h = Number(m[4])
  const mi = Number(m[5])
  if (y < 1 || y > 9999 || mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59) return null
  const dt = new Date(0)
  dt.setUTCFullYear(y, mo - 1, d)
  dt.setUTCHours(h, mi, 0, 0)
  if (dt.getUTCFullYear() !== y || dt.getUTCMonth() !== mo - 1 || dt.getUTCDate() !== d ||
    dt.getUTCHours() !== h || dt.getUTCMinutes() !== mi) return null
  dt.setUTCHours(dt.getUTCHours() - 7)
  if (dt.getUTCFullYear() < 1) return null
  return { micros: BigInt(dt.getTime()) * 1000n, iso: dt.toISOString().replace('.000Z', 'Z') }
}

const dateLabel = new Intl.DateTimeFormat('id-ID', { timeZone: 'UTC', day: 'numeric', month: 'long', year: 'numeric' })

// The form, preview, history and spreadsheet all use WIB (UTC+07:00).
export function formatRateTime(instant: string | null | undefined, precision: 'exact' | 'minute' = 'exact'): string {
  if (!instant) return 'Waktu tidak tersedia'
  const date = new Date(instant)
  if (!Number.isFinite(date.getTime())) return 'Waktu tidak tersedia'
  date.setUTCHours(date.getUTCHours() + 7)
  const time = [date.getUTCHours(), date.getUTCMinutes()].map(value => String(value).padStart(2, '0')).join('.')
  const seconds = date.getUTCSeconds()
  const fraction = instant.match(/:\d{2}\.(\d+)Z$/)?.[1]?.replace(/0+$/, '')
  const detail = precision === 'exact' && (seconds || fraction) ? ` (${seconds}${fraction ? ',' + fraction : ''} detik)` : ''
  return `${dateLabel.format(date)}, pukul ${time} WIB${detail}`
}

export function rateTimePreview(input: string): string {
  const parsed = parseRateTime(input)
  return parsed ? formatRateTime(parsed.iso) : ''
}
