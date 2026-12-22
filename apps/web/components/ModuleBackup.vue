<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

import { archiveTime, backupLimitMiB, checkpointName } from '~/lib/backupCheckpoint'
import { formatRateTime } from '~/lib/rateTime'

interface Scope { id: string, label: string }
interface Counts { missing: number, unchanged: number, conflicts: number }
interface Report extends Counts {
  plan: string
  details: Array<Counts & {table: string}>
  records: Array<{table: string, key: string, status: 'missing' | 'unchanged' | 'conflict', reason: string}>
  can_restore: boolean
}
const tableLabels: Record<string, string> = {
  parties: 'Pelanggan', customer_contacts: 'Kontak pelanggan', catalog_items: 'Barang', physical_assets: 'Unit barang', price_versions: 'Tarif',
  rental_contracts: 'Kontrak sewa', rental_agreed_prices: 'Harga sewa disepakati', rental_holds: 'Pemesanan unit',
  rental_late_fee_settings: 'Pengaturan denda', asset_component_rosters: 'Kelengkapan unit',
  rental_custody: 'Serah terima', rental_custody_sets: 'Rincian serah terima', rental_fixed_fee_snapshots: 'Ketentuan denda',
  rental_component_receipts: 'Penerimaan kembali', rental_component_receipt_items: 'Kelengkapan yang kembali',
  rental_damage_assessments: 'Penilaian kerusakan', rental_exchanges: 'Penukaran barang', asset_recoveries: 'Pemulihan unit',
  rental_loss_proposals: 'Usulan biaya kehilangan', rental_loss_decisions: 'Keputusan Pemilik', rental_bill_credits: 'Pengurangan tagihan sewa',
  rental_collections: 'Riwayat penagihan sewa',
  rental_document_profiles: 'Identitas dokumen sewa',
  rental_payment_proposals: 'Pengajuan pembayaran', rental_payments: 'Pembayaran', rental_payment_reversal_proposals: 'Pengajuan koreksi pembayaran',
  rental_payment_reversals: 'Koreksi pembayaran', customer_deposit_adjustments: 'Koreksi deposit', finance_expenses: 'Pengeluaran dan koreksi', finance_budgets: 'Anggaran bulanan', correction_evidence: 'Bukti koreksi pembayaran',
  inventory_items: 'Barang persediaan', inventory_movements: 'Pergerakan stok'
}
const scopeHints: Record<string, string> = {
  'core.data': 'Mencakup pelanggan, kontak, dan katalog barang.',
  'inventory.basic': 'Mencakup pergerakan stok serta data pelanggan dan barang yang terkait.',
  'rental.basic': 'Mencakup sewa, unit, tarif, serah terima, serta data pelanggan dan barang.',
  'finance.advanced': 'Mencakup catatan Keuangan yang sama dengan Sederhana. Jurnal buku kas disusun kembali dari transaksi yang dipulihkan.',
  'finance.basic': 'Mencakup pembayaran, gambar bukti koreksi, pengeluaran, koreksi deposit, serta data sewa, pelanggan, dan barang yang terkait.',
  'all.data': 'Mencakup pelanggan, kontak, barang, gambar bukti koreksi, dan catatan lintas modul untuk usaha ini. Akun masuk, hak akses staf, dan pengaktifan modul dikelola terpisah.'
}
const statuses = { missing: 'Belum ada', unchanged: 'Sudah sama', conflict: 'Berbeda' }
const props = defineProps<{workspace: string}>()
const session = useNuxtApp().$session
const route = useRoute()
const scopes = ref<Scope[]>([])
const selected = ref('')
const file = ref<File | null>(null)
const input = ref<HTMLInputElement | null>(null)
const report = ref<Report | null>(null)
const confirmed = ref(false)
const label = ref('')
const createdAt = ref('')
const checkpoint = computed(() => checkpointName(label.value))
const busy = ref(false)
const error = ref('')
const notice = ref('')
const id = useId()
let generation = 0
const entity = computed(() => scopes.value.find(s => s.id === selected.value))
const limitMiB = computed(() => backupLimitMiB(selected.value))
const maxBytes = computed(() => limitMiB.value * 1024 * 1024)

