<script setup lang="ts">
import { apiFetch, ApiError, loginUrl } from '~/lib/api'

import { exportExcel } from '~/lib/exportExcel'

definePageMeta({ key: route => route.path })
useHead({ title: 'Laba rugi & pengeluaran — UMNIA' })
const types = {
  expense: 'Pengeluaran', capital: 'Modal masuk', borrow: 'Terima pinjaman',
  repay: 'Bayar pokok utang', lend: 'Berikan pinjaman', collect: 'Terima pelunasan piutang'
}
type Kind = keyof typeof types
const categories: Record<string, string> = {
  supplies: 'Perlengkapan', transport: 'Transportasi dan pengiriman', utilities: 'Listrik, air dan internet',
  maintenance: 'Perawatan', rent: 'Sewa tempat', wages: 'Upah', marketing: 'Promosi', other: 'Lainnya'
}
const categoryName = (code: string) => categories[code] || 'Belum dikategorikan'
interface Entry { category: string, due_date: string | null, party: string, kind: Kind, original_at: string | null, original_reason: string | null, id: string, reason: string, amount_minor: string, recorded_at: string, reversed: boolean, reverses_id: string | null }
interface Party { party: string, debt_minor: string, receivable_minor: string }
interface Due { id: string, party: string, kind: 'borrow' | 'lend', due_date: string, recorded_at: string, remaining_minor: string, days_left: number }
interface AnnualMonth {
  month: string, income_minor: string, expense_minor: string, previous_income_minor: string, previous_expense_minor: string
}
interface Report {
  incidents?: { damaged: number, lost: number, unknown: number, damaged_cost_minor: string, lost_cost_minor: string, damage_billed_minor: string } | null
  annual: AnnualMonth[]
  categories: { code: string, spent_minor: string }[]
  budget_revision: number
  budget_minor: string
  available_minor: string | null
  schedule: Due[]
  trend: {month: string, change_minor: string}[]
  reported_at: string
  opening_minor: string, incoming_minor: string, outgoing_minor: string, closing_minor: string
  parties: Party[]
  cash_minor: string, debt_minor: string, receivable_minor: string, income_minor: string, expense_minor: string, net_minor: string, entries: number, records: Entry[] }
