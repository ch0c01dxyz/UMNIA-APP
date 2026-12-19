<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { depositKinds } from '~/lib/depositKinds'
import { exportExcel } from '~/lib/exportExcel'

type Totals = { opening_minor: string, incoming_minor: string, outgoing_minor: string, closing_minor: string }
type Customer = Totals & { customer_id: string, display_name: string, difference_minor: string }
type Report = Totals & {
  customers: number, issues: number, rows: Customer[]
  sources: { kind: keyof typeof depositKinds, entries: number, incoming_minor: string, outgoing_minor: string }[]
}
const props = defineProps<{ workspace: string, month: string, period: string, money: (value: string) => string }>()
const session = useNuxtApp().$session
const base = '/api/workspaces/' + props.workspace + '/finance/deposits'
const report = ref<Report>()
const page = ref(1)
const busy = ref(false)
const exporting = ref(false)
const problem = ref('')
const selected = ref<Customer>()
const headers = ['Saldo awal', 'Deposit masuk', 'Deposit keluar', 'Saldo akhir']
const amounts = (v: Totals) => [v.opening_minor, v.incoming_minor, v.outgoing_minor, v.closing_minor]
const issue = (c: Customer) => c.difference_minor !== '0' || c.closing_minor.startsWith('-')
let active = true
onBeforeUnmount(() => { active = false })
onMounted(() => load(1))

async function load(n: number) {
  if (busy.value) return
  busy.value = true
  selected.value = undefined
  problem.value = ''
  try {
    const { data } = await apiFetch<Report>(session, base + '?month=' + props.month + '&page=' + n)
    report.value = data
    page.value = n
  } catch {
    report.value = undefined
    problem.value = 'Laporan deposit belum dapat dimuat. Periksa akses dan coba lagi.'
  } finally { busy.value = false }
}

async function download() {
  if (exporting.value) return
  exporting.value = true
  problem.value = ''
  try {
    const { data } = await apiFetch<Report>(session, base + '/export?month=' + props.month + '&page=1')
    if (!active) return
    if (data.rows.length !== data.customers) throw new Error()
    await exportExcel('Deposit-' + props.month,
      ['Bulan WIB', 'Keterangan', ...headers.map(h => h + ' (Rp)'), 'Selisih (Rp)', 'Pemeriksaan', 'ID pelanggan'], [
        [props.month, 'Total deposit', ...amounts(data), String(BigInt(data.opening_minor) + BigInt(data.incoming_minor) - BigInt(data.outgoing_minor) - BigInt(data.closing_minor)), data.issues ? data.issues + ' perlu diperiksa' : 'Cocok', ''],
        ...data.sources.map(s => [props.month, depositKinds[s.kind] + ' (' + s.entries + ')', '', s.incoming_minor, s.outgoing_minor, '', '', '', '']),
        ...data.rows.map(c => [props.month, c.display_name, ...amounts(c), c.difference_minor, issue(c) ? 'Periksa' : 'Cocok', c.customer_id])
      ])
  } catch (e) {
    problem.value = e instanceof ApiError && e.status === 409 ? e.message : 'Excel deposit belum dapat diunduh. Coba lagi.'
  } finally { exporting.value = false }
}
</script>

<template>
  <section class="card deposits" aria-labelledby="deposit-report" :aria-busy="busy">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="deposit-report">Deposit pelanggan · {{ period }}</h2>
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-secondary" :disabled="busy || exporting" @click="load(1)">Muat ulang deposit</button>
        <button v-if="report" class="btn btn-secondary" :disabled="busy || exporting" @click="download">{{ exporting ? 'Menyiapkan Excel…' : 'Unduh Excel deposit' }}</button>
      </div>
    </header>
    <p v-if="problem" role="alert">{{ problem }}</p>
    <p v-if="busy" role="status">Memuat saldo deposit…</p>
    <template v-else-if="report">
      <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <div v-for="(value, i) in amounts(report)" :key="headers[i]" class="metric">
          <span>{{ headers[i] }}</span><strong>{{ money(value) }}</strong>
        </div>
      </div>
      <p>Saldo akhir adalah uang yang masih menjadi hak pelanggan. Deposit baru dihitung sebagai penerimaan sewa saat dipakai untuk membayar.</p>
      <p v-if="report.issues" role="alert">{{ report.issues }} pelanggan memiliki selisih atau saldo negatif. Buka riwayat untuk memeriksa mutasi.</p>
      <p v-else-if="report.customers" class="ok">Saldo cocok untuk {{ report.customers }} pelanggan. Saldo awal ditambah deposit masuk dan dikurangi deposit keluar sama dengan saldo akhir.</p>
      <p v-else class="muted">Tidak ada saldo atau mutasi deposit pada bulan ini.</p>
      <WorkspaceDataTable v-if="report.sources.length" directory caption="Sumber mutasi bulan ini" :headers="['Sumber', 'Jumlah transaksi', 'Masuk', 'Keluar']">
        <tr v-for="s in report.sources" :key="s.kind">
          <td data-label="Sumber">{{ depositKinds[s.kind] }}</td>
          <td data-label="Jumlah transaksi">{{ s.entries }}</td>
          <td data-label="Masuk">{{ money(s.incoming_minor) }}</td>
          <td data-label="Keluar">{{ money(s.outgoing_minor) }}</td>
        </tr>
      </WorkspaceDataTable>
      <WorkspaceDataTable v-if="report.customers" directory caption="Saldo per pelanggan" :headers="['Pelanggan', ...headers, 'Selisih']">
        <tr v-for="c in report.rows" :key="c.customer_id">
          <td data-label="Pelanggan">
            <button class="btn btn-secondary" :aria-label="'Riwayat deposit ' + c.display_name" :aria-expanded="selected === c" @click="selected = selected === c ? undefined : c">{{ c.display_name }} · Riwayat</button>
          </td>
          <td v-for="(v,i) in amounts(c)" :key="headers[i]" :data-label="headers[i]">{{ money(v) }}</td>
          <td data-label="Selisih">{{ issue(c) ? 'Periksa · ' + money(c.difference_minor) : 'Cocok' }}</td>
        </tr>
      </WorkspaceDataTable>
      <nav v-if="report.customers > 20 || page > 1" class="flex flex-wrap items-center gap-3" aria-label="Halaman saldo pelanggan">
        <button type="button" class="btn btn-secondary" :disabled="page === 1" @click="load(page-1)">Sebelumnya</button>
        <span aria-live="polite">Halaman {{ page }} dari {{ Math.ceil(report.customers / 20) }}</span>
        <button type="button" class="btn btn-secondary" :disabled="page * 20 >= report.customers" @click="load(page+1)">Berikutnya</button>
      </nav>
      <CustomerDepositHistory v-if="selected" :key="selected.customer_id" :workspace="workspace" :customer="selected.customer_id" :name="selected.display_name" @close="selected = undefined" />
    </template>
  </section>
</template>

<style scoped>
.deposits { display:grid; gap:1rem; min-width:0; grid-template-columns:minmax(0,1fr); font-variant-numeric:tabular-nums }
.metric { display:grid; gap:.35rem; padding:1rem; background:var(--canvas); border:1px solid var(--line); border-radius:1rem; min-width:0; overflow-wrap:anywhere }
.metric:last-child { border-color:var(--link) }
.metric strong { font-size:clamp(1.1rem,1.6vw,1.5rem) }
.ok { color:var(--ok) }
td button { white-space:normal; overflow-wrap:anywhere }
</style>