function clearPreview() {
  report.value = null
  createdAt.value = ''
  confirmed.value = false
  error.value = notice.value = ''
}
function changeScope() {
  file.value = null
  if (input.value) input.value.value = ''
  clearPreview()
}
function chooseFile(event: Event) {
  clearPreview()
  file.value = (event.target as HTMLInputElement).files?.[0] ?? null
  if (file.value && (file.value.size === 0 || file.value.size > maxBytes.value)) {
    error.value = 'Pilih berkas cadangan yang berisi data dengan ukuran maksimal ' + limitMiB.value + ' MiB.'
    file.value = null
  }
}
watch([() => props.workspace, () => session?.token.value], () => {
  generation++
  scopes.value = []
  selected.value = label.value = ''
  busy.value = false
  changeScope()
}, {flush: 'sync'})
onBeforeUnmount(() => { generation++ })

async function run(action: 'list' | 'export' | 'preview' | 'restore', localLabel?: string) {
  const token = session?.token.value
  if (!token || busy.value || (action !== 'list' && !entity.value)) return
  if (action === 'restore' && !(report.value?.can_restore && !report.value.conflicts && report.value.missing && confirmed.value)) return
  if (localLabel !== undefined) {
    if (action !== 'export' || selected.value !== 'all.data' || !localLabel) return
    changeScope()
  }
  const selectedFile = file.value
  if ((action === 'preview' || action === 'restore') && !selectedFile) return
  const gen = ++generation
  const ws = props.workspace
  const scope = selected.value
  const base = '/api/workspaces/' + ws + '/backup'
  const current = () => gen === generation && ws === props.workspace && token === session?.token.value
  busy.value = true
  error.value = notice.value = ''
  if (action === 'preview') clearPreview()
  try {
    if (action === 'list') {
      const { data } = await apiFetch<{modules: Scope[]}>(session, base)
      if (!current()) return
      if (!Array.isArray(data?.modules) || data.modules.some(s => !s || !/^[a-z][a-z0-9]*(?:\.[a-z][a-z0-9]*)+$/.test(s.id) || typeof s.label !== 'string')) throw new Error()
      scopes.value = data.modules
      selected.value = data.modules.find(s => s.id === 'all.data')?.id || data.modules[0]?.id || ''
      if (!selected.value) notice.value = 'Belum ada data yang tersedia untuk dicadangkan.'
      return
    }
    const res = await fetch(base + '/' + scope + '/' + action, {
      method: 'POST', headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json', ...(action === 'restore' ? {'X-Restore-Plan': report.value!.plan} : {}) },
      body: action === 'export' ? '{}' : selectedFile, cache: 'no-store'
    })
    if (!current()) return
    if (action === 'export' && res.ok) {
      const blob = await res.blob()
      if (!current()) return
      if (!blob.size || blob.size > maxBytes.value) throw new Error()
      const timestamp = await archiveTime(blob, ws, scope)
      if (!current()) return
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      const suffix = localLabel ? '-titik-aman-' + localLabel : ''
      link.download = 'umnia-' + scope + '-' + ws + '-' + new Date(timestamp).toISOString().replace(/[:.]/g, '-') + suffix + '.json'
      document.body.append(link)
      link.click()
      link.remove()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
      notice.value = localLabel
        ? 'Titik Aman dibuat pada ' + formatRateTime(timestamp, 'minute') + '. Pastikan berkas sudah tersimpan sebelum melakukan koreksi.'
        : 'Berkas cadangan siap diunduh.'
      return
    }
    const data = await res.json().catch(() => null)
    if (!current()) return
    if (!res.ok && !(res.status === 409 && action === 'restore' && Array.isArray(data?.details))) {
      throw new ApiError(res.status, data?.error || 'Berkas cadangan belum dapat diproses.')
    }
    if (!data || typeof data.plan !== 'string' || !data.plan || !Array.isArray(data.details) || !Array.isArray(data.records) || typeof data.can_restore !== 'boolean' ||
      ![data.missing,data.unchanged,data.conflicts].every(n => Number.isSafeInteger(n) && n >= 0)) throw new Error()
    confirmed.value = false
    if (action === 'restore' && res.ok) {
      changeScope()
      notice.value = 'Pemulihan selesai. Buka daftar data pada modul untuk melihat hasilnya.'
    } else {
      const timestamp = await archiveTime(selectedFile!, ws, scope)
      if (!current()) return
      createdAt.value = timestamp
      report.value = data as Report
      if (!res.ok) error.value = 'Isi usaha berubah. Tinjau perbedaan sebelum melanjutkan.'
    }
  } catch (e) {
    if (!current()) return
    if (e instanceof ApiError && e.status === 401) { redirectToLogin(session, route.fullPath); return }
    if (action === 'restore') clearPreview()
    error.value = e instanceof ApiError
      ? (e.status === 503 ? e.message + ' Hubungi operator bila layanan masih belum siap.' : e.message)
      : action === 'restore' ? 'Hasil pemulihan belum terkonfirmasi. Periksa kembali berkas untuk mengetahui keadaan terbaru.'
      : 'Cadangan belum dapat diproses. Periksa koneksi dan coba lagi.'
  } finally {
    if (current()) busy.value = false
  }
}