const route = useRoute()
const ws = String(route.params.id)
const session = useNuxtApp().$session
const path = '/api/workspaces/' + ws + '/finance/'
const currentMonth = () => new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Jakarta', month: '2-digit', year: 'numeric' }).format(new Date())
const month = ref(currentMonth())
const page = ref(1)
const result = ref<Report | null>(null)
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const notice = ref('')
const category = ref('')
const budget = ref('')
const editingBudget = ref(false)
const amount = ref('')
const reason = ref('')
const kind = ref<Kind>('expense')
const party = ref<string | null>(null)
const dueDate = ref('')
const duePage = ref(1)
const dueLabel = (days: number) => days < 0 ? 'Terlambat ' + -days + ' hari' : days === 0 ? 'Hari ini' : days + ' hari lagi'
const calendar = (day: string) => new Date(day + 'T00:00:00+07:00').toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'Asia/Jakarta' })
const monthName = (m: string) => new Date(m + '-01T00:00:00+07:00').toLocaleDateString('id-ID', { month: 'short', year: 'numeric', timeZone: 'Asia/Jakarta' })
const peak = computed(() => result.value?.trend.reduce((n, row) => Math.max(n, Math.abs(Number(row.change_minor))), 1) ?? 1)
const partyPage = ref(1)
const financing = computed(() => ['borrow', 'repay', 'lend', 'collect'].includes(kind.value))
const settling = computed(() => ['repay', 'collect'].includes(kind.value))
const available = computed(() => result.value?.parties.filter(p => (kind.value === 'repay' ? p.debt_minor : p.receivable_minor) !== '0') ?? [])
const partyName = (name: string | null) => name || 'Tanpa nama (saldo lama)'
const approved = ref(false)
const target = ref<Entry | null>(null)
const review = ref(false)
const form = ref<HTMLElement>()
const incidentCost = (count: number, cost: string) => count && cost === '0' ? 'Belum diketahui' : money(cost)
const money = (v: string) => (v.startsWith('-') ? '−Rp' : 'Rp') + BigInt(v.replace('-', '')).toLocaleString('id-ID') + ',00'
const cashChange = (type: Kind, value: string) => BigInt(value) * (['expense','repay','lend'].includes(type) ? -1n : 1n)
const movement = computed(() => cashChange(kind.value, target.value ? '-' + target.value.amount_minor : /^[1-9]\d*$/.test(amount.value) ? amount.value : '0'))
const projected = computed(() => BigInt(result.value?.cash_minor ?? '0') + movement.value)
const needsApproval = computed(() => projected.value < 0n && movement.value < 0n)
const status = computed(() => result.value?.net_minor === '0' ? 'Impas' : result.value?.net_minor.startsWith('-') ? 'Rugi' : 'Laba')
const date = (v: string) => new Date(v).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Jakarta' }) + ' WIB'
let key = ''
let generation = 0
function reset() {
  target.value = null
  review.value = false
  approved.value = false
  kind.value = 'expense'
  category.value = ''
  dueDate.value = ''
  party.value = null
  amount.value = reason.value = key = ''
}
async function load(n = 1) {
  const seq = ++generation
  error.value = ''
  editingBudget.value = false
  budget.value = ''
  result.value = null
  page.value = n
  duePage.value = partyPage.value = 1
  loading.value = true
  try {
    const { data } = await apiFetch<Report>(session, path + 'results?month=' + month.value + '&page=' + n)
    if (seq === generation) result.value = data
  } catch (e) {
    if (seq === generation) error.value = e instanceof ApiError && e.status === 403
      ? 'Hanya Pemilik dengan fitur Keuangan Sederhana aktif yang dapat membuka laporan ini.'
      : 'Laporan belum dapat dimuat. Pilih bulan dan coba lagi.'
  } finally {
    if (seq === generation) loading.value = false
  }
}
function correct(row: Entry) {
  reset()
  target.value = row
  kind.value = row.kind
  party.value = row.party
  category.value = row.category
  notice.value = error.value = ''
  form.value?.focus()
}
function prepare() {
  if (!target.value && settling.value && !available.value.some(p => p.party === party.value)) {
    error.value = 'Pilih pihak yang masih memiliki saldo.'
    return
  }
  if (!target.value && financing.value && !settling.value && !party.value?.trim()) {
    error.value = 'Isi nama pemberi atau penerima pinjaman.'
    return
  }
  if (editingBudget.value) return
  if (!reason.value.trim() || (!target.value && !/^[1-9]\d{0,17}$/.test(amount.value))) {
    error.value = 'Isi keterangan dan nominal rupiah bulat lebih dari nol.'
    return
  }
  error.value = notice.value = ''
  key = crypto.randomUUID()
  review.value = true
}
async function save() {
  if (!review.value || saving.value || !key || (needsApproval.value && !approved.value)) return
  const seq = generation
  saving.value = true
  error.value = ''
  try {
    const { data } = await apiFetch<{id:string}>(session, path + 'expenses', {
      method: 'POST', idempotencyKey: key,
      body: { kind: kind.value, ...(kind.value === 'expense' && !target.value ? { category: category.value } : {}), ...(dueDate.value ? { due_date: dueDate.value } : {}), party: financing.value ? party.value : '', ...(needsApproval.value ? { approved_balance: String(projected.value) } : {}), reason: reason.value.trim(), ...(target.value ? { reverses_id: target.value.id } : { amount_minor: amount.value }) }
    })
    if (!data?.id) throw new Error()
    if (seq !== generation) return
    notice.value = target.value ? 'Koreksi tercatat. Catatan awal tetap tersimpan.' : 'Transaksi tersimpan.'
    reset()
    month.value = currentMonth()
    await load()
  } catch (e) {
    if (seq === generation && e instanceof ApiError && e.status === 409) {
      reset()
      await load()
      error.value = e.message
      return
    }
    if (seq === generation) error.value = e instanceof ApiError && e.status < 500 ? e.message : 'Penyimpanan belum terkonfirmasi. Tekan Simpan lagi untuk memeriksa tanpa mencatat dua kali.'
  } finally {
    saving.value = false
  }
}
async function saveBudget() {
  const r = result.value
  if (!r || saving.value || review.value || target.value || !/^(0|[1-9][0-9]{0,17})$/.test(budget.value)) return
  const seq = generation
  saving.value = true
  error.value = notice.value = ''
  try {
    await apiFetch(session, path + 'budgets', {
      method: 'POST', idempotencyKey: crypto.randomUUID(),
      body: { month: month.value, revision: r.budget_revision, amount_minor: budget.value }
    })
    if (seq !== generation) return
    notice.value = budget.value === '0' ? 'Anggaran dinonaktifkan.' : 'Anggaran tersimpan.'
    await load()
  } catch (e) {
    if (seq !== generation) return
    if (e instanceof ApiError && e.status === 409) {
      await load()
      error.value = 'Anggaran telah berubah. Periksa nilai terbaru sebelum mengedit lagi.'
    } else error.value = 'Anggaran belum terkonfirmasi. Perbarui laporan untuk memeriksa.'
  } finally {
    saving.value = false
  }
}
const flow = computed(() => {
  const r = result.value
  return r ? [
    ['Saldo awal', r.opening_minor], ['Kas masuk', r.incoming_minor],
    ['Kas keluar', r.outgoing_minor], ['Saldo akhir', r.closing_minor]
  ] as const : []
})
const year = computed(() => Number(month.value.slice(0, 4)))
const annual = computed(() => {
  const rows = result.value?.annual ?? []
  const sum = (key: keyof AnnualMonth) => rows.reduce((total, row) => total + BigInt(row[key]), 0n)
  const income = sum('income_minor')
  const expense = sum('expense_minor')
  const previous = sum('previous_income_minor')
  return { income, expense, previous, net: income - expense, difference: income - previous, previousExpense: sum('previous_expense_minor') }
})
const salesChange = ref<number | string>(0)
const costChange = ref<number | string>(0)
const scenarioBusy = ref(false)
const explanation = ref('')
const scenarioError = ref('')
const scenario = computed(() => {
  const n = result.value?.annual.length
  const { income, expense } = annual.value
  if (!n || income < 0n || expense < 0n || (income === 0n && expense === 0n)) return null
  if (![salesChange.value, costChange.value].every(x => typeof x === 'number' && Number.isInteger(x) && Math.abs(x) <= 100)) return null
  const project = (total: bigint, change: number | string) => (total * BigInt(100 + Number(change)) + BigInt(n * 50)) / BigInt(n * 100)
  const sales = project(income, salesChange.value)
  const costs = project(expense, costChange.value)
  return { sales, costs, net: sales - costs }
})
let request = 0
watch([result, month, salesChange, costChange], () => {
  request++
  scenarioBusy.value = false
  explanation.value = scenarioError.value = ''
}, { flush: 'sync' })
async function explain() {
  if (!scenario.value || scenarioBusy.value) return
  const seq = ++request
  const path = '/api/workspaces/' + ws + '/ai-chat'
  scenarioBusy.value = true
  scenarioError.value = explanation.value = ''
  try {
    const { data: scope } = await apiFetch<{configured: boolean, route: string}>(session, path)
    if (seq !== request) return
    if (!scope?.configured) {
      scenarioError.value = 'AI belum aktif. Hasil simulasi tetap dapat digunakan.'
      return
    }
    const { data } = await apiFetch<{answer: string}>(session, path, {
      method: 'POST', body: {
        route: scope.route, message: 'Jelaskan simulasi satu bulan berikutnya.',
        scenario: { through: month.value, income_minor: String(annual.value.income), expense_minor: String(annual.value.expense),
          income_change: salesChange.value, expense_change: costChange.value }
      }
    })
    if (seq === request) explanation.value = data?.answer || 'AI belum memberikan penjelasan.'
  } catch (e) {
    if (seq === request) scenarioError.value = e instanceof ApiError ? e.message : 'Analisis belum dapat dimuat. Coba lagi.'
  } finally {
    if (seq === request) scenarioBusy.value = false
  }
}
async function downloadAnnual() {
  if (!result.value) return
  const { income, expense, previous, previousExpense, net, difference } = annual.value
  const rows = result.value.annual.map(m => [m.month, m.income_minor, m.expense_minor,
    String(BigInt(m.income_minor) - BigInt(m.expense_minor)), m.previous_income_minor, m.previous_expense_minor,
    String(BigInt(m.income_minor) - BigInt(m.previous_income_minor))])
  rows.push(['Total hingga ' + month.value, String(income), String(expense), String(net), String(previous), String(previousExpense), String(difference)])
  try {
    await exportExcel('Tahunan-' + month.value, ['Bulan WIB', 'Penerimaan (Rp)', 'Pengeluaran (Rp)', 'Hasil bersih (Rp)',
      'Penerimaan ' + (year.value - 1), 'Pengeluaran ' + (year.value - 1), 'Selisih penerimaan (Rp)'], rows)
  } catch {
    error.value = 'Laporan tahunan belum dapat diunduh.'
  }
}
async function download() {
  const r = result.value
  if (!r) return
  const period = month.value
  const now = 'Data per ' + date(r.reported_at)
  try {
    await exportExcel('Keuangan-' + period, ['Periode (WIB)', 'Keterangan', 'Nama pihak', 'Jumlah (Rp)'], [
      ...flow.value.map(([label, value]) => [period, label, '', value]),
      [period, 'Penerimaan sewa', '', r.income_minor], [period, 'Pengeluaran bersih', '', r.expense_minor],
      [period, 'Laba atau rugi', '', r.net_minor],
      ...(r.incidents ? [
        [period, 'Modal barang rusak (' + r.incidents.damaged + ' barang)', '', r.incidents.damaged && r.incidents.damaged_cost_minor === '0' ? '' : r.incidents.damaged_cost_minor],
        [period, 'Modal barang hilang (' + r.incidents.lost + ' barang)', '', r.incidents.lost && r.incidents.lost_cost_minor === '0' ? '' : r.incidents.lost_cost_minor],
        [period, 'Modal belum diketahui (' + r.incidents.unknown + ' barang)', '', ''],
        [period, 'Denda kerusakan yang ditagihkan', '', r.incidents.damage_billed_minor]
      ] : []),
      [now, 'Kas saat ini', '', r.cash_minor], [now, 'Total utang', '', r.debt_minor], [now, 'Total piutang', '', r.receivable_minor],
      ...(r.available_minor === null ? [] : [[period, 'Anggaran', '', r.budget_minor], [period, 'Sisa anggaran', '', r.available_minor]]),
      ...r.categories.map(c => [period, 'Pengeluaran · ' + categoryName(c.code), '', c.spent_minor]),
      ...r.trend.map(t => [t.month, 'Perubahan kas bersih', '', t.change_minor]),
      ...r.schedule.map(d => [now, (d.kind === 'borrow' ? 'Utang' : 'Piutang') + ' jatuh tempo ' + calendar(d.due_date) + ' · ' + dueLabel(d.days_left), partyName(d.party), d.remaining_minor]),
      ...r.parties.flatMap(p => [[now, 'Utang', partyName(p.party), p.debt_minor], [now, 'Piutang', partyName(p.party), p.receivable_minor]])
    ])
  } catch {
    error.value = 'Excel belum dapat diunduh. Silakan coba lagi.'
  }
}
onMounted(() => watch([session.token, session.subjectId], () => {
  generation++
  reset()
  result.value = null
  notice.value = error.value = ''
  if (!session.token.value) navigateTo(loginUrl(route.path))
  else if (session.subjectId.value) load()
}, { immediate: true, flush: 'sync' }))
onBeforeUnmount(() => { generation++; request++ })
</script>

