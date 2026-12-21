<script setup lang="ts">
import { apiFetch, ApiError, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

const props = defineProps<{ workspace: string, advanced: boolean }>()
const session = useNuxtApp().$session
const route = useRoute()
const accounts = {
  expense: ['Pengeluaran', 'Beban', 'Kas'],
  capital: ['Tambahan modal', 'Kas', 'Modal'],
  borrow: ['Menerima pinjaman', 'Kas', 'Utang'],
  repay: ['Membayar pinjaman', 'Utang', 'Kas'],
  lend: ['Memberi pinjaman', 'Piutang pinjaman', 'Kas'],
  collect: ['Menerima pelunasan', 'Kas', 'Piutang pinjaman']
}
type Preview = { source: string, entitled: boolean, dependency_conflict: boolean, report: {
  cash_minor: string, debt_minor: string, loan_receivable_minor: string,
  reversals: number, payments: number, deposits: number, unassigned: number,
  journal?: Array<{ recorded_at: string, kind: keyof typeof accounts, amount_minor: string }> | null
  entries: Array<{ kind: keyof typeof accounts, records: number, amount_minor: string }>
} }
const wib = new Intl.DateTimeFormat('id-ID', { timeZone: 'Asia/Jakarta', dateStyle: 'medium', timeStyle: 'short' })
const money = (n: string) => formatRateAmount(n, 'IDR')
const preview = ref<Preview>()
const busy = ref(false)
const error = ref('')
let active = true
onBeforeUnmount(() => { active = false })

async function load() {
  if (busy.value) return
  const token = session.token.value
  busy.value = true
  error.value = ''
  preview.value = undefined
  try {
    const { data } = await apiFetch<Preview>(session, '/api/workspaces/' + props.workspace + '/finance/edition-preview')
    if (active && token === session.token.value) preview.value = data
  } catch (e) {
    if (!active || token !== session.token.value) return
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError ? e.message : 'Pratinjau tidak dapat dimuat. Periksa koneksi dan coba lagi.'
  } finally { busy.value = false }
}
</script>

<template>
  <details class="card" :aria-busy="busy">
    <summary>{{ advanced ? 'Jurnal buku kas dan perbandingan edisi' : 'Bandingkan dengan Keuangan Lengkap' }}</summary>
    <p v-if="advanced">Periksa 20 transaksi buku kas terbaru. Saat beralih ke Sederhana, rincian jurnal akan disembunyikan sampai Lengkap aktif kembali.</p>
    <p v-else>Keuangan Sederhana mencatat arus uang. Lihat contoh cara Keuangan Lengkap memasangkan tiap transaksi ke dua akun. Pratinjau ini tidak mengubah data, langganan, atau biaya Anda.</p>
    <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ busy ? 'Memeriksa…' : preview ? 'Periksa lagi' : advanced ? 'Lihat jurnal buku kas' : 'Lihat pratinjau keuangan' }}</button>
    <p v-if="error" role="alert" class="alert">{{ error }}</p>
    <template v-if="preview">
      <h3>Saldo saat diperiksa</h3>
      <dl>
        <div><dt>Kas</dt><dd>{{ money(preview.report.cash_minor) }}</dd></div>
        <div><dt>Utang pinjaman</dt><dd>{{ money(preview.report.debt_minor) }}</dd></div>
        <div><dt>Piutang pinjaman</dt><dd>{{ money(preview.report.loan_receivable_minor) }}</dd></div>
      </dl>
      <p>Saldo kas mencakup pembayaran sewa bersih dalam rupiah. Contoh jurnal di bawah hanya memetakan transaksi buku kas.</p>
      <p v-if="preview.report.cash_minor.startsWith('-')" class="alert">Kas tercatat negatif. Periksa modal awal, penerimaan, dan pengeluaran sebelum beralih.</p>
      <template v-if="advanced && preview.source === 'finance.advanced' && preview.report.journal">
        <h3>Jurnal buku kas</h3>
        <WorkspaceDataTable v-if="preview.report.journal.length" directory caption="Transaksi terbaru dalam rupiah" :headers="['Waktu (WIB)', 'Transaksi', 'Debit', 'Kredit', 'Nilai per sisi']">
          <tr v-for="(entry, i) in preview.report.journal" :key="i">
            <td data-label="Waktu (WIB)">{{ wib.format(new Date(entry.recorded_at)) }}</td>
            <td data-label="Transaksi">{{ accounts[entry.kind][0] }}</td>
            <td data-label="Debit">{{ accounts[entry.kind][1] }}</td>
            <td data-label="Kredit">{{ accounts[entry.kind][2] }}</td>
            <td data-label="Nilai per sisi">{{ money(entry.amount_minor) }}</td>
          </tr>
        </WorkspaceDataTable>
        <p v-else>Belum ada transaksi buku kas.</p>
      </template>
      <h3>Contoh pencatatan dari buku kas</h3>
      <p>Debit dan kredit adalah dua sisi transaksi yang sama. Nilainya cukup dihitung satu kali.</p>
      <WorkspaceDataTable v-if="preview.report.entries.length" directory caption="Pemetaan buku kas dalam rupiah" :headers="['Transaksi', 'Jumlah catatan', 'Debit', 'Kredit', 'Nilai per sisi']">
        <tr v-for="entry in preview.report.entries" :key="entry.kind">
          <td data-label="Transaksi">{{ accounts[entry.kind][0] }}</td>
          <td data-label="Catatan">{{ entry.records }}</td>
          <td data-label="Debit">{{ accounts[entry.kind][1] }}</td>
          <td data-label="Kredit">{{ accounts[entry.kind][2] }}</td>
          <td data-label="Nilai">{{ money(entry.amount_minor) }}</td>
        </tr>
      </WorkspaceDataTable>
      <p v-else>Belum ada transaksi buku kas yang dapat dipetakan.</p>
      <p>Contoh jurnal ini mengecualikan {{ preview.report.reversals }} pasang transaksi dan koreksinya.</p>
      <h3>Yang perlu diperiksa</h3>
      <ul>
        <li v-if="preview.report.unassigned">{{ preview.report.unassigned }} catatan pinjaman belum memiliki nama pihak.</li>
        <li>Pisahkan {{ preview.report.payments }} catatan pembayaran sewa dan {{ preview.report.deposits }} mutasi deposit untuk dicocokkan dengan dokumen asal. Keduanya belum masuk contoh jurnal.</li>
        <li v-if="preview.dependency_conflict">Ada fitur lain yang memerlukan penyesuaian sebelum edisi dapat diganti.</li>
        <li v-if="!preview.entitled">Usaha ini belum memiliki akses ke edisi {{ advanced ? 'Sederhana' : 'Lengkap' }}.</li>
        <li>Buat Titik Aman sebelum beralih. Untuk langganan berbayar, pilih edisi baru di <NuxtLink :to="'/workspaces/' + workspace + '/subscriptions'">Langganan modul</NuxtLink> dan periksa nilai sisa masa aktif.</li>
      </ul>
    </template>
  </details>
</template>

<style scoped>
summary { cursor: pointer; font-weight: 650; }
dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: .75rem; }
dl div { padding: .8rem; background: var(--wash); border-radius: .8rem; }
dd { margin: .35rem 0 0; font-weight: 650; overflow-wrap: anywhere; }
li { margin-block: .5rem; }
</style>