function toggle(event: Event) {
  if ((event.currentTarget as HTMLDetailsElement).open && !scopes.value.length) void run('list')
}
</script>
<template>
  <details class="other-modules backup" @toggle="toggle">
    <summary>Cadangkan atau pulihkan data</summary>
    <p>Pilih modul atau seluruh data usaha ini. Simpan berkas cadangan di tempat yang hanya dapat diakses petugas berwenang.</p>
    <p v-if="busy" role="status">Memproses cadangan…</p>
    <p v-if="error" class="alert" role="alert">{{ error }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <button v-if="!scopes.length && !busy" type="button" class="btn btn-secondary" @click="run('list')">Muat pilihan cadangan</button>
    <fieldset v-if="scopes.length" :disabled="busy">
      <div class="field"><label :for="id+'-scope'">Data yang dicadangkan atau dipulihkan</label>
        <select :id="id+'-scope'" v-model="selected" @change="changeScope"><option v-for="s in scopes" :key="s.id" :value="s.id">{{ s.label }}</option></select>
        <p v-if="scopeHints[selected]" class="hint">{{ scopeHints[selected] }}</p>
        <p class="hint">Ukuran berkas maksimal {{ limitMiB }} MiB.
          <template v-if="limitMiB > 8">Foto bukti koreksi mendapat ruang tersendiri dan tetap tersimpan bersama riwayat pembayaran.</template>
        </p>
      </div>
      <button class="btn btn-secondary" type="button" @click="run('export')">Unduh cadangan</button>
      <section v-if="selected === 'all.data'" class="checkpoint" :aria-labelledby="id+'-checkpoint'">
        <h3 :id="id+'-checkpoint'">Titik Aman sebelum koreksi</h3>
        <p>Simpan semua data usaha yang bisa dicadangkan sebelum memperbaiki catatan. Saat dipulihkan, hanya data yang hilang yang ditambahkan. Transaksi baru tetap ada dan pembayaran tidak dibatalkan.</p>
        <div class="field">
          <label :for="id+'-label'">Nama Titik Aman</label>
          <input :id="id+'-label'" v-model="label" maxlength="48" autocomplete="off" placeholder="Sebelum koreksi stok" :aria-describedby="id+'-help'">
          <p :id="id+'-help'" class="hint">Nama hanya dipakai di berkas unduhan. Gunakan huruf atau angka tanpa data pribadi. Isi berkas dapat dibaca, jadi simpan di tempat yang aman.</p>
        </div>
        <button class="btn" type="button" :disabled="!checkpoint" @click="run('export', checkpoint)">Unduh Titik Aman</button>
      </section>
      <h3>Pulihkan dari berkas</h3>
      <div class="field"><label :for="id+'-file'">Berkas cadangan UMNIA (.json)</label><input :id="id+'-file'" ref="input" type="file" accept=".json,application/json" @change="chooseFile">
        <p class="hint">Gunakan berkas dari usaha dan pilihan data yang sama. Pemeriksaan awal hanya membandingkan data.</p>
      </div>
      <button class="btn btn-secondary" type="button" :disabled="!file" @click="run('preview')">Periksa isi cadangan</button>
      <section v-if="report" :aria-labelledby="id+'-preview'">
        <h3 :id="id+'-preview'">Hasil pemeriksaan</h3>
        <p><strong>{{ entity?.label }}</strong> · Dibuat pada {{ formatRateTime(createdAt, 'minute') }}</p>
        <p>{{ report.missing }} catatan belum ada, {{ report.unchanged }} sudah sama, dan {{ report.conflicts }} berbeda. Transaksi yang dibuat setelah pencadangan tetap tersimpan.</p>
        <WorkspaceDataTable directory v-if="report.details.length" caption="Perbandingan dengan data saat ini" :headers="['Jenis data','Belum ada','Sudah sama','Berbeda']">
          <tr v-for="d in report.details" :key="d.table"><td data-label="Jenis data">{{ tableLabels[d.table] ?? d.table }}</td><td data-label="Belum ada">{{ d.missing }}</td><td data-label="Sudah sama">{{ d.unchanged }}</td><td data-label="Berbeda">{{ d.conflicts }}</td></tr>
        </WorkspaceDataTable>
        <details v-if="report.records.length" :open="report.conflicts > 0">
          <summary>Lihat referensi catatan ({{ report.records.length }})</summary>
          <WorkspaceDataTable directory caption="Referensi catatan yang diperiksa" :headers="['Jenis data','Referensi','Hasil pemeriksaan']">
            <tr v-for="r in report.records" :key="r.table + r.key"><td data-label="Jenis data">{{ tableLabels[r.table] ?? r.table }}</td><td data-label="Referensi" class="reference">{{ r.key }}</td><td data-label="Hasil">{{ statuses[r.status] }}<p v-if="r.reason">{{ r.reason }}</p></td></tr>
          </WorkspaceDataTable>
          <small v-if="report.records.length < report.missing + report.unchanged + report.conflicts">Referensi yang ditampilkan terbatas pada {{ report.records.length }} catatan. Jumlah pada ringkasan mencakup seluruh berkas.</small>
        </details>
        <p v-if="report.conflicts">Ada catatan dengan referensi yang sama tetapi isinya berbeda. Tinjau catatan tersebut bersama operator sebelum memulihkan berkas ini.</p>
        <p v-else-if="!report.missing">Seluruh catatan dalam cadangan sudah tersedia.</p>
        <template v-else-if="report.can_restore">
          <label class="confirm"><input v-model="confirmed" type="checkbox"> Saya ingin menambahkan {{ report.missing }} catatan yang belum ada ke usaha ini.</label>
          <button class="btn" type="button" :disabled="!confirmed" @click="run('restore')">Pulihkan data yang belum ada</button>
        </template>
      </section>
    </fieldset>
  </details>
</template>
<style scoped>
.backup { margin-block: 1rem; border: 1px solid var(--line); border-radius: .75rem; padding: .65rem 1rem; }
summary { cursor: pointer; font-weight: 650; padding-block: .65rem; }
fieldset { border: 0; margin: 0; padding: 0 0 1rem; min-width: 0; }
.confirm { display: flex; align-items: center; gap: .6rem; margin-block: 1rem; }
.checkpoint { margin-block: 1rem; border-radius: .75rem; padding: 1rem; background: var(--wash); }
.checkpoint h3 { margin-top: 0; }
.backup :is(input,select) { min-width: 0; max-width: 100%; }
.reference { overflow-wrap: anywhere; }
</style>