<template>
  <main id="konten" class="page finance">
    <NuxtLink :to="'/workspaces/' + ws + '/modules'">← Fitur Usaha</NuxtLink>
    <header class="flex flex-wrap items-end justify-between gap-3">
      <div><p class="kicker">Keuangan Sederhana</p><h1>Laba rugi &amp; pengeluaran</h1></div>
      <label>Bulan laporan<input v-model.lazy="month" type="month" required :disabled="editingBudget || saving || review || !!target" @change="notice = ''; load()"></label>
    </header>
    <p class="muted">Pembayaran sewa yang dikonfirmasi dikurangi pengeluaran tercatat, dalam rupiah. Kembalian, saldo deposit yang belum dipakai, dan tagihan yang belum dibayar tidak dihitung. Koreksi masuk pada bulan pencatatan (WIB).</p>
    <p v-if="loading" role="status">Memuat laporan…</p>
    <p v-if="notice" class="ok" role="status">{{ notice }}</p>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <button v-if="!result && !loading" class="btn" @click="load()">Muat ulang</button>
    <template v-if="result">
      <section class="grid gap-3 lg:grid-cols-3" aria-label="Hasil bulan pilihan">
        <div class="card"><span>Penerimaan sewa</span><strong>{{ money(result.income_minor) }}</strong></div>
        <div class="card"><span>Pengeluaran bersih</span><strong>{{ money(result.expense_minor) }}</strong></div>
        <div class="card balance" :data-status="status"><span>{{ status }} berbasis kas</span><strong>{{ money(result.net_minor) }}</strong></div>
      </section>
      <p v-if="status === 'Rugi'" class="note error">Pengeluaran bersih melebihi penerimaan sebesar {{ money(result.net_minor.slice(1)) }}. Periksa pembayaran dan koreksi pada bulan ini.</p>
      <p v-if="result.expense_minor.startsWith('-') || result.income_minor.startsWith('-')" class="note">Nilai bersih negatif bisa terjadi ketika koreksi transaksi lama lebih besar daripada transaksi baru bulan ini.</p>
      <p v-if="month > currentMonth()" class="muted">Bulan ini belum dimulai. Anda tetap bisa mengatur anggaran. Untuk laporan tahunan dan simulasi, pilih bulan berjalan atau sebelumnya.</p>
      <details v-else-if="year > 1" class="card yearly">
        <summary class="cursor-pointer font-semibold">Laporan tahunan dan simulasi · {{ year }}</summary>
        <p>Januari sampai {{ monthName(month) }} dibandingkan dengan bulan yang sama pada {{ year - 1 }}. Pilih Desember untuk laporan setahun penuh. Bulan berjalan masih dapat berubah.</p>
        <div class="grid gap-3 lg:grid-cols-3">
          <div><small>Penerimaan sewa</small><strong>{{ money(String(annual.income)) }}</strong></div>
          <div><small>Pengeluaran bersih</small><strong>{{ money(String(annual.expense)) }}</strong></div>
          <div><small>Hasil bersih</small><strong>{{ money(String(annual.net)) }}</strong></div>
        </div>
        <p>Penerimaan periode yang sama pada {{ year - 1 }} sebesar {{ money(String(annual.previous)) }}.
          <b v-if="annual.difference === 0n">Tidak berubah.</b>
          <b v-else>{{ annual.difference > 0n ? 'Naik' : 'Turun' }} {{ money(String(annual.difference).replace('-', '')) }}.</b>
        </p>
        <table aria-label="Perbandingan tahunan">
          <thead><tr><th>Bulan</th><th>Penerimaan {{ year }}</th><th>Penerimaan {{ year - 1 }}</th><th>Pengeluaran {{ year }}</th><th>Hasil {{ year }}</th></tr></thead>
          <tbody><tr v-for="m in result.annual" :key="m.month">
            <td>{{ monthName(m.month) }}</td>
            <td><span class="md:hidden">Penerimaan </span>{{ money(m.income_minor) }}</td>
            <td><span class="md:hidden">Tahun lalu </span>{{ money(m.previous_income_minor) }}</td>
            <td><span class="md:hidden">Pengeluaran </span>{{ money(m.expense_minor) }}</td>
            <td><span class="md:hidden">Hasil </span>{{ money(String(BigInt(m.income_minor) - BigInt(m.expense_minor))) }}</td>
          </tr></tbody>
        </table>
        <button class="btn btn-secondary" @click="downloadAnnual">Unduh Excel tahunan</button>
        <h2>Simulasi satu bulan berikutnya</h2>
        <p>Dasarnya rata-rata {{ result.annual.length }} bulan di atas, termasuk bulan tanpa transaksi. Contoh, isi 10 untuk kenaikan 10% atau -5 untuk penurunan 5%. Simulasi tidak mengubah catatan usaha.</p>
        <p v-if="annual.income < 0n || annual.expense < 0n || (annual.income === 0n && annual.expense === 0n)" class="muted">Pilih periode dengan transaksi dan total penerimaan serta pengeluaran yang tidak negatif setelah koreksi.</p>
        <template v-else>
          <div class="fields">
            <label>Perubahan penerimaan (%)<input v-model.number="salesChange" type="number" min="-100" max="100" step="1"></label>
            <label>Perubahan pengeluaran (%)<input v-model.number="costChange" type="number" min="-100" max="100" step="1"></label>
          </div>
          <p v-if="!scenario" class="error">Isi kedua persentase dengan angka bulat dari -100 sampai 100.</p>
          <template v-else>
            <p aria-live="polite">Perkiraan penerimaan {{ money(String(scenario.sales)) }} dan pengeluaran {{ money(String(scenario.costs)) }}.
              <b>{{ scenario.net < 0n ? 'Rugi' : scenario.net > 0n ? 'Laba' : 'Impas' }} {{ money(String(scenario.net).replace('-', '')) }}</b>
            </p>
            <small>Opsional. Kirim total periode, asumsi dan hasil simulasi ke layanan AI Usaha untuk meminta penjelasan. Angka ini perkiraan.</small>
            <button class="btn" :disabled="scenarioBusy" @click="explain">{{ scenarioBusy ? 'Menganalisis…' : 'Jelaskan simulasi dengan AI' }}</button>
            <p v-if="scenarioError" class="error" role="alert">{{ scenarioError }}</p>
            <p v-if="explanation" class="whitespace-pre-line" role="status">{{ explanation }}</p>
          </template>
        </template>
      </details>
      <section class="card" aria-label="Anggaran bulanan">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2>Anggaran · {{ monthName(month) }}</h2>
          <button v-if="!editingBudget" class="btn btn-secondary" :disabled="saving || review || !!target" @click="budget = result.budget_minor === '0' ? '' : result.budget_minor; editingBudget = true">{{ result.available_minor === null ? 'Atur anggaran' : 'Ubah anggaran' }}</button>
        </div>
        <p v-if="result.available_minor === null" class="muted">Belum ada anggaran untuk bulan ini. Tetapkan batas pengeluaran agar Anda tahu kapan belanja melebihinya.</p>
        <template v-else>
          <p>Pengeluaran bersih {{ money(result.expense_minor) }} dari {{ money(result.budget_minor) }}</p>
          <progress class="w-full accent-orange-500" aria-label="Anggaran terpakai" :max="Number(result.budget_minor)" :value="Math.max(0, Number(result.expense_minor))" />
          <p v-if="result.available_minor.startsWith('-')" class="error" role="status">Melebihi anggaran sebesar {{ money(result.available_minor.slice(1)) }}. Anda tetap dapat mencatat transaksi.</p>
          <b v-else>Sisa anggaran {{ money(result.available_minor) }}</b>
        </template>
        <form v-if="editingBudget" @submit.prevent="saveBudget">
          <label>Anggaran pengeluaran (Rp)
            <input v-model.trim="budget" inputmode="numeric" pattern="0|[1-9][0-9]{0,17}" maxlength="18" required :disabled="saving" placeholder="Contoh 1500000">
            <small v-if="/^[1-9][0-9]*$/.test(budget)">{{ money(budget) }}</small>
          </label>
          <p class="muted">Masukkan 0 untuk menonaktifkan anggaran bulan ini. Anggaran tidak mengubah saldo kas.</p>
          <div class="flex flex-wrap gap-2">
            <button class="btn" :disabled="saving">Simpan anggaran</button>
            <button type="button" class="btn btn-secondary" :disabled="saving" @click="editingBudget = false">Batal</button>
          </div>
        </form>
        <div v-for="c in result.categories" :key="c.code" class="flex flex-wrap justify-between gap-2">
          <span>{{ categoryName(c.code) }}</span><b>{{ money(c.spent_minor) }}</b>
        </div>
        <p class="muted">Untuk meninjau bulan berjalan, buka <NuxtLink :to="'/workspaces/' + ws + '/ai-sandbox'">Asisten AI</NuxtLink> dan pilih “Tinjau kesehatan keuangan”.</p>
      </section>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2>Arus kas bulan pilihan</h2>
        <button type="button" class="btn btn-secondary" @click="download">Unduh ringkasan Excel</button>
      </div>
      <p class="muted">Saldo awal ditambah kas masuk, lalu dikurangi kas keluar. Termasuk modal, pinjaman dan koreksi.</p>
      <RentalReceivables v-if="result.incidents" :workspace="ws" :money="money" :date="date" />
      <FinanceDeposits v-if="month <= currentMonth()" :key="month" :workspace="ws" :month="month" :period="monthName(month)" :money="money" />
      <section v-if="result.incidents" class="card incidents" aria-labelledby="incident-heading">
        <h2 id="incident-heading">Kerusakan dan kehilangan</h2>
        <p v-if="!result.incidents.damaged && !result.incidents.lost && result.incidents.damage_billed_minor === '0'">Tidak ada barang rusak, barang hilang, atau denda kerusakan yang dicatat bulan ini.</p>
        <template v-else>
          <div class="grid gap-3 lg:grid-cols-3">
            <div><span>{{ result.incidents.damaged }} barang rusak</span><strong>{{ incidentCost(result.incidents.damaged, result.incidents.damaged_cost_minor) }}</strong><small>Modal barang rusak</small></div>
            <div><span>{{ result.incidents.lost }} barang hilang</span><strong>{{ incidentCost(result.incidents.lost, result.incidents.lost_cost_minor) }}</strong><small>Modal barang hilang</small></div>
            <div><span>Denda kerusakan</span><strong>{{ money(result.incidents.damage_billed_minor) }}</strong><small>Ditagihkan bulan ini</small></div>
          </div>
          <p v-if="result.incidents.unknown" class="note">Modal {{ result.incidents.unknown }} barang belum diketahui dan belum masuk jumlah di atas.</p>
          <p class="muted">Nilai modal saat serah terima menunjukkan nilai barang yang terdampak. Kerugian akhir bisa berbeda setelah perbaikan atau penemuan. Denda baru menambah kas setelah pembayaran dikonfirmasi.</p>
        </template>
        <NuxtLink :to="'/workspaces/' + ws + '/assets'">Lihat riwayat kondisi di menu Unit →</NuxtLink>
      </section>
      <section class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4" aria-label="Arus kas">
        <div v-for="[label, value] in flow" :key="label" class="card"><span>{{ label }}</span><strong>{{ money(value) }}</strong></div>
      </section>
      <section class="card" aria-label="Tren kas">
        <h2>Perubahan kas bersih</h2>
        <p class="muted">Kas masuk dikurangi kas keluar setiap bulan. Batang ke kiri berarti kas berkurang, ke kanan berarti bertambah.</p>
        <div v-for="t in result.trend" :key="t.month" class="trend">
          <span>{{ monthName(t.month) }}</span>
          <span aria-hidden="true" class="axis"><i :class="{ loss: t.change_minor.startsWith('-') }" :style="{ width: Math.abs(Number(t.change_minor)) / peak * 50 + '%' }" /></span>
          <b>{{ money(t.change_minor) }}</b>
        </div>
      </section>
      <h2>Posisi dana saat ini</h2>
      <section class="grid gap-3 lg:grid-cols-3" aria-label="Saldo saat ini">
        <div class="card" :class="{ error: result.cash_minor.startsWith('-') }"><span>{{ result.cash_minor.startsWith('-') ? 'Defisit kas' : 'Kas tercatat' }}</span><strong>{{ money(result.cash_minor) }}</strong></div>
        <div class="card"><span>Sisa utang</span><strong>{{ money(result.debt_minor) }}</strong></div>
        <div class="card"><span>Piutang pinjaman</span><strong>{{ money(result.receivable_minor) }}</strong></div>
      </section>
      <p class="muted">Data per {{ date(result.reported_at) }}. Saldo sejak awal pencatatan, termasuk transfer. Modal dan pokok pinjaman mengubah kas tanpa mengubah laba. Catat bunga yang dibayar sebagai pengeluaran. Piutang di sini hanya untuk pinjaman uang.</p>
      <section class="card" aria-label="Pengingat pembayaran">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2>Pengingat pembayaran</h2>
          <button class="btn btn-secondary" :disabled="editingBudget || saving || review || !!target" @click="load(page)">Perbarui laporan</button>
        </div>
        <p v-if="!result.schedule.length" class="muted">Belum ada pinjaman terbuka dengan tanggal jatuh tempo.</p>
        <template v-else>
          <p class="muted">Per {{ date(result.reported_at) }} · {{ result.schedule.filter(d => d.days_left < 0).length }} terlambat · {{ result.schedule.filter(d => d.days_left === 0).length }} hari ini · {{ result.schedule.filter(d => d.days_left > 0 && d.days_left <= 7).length }} dalam 7 hari ke depan.</p>
          <article v-for="d in result.schedule.slice((duePage-1)*20, duePage*20)" :key="d.id" class="due">
            <div><b>{{ d.kind === 'borrow' ? 'Bayar utang ke' : 'Tagih piutang dari' }} {{ partyName(d.party) }}</b>
              <small>Dicatat {{ date(d.recorded_at) }}</small></div>
            <div>{{ calendar(d.due_date) }}<small :class="{ error: d.days_left < 0 }">{{ dueLabel(d.days_left) }}</small></div>
            <b>{{ money(d.remaining_minor) }}</b>
          </article>
          <nav v-if="result.schedule.length > 20" aria-label="Halaman pengingat" class="flex flex-wrap items-center gap-3">
            <button class="btn btn-secondary" :disabled="duePage === 1" @click="duePage--">Sebelumnya</button>
            {{ duePage }} / {{ Math.ceil(result.schedule.length / 20) }}
            <button class="btn btn-secondary" :disabled="duePage*20 >= result.schedule.length" @click="duePage++">Berikutnya</button>
          </nav>
        </template>
      </section>
      <section v-if="result.parties.length" class="card">
        <h2>Utang dan piutang per pihak saat ini</h2>
        <p class="muted">Utang adalah jumlah yang harus Anda bayar. Piutang adalah jumlah yang akan Anda terima.</p>
        <table><thead><tr><th>Nama pihak</th><th>Utang</th><th>Piutang</th></tr></thead>
          <tbody><tr v-for="p in result.parties.slice((partyPage-1)*20, partyPage*20)" :key="p.party">
            <td>{{ partyName(p.party) }}</td><td><span class="md:hidden">Utang </span>{{ money(p.debt_minor) }}</td>
            <td><span class="md:hidden">Piutang </span>{{ money(p.receivable_minor) }}</td>
          </tr></tbody>
        </table>
        <nav v-if="result.parties.length > 20" aria-label="Halaman pihak" class="flex flex-wrap items-center gap-3">
          <button class="btn btn-secondary" :disabled="partyPage === 1" @click="partyPage--">Sebelumnya</button>
          {{ partyPage }} / {{ Math.ceil(result.parties.length / 20) }}
          <button class="btn btn-secondary" :disabled="partyPage*20 >= result.parties.length" @click="partyPage++">Berikutnya</button>
        </nav>
      </section>
      <form ref="form" tabindex="-1" class="card" @submit.prevent="review ? save() : prepare()">
        <h2>{{ target ? 'Koreksi transaksi' : 'Catat transaksi' }}</h2>
        <p v-if="target">Batalkan transaksi {{ types[target.kind] }} “{{ target.reason }}” sebesar {{ money(target.amount_minor) }} dari {{ date(target.recorded_at) }}. Jika nominal salah, catat kembali jumlah yang benar setelah koreksi.</p>
        <p class="muted">Disimpan dengan tanggal hari ini (WIB), termasuk ketika Anda melihat laporan bulan lain.</p>
        <label v-if="!target && !review">Jenis transaksi<select v-model="kind" @change="party = null; dueDate = ''" ><option v-for="(label, type) in types" :key="type" :value="type">{{ label }}</option></select></label>
        <label v-if="kind === 'expense' && !target && !review">Kategori pengeluaran
          <select v-model="category"><option value="">Belum dikategorikan</option><option v-for="(name, code) in categories" :key="code" :value="code">{{ name }}</option></select>
        </label>
        <p v-else-if="kind === 'expense'">Kategori · {{ categoryName(category) }}</p>
        <template v-if="financing">
          <p class="muted">Pelunasan mengurangi pinjaman yang dicatat paling awal untuk pihak dan jenis yang sama, termasuk pinjaman tanpa tanggal jatuh tempo.</p>
          <label v-if="!settling && !review && !target">Jatuh tempo (opsional)
            <input v-model="dueDate" type="date" min="0001-01-01" max="9999-12-31">
            <small>Pengingat muncul di laporan ini. Tidak ada pesan yang dikirim ke pihak lain.</small>
          </label>
          <p v-if="dueDate || target?.due_date">Jatuh tempo {{ calendar(dueDate || target?.due_date || '') }}</p>
          <p v-if="target || review">Nama pihak <b>{{ partyName(party) }}</b></p>
          <label v-else-if="settling">Pilih pihak
            <select v-model="party">
              <option disabled :value="null">Pilih nama pihak</option>
              <option v-for="p in available" :key="p.party" :value="p.party">{{ partyName(p.party) }} · {{ money(kind === 'repay' ? p.debt_minor : p.receivable_minor) }}</option>
            </select>
            <small v-if="!available.length">Belum ada saldo yang perlu dilunasi.</small>
          </label>
          <label v-else>Nama {{ kind === 'borrow' ? 'pemberi' : 'penerima' }} pinjaman
            <input v-model.trim="party" maxlength="100" required list="parties" placeholder="Contoh Budi Toko Melati">
            <datalist id="parties"><option v-for="p in result.parties" :key="p.party" :value="p.party" /></datalist>
            <small>Gunakan nama yang sama persis untuk pihak yang sama. Tambahkan pembeda jika namanya sama.</small>
          </label>
        </template>
        <div v-if="!review" class="fields">
          <label v-if="!target">Jumlah (Rp)<input v-model.trim="amount" inputmode="numeric" pattern="[1-9][0-9]{0,17}" maxlength="18" required placeholder="Contoh 25000"><small v-if="/^[1-9]\d*$/.test(amount)">{{ money(amount) }}</small></label>
          <label>{{ target ? 'Alasan koreksi' : 'Keterangan' }}<input v-model="reason" maxlength="300" required :placeholder="target ? 'Misalnya tercatat dua kali' : 'Misalnya ongkos kirim'"></label>
        </div>
        <p v-else><b>{{ target ? 'Alasan koreksi' : types[kind] + ' · ' + money(amount) }}</b> · {{ reason }}</p>
        <div v-if="review" class="note">
          <b>Kas setelah transaksi {{ money(String(projected)) }}</b>
          <label v-if="needsApproval" class="approval error"><input v-model="approved" type="checkbox" required :disabled="saving">Saya menyetujui defisit kas sebesar {{ money(String(-projected)) }}.</label>
        </div>
        <div class="flex flex-wrap gap-3">
          <button class="btn" type="submit" :disabled="editingBudget || saving || (review && needsApproval && !approved)">{{ saving ? 'Menyimpan…' : review ? 'Simpan' : 'Periksa dulu' }}</button>
          <button v-if="review || target" type="button" class="btn btn-secondary" :disabled="saving" @click="reset(); error = ''">Batal</button>
        </div>
      </form>
      <section class="card">
        <h2>Riwayat transaksi · {{ result.entries }}</h2>
        <p v-if="!result.entries">Belum ada transaksi atau koreksi pada bulan ini.</p>
        <table v-else>
          <thead><tr><th>Waktu</th><th>Keterangan</th><th>Perubahan kas</th><th>Tindakan</th></tr></thead>
          <tbody><tr v-for="row in result.records" :key="row.id">
            <td>{{ date(row.recorded_at) }}</td><td><b>{{ types[row.kind] }}</b><span v-if="row.kind === 'expense'"> · {{ categoryName(row.category) }}</span><span v-if="row.party"> · {{ row.party }}</span> · {{ row.reason }}<small v-if="row.due_date">Jatuh tempo {{ calendar(row.due_date) }}</small><small v-if="row.original_at" class="muted">Koreksi atas “{{ row.original_reason }}” pada {{ date(row.original_at) }}</small></td><td>{{ money(String(cashChange(row.kind, row.amount_minor))) }}</td>
            <td><span v-if="row.reverses_id">Koreksi</span><span v-else-if="row.reversed">Sudah dikoreksi</span>
              <button v-else type="button" class="btn btn-secondary" :disabled="editingBudget || saving || review || !!target || !!amount || !!reason" @click="correct(row)">Koreksi</button></td>
          </tr></tbody>
        </table>
        <nav v-if="result.entries > 20" aria-label="Halaman riwayat" class="flex flex-wrap items-center gap-3">
          <button class="btn btn-secondary" :disabled="page === 1 || editingBudget || saving || review || !!target" @click="load(page - 1)">Sebelumnya</button>
          <span>Halaman {{ page }}</span>
          <button class="btn btn-secondary" :disabled="page * 20 >= result.entries || editingBudget || saving || review || !!target" @click="load(page + 1)">Berikutnya</button>
        </nav>
      </section>
    </template>
  </main>
