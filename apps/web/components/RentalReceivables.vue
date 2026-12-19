<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { exportExcel } from '~/lib/exportExcel'

import { collectionDate, scheduleLabel } from '~/lib/collectionSchedule'

interface Bill {
  follow_up: string | null, promised_on: string | null,
  rental_contract_id: string, display_name: string, item: string, handed_out_at: string, ends_at: string,
  age_days: number, days_past: number, matured: boolean, pending: boolean,
  total_minor: string, paid_minor: string, outstanding_minor: string
}
interface Report {
  action_count: number, today: string, reported_at: string, count: number, outstanding_minor: string, matured_minor: string,
  matured_count: number, upcoming_count: number, partial_count: number, rows: Bill[]
}
const props = defineProps<{ workspace: string, money: (v: string) => string, date: (v: string) => string }>()
const session = useNuxtApp().$session
const path = '/api/workspaces/' + props.workspace + '/finance/receivables'
const report = ref<Report>()
const problem = ref('')
const page = ref(1)
const busy = ref(false)
let active = true
onBeforeUnmount(() => { active = false })
onMounted(() => load(1))

function status(row: Bill) {
  if (row.days_past > 0) return 'Lewat ' + row.days_past + ' hari'
  if (row.matured) return 'Sudah jatuh tempo hari ini'
  return row.days_past === 0 ? 'Jatuh tempo hari ini' : -row.days_past + ' hari lagi'
}
async function load(n: number, download = false) {
  if (busy.value) return
  busy.value = true
  problem.value = ''
  try {
    const { data } = await apiFetch<Report>(session, path + (download ? '/export' : '') + '?page=' + n)
    if (!active) return
    if (!download) {
      report.value = data
      page.value = n
      return
    }
    if (data.rows.length !== data.count) throw new Error()
    await exportExcel('Piutang-sewa-' + new Date(data.reported_at).toLocaleDateString('sv-SE', { timeZone: 'Asia/Jakarta' }),
      ['Posisi WIB', 'Pelanggan', 'Barang', 'Serah terima', 'Umur (hari)', 'Jatuh tempo', 'Status', 'Tagihan (Rp)', 'Dibayar (Rp)', 'Sisa (Rp)', 'Menunggu persetujuan', 'Hubungi lagi (WIB)', 'Janji pelunasan (WIB)', 'ID sewa'],
      data.rows.map(row => [props.date(data.reported_at), row.display_name, row.item, props.date(row.handed_out_at),
        String(row.age_days), props.date(row.ends_at), status(row), row.total_minor, row.paid_minor, row.outstanding_minor,
        row.pending ? 'Ya' : 'Tidak', row.follow_up ? collectionDate(row.follow_up) : '',
        row.promised_on ? collectionDate(row.promised_on) : '', row.rental_contract_id]))
  } catch (err) {
    if (!download || (err instanceof ApiError && [401, 403].includes(err.status))) report.value = undefined
    problem.value = err instanceof ApiError ? err.message : 'Laporan piutang belum dapat dimuat. Coba lagi.'
  } finally { busy.value = false }
}
</script>

