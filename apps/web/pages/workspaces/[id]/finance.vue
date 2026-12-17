<script setup lang="ts">
import { apiFetch, ApiError, loginUrl } from '~/lib/api'

definePageMeta({ key: route => route.path })
useHead({ title: 'Laba rugi & pengeluaran — UMNIA' })
interface Entry { id: string, reason: string, amount_minor: string, recorded_at: string, reversed: boolean, reverses_id: string | null }
interface Report { income_minor: string, expense_minor: string, net_minor: string, entries: number, records: Entry[] }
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
const amount = ref('')
const reason = ref('')
const target = ref<Entry | null>(null)
const review = ref(false)
const form = ref<HTMLElement>()
const money = (v: string) => 'Rp' + BigInt(v).toLocaleString('id-ID') + ',00'
const date = (v: string) => new Date(v).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Jakarta' }) + ' WIB'
let key = ''
let generation = 0
function reset() {
  target.value = null
  review.value = false
  amount.value = reason.value = key = ''
}
async function load(n = 1) {
  const seq = ++generation
  error.value = ''
  result.value = null
  page.value = n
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
  notice.value = error.value = ''
  form.value?.focus()
}
function prepare() {
  if (!reason.value.trim() || (!target.value && !/^[1-9]\d{0,17}$/.test(amount.value))) {
    error.value = 'Isi keterangan dan nominal rupiah bulat lebih dari nol.'
    return
  }
  error.value = notice.value = ''
  key = crypto.randomUUID()
  review.value = true
}
async function save() {
  if (!review.value || saving.value || !key) return
  const seq = generation
  saving.value = true
  error.value = ''
  try {
    const { data } = await apiFetch<{id:string}>(session, path + 'expenses', {
      method: 'POST', idempotencyKey: key,
      body: { reason: reason.value.trim(), ...(target.value ? { reverses_id: target.value.id } : { amount_minor: amount.value }) }
    })
    if (!data?.id) throw new Error()
    if (seq !== generation) return
    notice.value = target.value ? 'Koreksi tercatat. Catatan awal tetap tersimpan.' : 'Pengeluaran tersimpan.'
    reset()
    month.value = currentMonth()
    await load()
  } catch (e) {
    if (seq === generation) error.value = e instanceof ApiError && e.status < 500 ? e.message : 'Penyimpanan belum terkonfirmasi. Tekan Simpan lagi untuk memeriksa tanpa mencatat dua kali.'
  } finally {
    saving.value = false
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
onBeforeUnmount(() => { generation++ })
</script>

<template>
  <main id="konten" class="page finance">
    <NuxtLink :to="'/workspaces/' + ws + '/modules'">← Fitur Usaha</NuxtLink>
    <header class="flex flex-wrap items-end justify-between gap-3">
      <div><p class="kicker">Keuangan Sederhana</p><h1>Laba rugi &amp; pengeluaran</h1></div>
      <label>Bulan laporan<input v-model="month" type="month" required :disabled="saving || review || !!target" @change="notice = ''; load()"></label>
    </header>
    <p class="muted">Pembayaran sewa yang dikonfirmasi dikurangi pengeluaran tercatat, dalam rupiah. Kembalian, deposit dan tagihan yang belum dibayar tidak dihitung. Koreksi masuk pada bulan pencatatan (WIB).</p>
    <p v-if="loading" role="status">Memuat laporan…</p>
    <p v-if="notice" class="ok" role="status">{{ notice }}</p>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
    <button v-if="!result && !loading" class="btn" @click="load()">Muat ulang</button>
    <template v-if="result">
      <section class="grid gap-3 lg:grid-cols-3" aria-label="Hasil bulan ini">
        <div class="card"><span>Penerimaan sewa</span><strong>{{ money(result.income_minor) }}</strong></div>
        <div class="card"><span>Pengeluaran bersih</span><strong>{{ money(result.expense_minor) }}</strong></div>
        <div class="card balance"><span>{{ result.net_minor.startsWith('-') ? 'Rugi' : 'Laba' }} berbasis kas</span><strong>{{ money(result.net_minor) }}</strong></div>
      </section>
      <form ref="form" tabindex="-1" class="card" @submit.prevent="review ? save() : prepare()">
        <h2>{{ target ? 'Koreksi pengeluaran' : 'Catat pengeluaran' }}</h2>
        <p v-if="target">Batalkan seluruh biaya “{{ target.reason }}” sebesar {{ money(target.amount_minor) }} dari {{ date(target.recorded_at) }}. Jika nominal salah, catat kembali jumlah yang benar setelah koreksi.</p>
        <p class="muted">Disimpan dengan tanggal hari ini (WIB), termasuk ketika Anda melihat laporan bulan lain.</p>
        <div v-if="!review" class="fields">
          <label v-if="!target">Jumlah (Rp)<input v-model.trim="amount" inputmode="numeric" pattern="[1-9][0-9]{0,17}" maxlength="18" required placeholder="Contoh 25000"><small v-if="/^[1-9]\d*$/.test(amount)">{{ money(amount) }}</small></label>
          <label>{{ target ? 'Alasan koreksi' : 'Keterangan' }}<input v-model="reason" maxlength="300" required :placeholder="target ? 'Misalnya tercatat dua kali' : 'Misalnya ongkos kirim'"></label>
        </div>
        <p v-else><b>{{ target ? 'Alasan koreksi' : money(amount) }}</b> · {{ reason }}</p>
        <div class="flex flex-wrap gap-3">
          <button class="btn" type="submit" :disabled="saving">{{ saving ? 'Menyimpan…' : review ? 'Simpan' : 'Periksa dulu' }}</button>
          <button v-if="review || target" type="button" class="btn btn-secondary" :disabled="saving" @click="reset(); error = ''">Batal</button>
        </div>
      </form>
      <section class="card">
        <h2>Riwayat pengeluaran · {{ result.entries }}</h2>
        <p v-if="!result.entries">Belum ada pengeluaran atau koreksi pada bulan ini.</p>
        <table v-else>
          <thead><tr><th>Waktu</th><th>Keterangan</th><th>Jumlah</th><th>Tindakan</th></tr></thead>
          <tbody><tr v-for="row in result.records" :key="row.id">
            <td>{{ date(row.recorded_at) }}</td><td>{{ row.reason }}</td><td>{{ money(row.amount_minor) }}</td>
            <td><span v-if="row.reverses_id">Koreksi</span><span v-else-if="row.reversed">Sudah dikoreksi</span>
              <button v-else type="button" class="btn btn-secondary" :disabled="saving || review || !!target || !!amount || !!reason" @click="correct(row)">Koreksi</button></td>
          </tr></tbody>
        </table>
        <nav v-if="result.entries > 20" aria-label="Halaman riwayat" class="flex flex-wrap items-center gap-3">
          <button class="btn btn-secondary" :disabled="page === 1 || review || !!target" @click="load(page - 1)">Sebelumnya</button>
          <span>Halaman {{ page }}</span>
          <button class="btn btn-secondary" :disabled="page * 20 >= result.entries || review || !!target" @click="load(page + 1)">Berikutnya</button>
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
.balance { border-top:3px solid var(--color-orange-500) }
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