</template>

<style scoped>
.finance { display:grid; gap:1.1rem; overflow-wrap:anywhere; grid-template-columns:minmax(0,1fr) }
.finance :is(h1,h2,p,.card) { margin:0 }
.finance h1 { font-size:clamp(1.5rem,4vw,2rem) }
.finance h2 { font-size:1.15rem }
.finance .card { display:grid; min-width:0; gap:.85rem; align-content:start }
.due { display:flex; flex-wrap:wrap; justify-content:space-between; gap:.75rem; padding:.8rem 0; border-top:1px solid var(--line) }
.due small { display:block }
.trend { display:grid; grid-template-columns:5rem minmax(0,1fr) minmax(7rem,28%); gap:.5rem; align-items:center; font-variant-numeric:tabular-nums }
.trend b { text-align:right }
.axis { height:.75rem; position:relative; background:linear-gradient(90deg,transparent 49.5%,currentColor 49.5% 50.5%,transparent 50.5%) }
.axis i { position:absolute; left:50%; height:100%; background:var(--ok); border-radius:.25rem }
.axis i.loss { left:auto; right:50%; background:var(--danger) }
@media(max-width:540px) {
  .trend { grid-template-columns:5rem minmax(0,1fr) }
  .axis { grid-column:1/-1; grid-row:2 }
}
.finance .yearly { display:block }
.finance .yearly > :not(summary) { margin-top:1rem }
.yearly strong { display:block; font-variant-numeric:tabular-nums }
.yearly :is(td,th):not(:first-child) { text-align:right; font-variant-numeric:tabular-nums }
@media(max-width:760px) { .yearly :is(td,th):not(:first-child) { text-align:left } }
.balance { border-top:3px solid var(--line) }
.balance[data-status="Rugi"] { color:var(--danger); border-color:currentColor }
.balance[data-status="Laba"] { color:var(--ok); border-color:currentColor }
.approval { display:flex; gap:.75rem; align-items:center; margin-top:.8rem }
.approval input { width:1.25rem; height:1.25rem; flex:none }
td small { display:block }
select { width:100%; min-width:0 }
.incidents .grid > div { display:grid; gap:.35rem; background:var(--canvas); border:1px solid var(--line); padding:1rem; border-radius:1rem; min-width:0; overflow-wrap:anywhere }
.incidents small { color:var(--muted) }
.kicker { font-weight:700; color:var(--link) }
strong { font-size:clamp(1.25rem,2vw,1.65rem); font-variant-numeric:tabular-nums }
.fields { display:flex; flex-wrap:wrap; gap:1rem }
.fields label { flex:1 1 14rem }
label { display:grid; gap:.4rem; min-width:0; align-content:start }
input { width:100%; min-width:0 }
table { width:100%; border-collapse:collapse }
th,td { text-align:left; padding:.75rem .45rem; border-bottom:1px solid var(--line) }
td:nth-child(3),th:nth-child(3) { text-align:right; font-variant-numeric:tabular-nums }
@media(max-width:760px) {
  thead { position:absolute; clip-path:inset(50%); width:1px; height:1px; overflow:hidden }
  tr { display:grid; gap:.3rem; padding:.85rem 0; border-bottom:1px solid var(--line) }
  td,td:nth-child(3) { display:block; padding:0; border:none; text-align:left }
}
</style>
