import { formatRateAmount } from './billingPeriod'

export const rentalActionTitles: Record<string,string> = {
  rental: 'Buat draf sewa', handover: 'Serahkan unit', return: 'Terima pengembalian',
  payment: 'Ajukan pembayaran', approve_payment: 'Konfirmasi pembayaran'
}

export function paymentAllocation(amount: string, due: string, method: string, excess: string) {
  if (!/^[1-9]\d*$/.test(amount) || BigInt(amount) > 9223372036854775807n)
    throw new Error('Isi nominal dengan angka rupiah utuh, misalnya 40000.')
  if (!/^\d+$/.test(due) || BigInt(due) <= 0n) throw new Error('Kontrak ini sudah lunas atau tagihannya belum tersedia.')
  if (!['cash','transfer','deposit'].includes(method)) throw new Error('Pilih cara pembayaran.')
  if (BigInt(amount) <= BigInt(due)) return { amount_minor: amount }
  if (method === 'deposit') throw new Error('Jumlah deposit melebihi sisa tagihan.')
  const action = method === 'transfer' ? 'deposit' : excess
  if (action !== 'change' && action !== 'deposit') throw new Error('Pilih tujuan kelebihan pembayaran tunai.')
  return { amount_minor: due, tendered_minor: amount, excess_action: action }
}

export function allocationLabel(p: { amount_minor: string, currency: string, method: string, tendered_minor?: string, excess_action?: string, reference?: string | null }) {
  const received = p.tendered_minor || p.amount_minor
  let label = (p.method === 'deposit' ? 'Saldo deposit' : p.method === 'cash' ? 'Tunai' : 'Transfer') + ' ' + formatRateAmount(received,p.currency)
  if (p.tendered_minor && p.excess_action) {
    const diff = (BigInt(received) - BigInt(p.amount_minor)).toString()
    label += ' · Untuk tagihan ' + formatRateAmount(p.amount_minor,p.currency) + ' · ' +
      (p.excess_action === 'deposit' ? 'Deposit pelanggan ' : 'Kembalian ') + formatRateAmount(diff,p.currency)
  }
  return label + (p.reference ? ' · Referensi ' + p.reference : '')
}

export function wibInput(value = '') {
  if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(value)) return value
  if (!/^\d{4}-\d{2}-\d{2}T.*(?:Z|[+-]\d{2}:\d{2})$/.test(value) || !Number.isFinite(Date.parse(value))) return ''
  return new Date(Date.parse(value) + 7*3600000).toISOString().slice(0,16)
}