<template>
  <section class="card receivables" aria-labelledby="receivable-heading" :aria-busy="busy">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="receivable-heading">Piutang sewa</h2>
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-secondary" :disabled="busy" @click="load(1)">Muat ulang piutang</button>
        <button v-if="report?.count" class="btn btn-secondary" :disabled="busy" @click="load(1, true)">Unduh Excel piutang</button>
      </div>
    </header>
    <p v-if="problem" role="alert">{{ problem }}</p>
    <p v-if="busy" role="status">Menyiapkan laporan piutang…</p>
    <template v-if="report">
      <p class="muted">Posisi terkini pada {{ date(report.reported_at) }}, terlepas dari bulan laporan. Tagihan jatuh tempo saat periode sewa berakhir.</p>
      <p v-if="!report.count">Tidak ada sisa tagihan untuk sewa dalam rupiah yang sudah diserahkan.</p>
      <template v-else>
        <div class="grid gap-3 sm:grid-cols-2">
          <div class="metric"><span>Sisa tagihan dari {{ report.count }} sewa</span><strong>{{ money(report.outstanding_minor) }}</strong><small>{{ report.partial_count }} dibayar sebagian</small></div>
          <div class="metric" :class="{ attention: report.matured_count }"><span>Sudah jatuh tempo · {{ report.matured_count }} sewa</span><strong>{{ money(report.matured_minor) }}</strong><small>{{ report.upcoming_count }} lainnya jatuh tempo dalam 7 hari</small></div>
        </div>
        <p v-if="report.action_count" class="attention metric"><strong>{{ report.action_count }} sewa perlu ditinjau</strong>
          Jadwal tindak lanjut atau janji bayar jatuh hari ini atau sudah terlewat. Lihat baris teratas.
        </p>
        <p>Umur piutang dihitung sejak barang diserahkan. Periksa pembayaran yang menunggu persetujuan sebelum menagih.</p>
        <WorkspaceDataTable directory caption="Sewa belum lunas dalam rupiah" :headers="['Pelanggan dan barang', 'Jatuh tempo', 'Tagihan', 'Dibayar', 'Sisa', 'Tindakan']">
          <tr v-for="row in report.rows" :key="row.rental_contract_id">
            <td data-label="Pelanggan dan barang"><b>{{ row.display_name }}</b><small>{{ row.item }} · Umur {{ row.age_days }} hari</small>
              <template v-if="!row.pending">
                <small v-if="row.follow_up" :class="{ late: row.follow_up <= report.today }">{{ scheduleLabel(row.follow_up, report.today) }}</small>
                <small v-if="row.promised_on" :class="{ late: row.promised_on <= report.today }">{{ scheduleLabel(row.promised_on, report.today, true) }}</small>
              </template>
            </td>
            <td data-label="Jatuh tempo"><b :class="{ late: row.matured }">{{ status(row) }}</b><small>{{ date(row.ends_at) }}</small></td>
            <td data-label="Tagihan">{{ money(row.total_minor) }}</td>
            <td data-label="Dibayar">{{ money(row.paid_minor) }}<small v-if="row.paid_minor !== '0'">Sebagian</small></td>
            <td data-label="Sisa"><b>{{ money(row.outstanding_minor) }}</b></td>
            <td data-label="Tindakan">
              <NuxtLink :to="'/workspaces/' + workspace + '/rental-payments/' + row.rental_contract_id">{{ row.pending ? 'Periksa usulan' : 'Buka pembayaran' }}</NuxtLink>
              <small v-if="row.pending">Menunggu persetujuan</small>
            </td>
          </tr>
        </WorkspaceDataTable>
      </template>
      <nav v-if="report.count > 20 || page > 1" class="flex flex-wrap items-center gap-3" aria-label="Halaman piutang">
        <button class="btn btn-secondary" :disabled="busy || page === 1" @click="load(page-1)">Sebelumnya</button>
        <span aria-live="polite">Halaman {{ page }} dari {{ Math.max(1, Math.ceil(report.count / 20)) }}</span>
        <button class="btn btn-secondary" :disabled="busy || page * 20 >= report.count" @click="load(page+1)">Berikutnya</button>
      </nav>
    </template>
  </section>
</template>

<style scoped>
.receivables { display:grid; gap:1rem; grid-template-columns:minmax(0,1fr); min-width:0; font-variant-numeric:tabular-nums }
.metric { display:grid; gap:.35rem; background:var(--canvas); padding:1rem; border-radius:1rem; border:1px solid var(--line); overflow-wrap:anywhere }
.metric strong { font-size:clamp(1.15rem,1.6vw,1.5rem) }
.attention { border-color:var(--link) }
.late { color:var(--link) }
small { display:block; color:var(--muted) }
</style>
