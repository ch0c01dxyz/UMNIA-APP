export const moduleLessons = {
  'rental.basic': {
    name: 'Persewaan', quantity: 'Perkiraan jumlah penyewaan', amount: 'Tarif rata-rata per hari (Rp)',
    factor: 'Rata-rata lama sewa (hari)', total: 'Pendapatan sewa kotor', average: 'Pendapatan rata-rata per hari',
    explanation: 'Pendapatan sewa kotor dihitung dari jumlah penyewaan × lama sewa × tarif harian, sebelum denda, diskon dan biaya.',
    example: ['12', '50000', '2'], steps: ['Pilih periode yang ingin Anda perkirakan.', 'Isi jumlah penyewaan, tarif harian, dan lama sewa yang biasa dipilih pelanggan.', 'Bandingkan hasil jika jumlah penyewaan berubah.']
  },
  'inventory.basic': {
    name: 'Stok', quantity: 'Stok awal (unit)', amount: 'Biaya pengadaan per unit (Rp)',
    factor: 'Perkiraan pemakaian selama periode (unit)', total: 'Nilai barang yang diperlukan', average: 'Biaya pemakaian rata-rata per hari',
    explanation: 'Pemakaian × biaya per unit. Jika kebutuhan melebihi stok awal, selisihnya menunjukkan unit yang perlu disiapkan.',
    example: ['40', '15000', '30'], steps: ['Pilih satu jenis barang untuk latihan.', 'Isi stok awal, harga pengadaan, dan kebutuhan selama periode pilihan.', 'Lihat sisa stok atau jumlah unit yang perlu Anda tambah.']
  },
  'finance.basic': {
    name: 'Keuangan', quantity: 'Perkiraan jumlah tagihan', amount: 'Nilai rata-rata per tagihan (Rp)',
    factor: 'Perkiraan pembayaran diterima (%)', total: 'Perkiraan uang masuk', average: 'Uang masuk rata-rata per hari',
    explanation: 'Jumlah tagihan × nilai rata-rata × persentase yang diperkirakan terbayar. Sisa tagihan menunjukkan uang yang masih perlu ditagih.',
    example: ['20', '75000', '80'], steps: ['Pilih periode yang ingin Anda tinjau.', 'Isi jumlah tagihan, rata-rata nominal, dan perkiraan persentase pembayaran.', 'Lihat perbedaan antara nilai tagihan dan uang yang akan diterima.']
  }
} as const

export type SimulationModule = keyof typeof moduleLessons
export const simulationModules = Object.keys(moduleLessons) as SimulationModule[]

type ProfitInputs = { periodCosts: string, variableCosts: string, inventoryRevenue: string }

function parsePeriodAmount(value: string) {
  return /^(?:\d{1,15}|\d{1,3}(?:\.\d{3}){1,4})$/.test(value) ? Number(value.replaceAll('.', '')) : NaN
}

type Projection = {
  total: number, daily: number, balance: number
  profit?: { revenue: number, fixed: number, variable: number, inventoryCost: number, costs: number, net: number, target: bigint | null }
}

export function projectBusiness(module: SimulationModule, days: number, quantity: string, amount: string, factor: string, profitInputs?: ProfitInputs): Projection | null {
  if (![7, 30, 90].includes(days) || !/^\d{1,5}$/.test(quantity) || !/^\d{1,6}$/.test(factor) ||
      !/^(?:\d{1,10}|\d{1,3}(?:\.\d{3}){1,3})$/.test(amount)) return null
  const q = Number(quantity), f = Number(factor), price = Number(amount.replaceAll('.', ''))
  if (price > 9999999999 || (module === 'rental.basic' && (f < 1 || f > days)) || (module === 'finance.basic' && f > 100)) return null
  const gross = q * price
  let total = gross
  let balance = 0
  if (module === 'rental.basic') total = gross * f
  if (module === 'inventory.basic') {
    total = f * price
    balance = q - f
  }
  if (module === 'finance.basic') {
    total = Number((BigInt(gross) * BigInt(f) + 50n) / 100n)
    balance = gross - total
  }
  if (!Number.isSafeInteger(total)) return null
  const projection = { total, daily: Math.round(total / days), balance }
  if (!profitInputs) return projection
  const fixed = parsePeriodAmount(profitInputs.periodCosts)
  const inventoryCost = module === 'inventory.basic' ? total : 0
  const revenue = module === 'inventory.basic' ? parsePeriodAmount(profitInputs.inventoryRevenue)
    : module === 'finance.basic' ? gross : total
  const variable = inventoryCost + parsePeriodAmount(profitInputs.variableCosts)
  const costs = fixed + variable
  if (!Number.isSafeInteger(revenue) || !Number.isSafeInteger(costs)) return null
  // At the projected variable cost ratio, round the revenue target up to a whole rupiah.
  const contribution = BigInt(revenue - variable)
  const target = contribution > 0n
    ? (BigInt(fixed) * BigInt(revenue) + contribution - 1n) / contribution
    : null
  return { ...projection, profit: { revenue, fixed, variable, inventoryCost, costs, net: revenue - costs, target } }
}
