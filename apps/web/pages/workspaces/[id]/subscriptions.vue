<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

useHead({ title: 'Langganan modul — UMNIA' })
type Line = { module:string, price:number, owned:boolean, amount:number }
type Plan = { trial_days?:number, items?:string, id: string, label: string, module: string, price: number, duration: number, unit: string, tier: string }
type Quote = { lines?:Line[], previous?: string, credit?: number, carried?: number, applied?: number, remaining?: number, quote_until?: string, revision: string, amount: number, valid_from: string, valid_until: string, module: string, destination: string, code: string }
type Receipt = Pick<Quote,'lines'|'amount'|'valid_from'|'valid_until'|'module'|'destination'|'code'> & { reference: string, paid_at: string, replaced?: boolean, applied?: string, remaining?: string }
type Catalog = {
  finance_credit?: number, plans: Plan[], more: boolean, vip: string,
  channels: { id: string, label: string, kind: string }[],
  discounts: { id: string, label: string, percent: number, module: string }[],
  receipts: Receipt[], pending: { lines?:Line[], quote_until?: string, id: string, module: string, amount: number, reference: string, created_at: string, status: string }[],
  trials?: { module:string, valid_until:string }[]
  expiries: { module: string, valid_until: string }[]
}
const labels: Record<string,string> = { 'bundle.basic':'Paket gabungan', 'rental.basic':'Persewaan sederhana', 'finance.basic':'Keuangan sederhana', 'finance.advanced':'Keuangan Lengkap', 'inventory.basic':'Stok sederhana' }
const units: Record<string,string> = { day:'hari', week:'minggu', month:'bulan', year:'tahun' }
const states: Record<string,string> = { pending:'Menunggu pemeriksaan', approved:'Disetujui', rejected:'Ditolak', cancelled:'Dibatalkan' }
const money = (v: number) => formatRateAmount(String(v),'IDR')
const wib = new Intl.DateTimeFormat('id-ID', { timeZone:'Asia/Jakarta', dateStyle:'long', timeStyle:'short' })
const date = (v: string) => wib.format(new Date(v)) + ' WIB'
function expiry(value: string) {
  const left = Date.parse(value) - Date.now()
  return left <= 0 ? 'Sudah berakhir' : left <= 7*86400000 ? 'Segera berakhir' : 'Berlaku hingga'
}
const route = useRoute()
const session = useNuxtApp().$session
const base = computed(() => '/workspaces/' + route.params.id)
const api = computed(() => '/api' + base.value + '/subscriptions')
const name = ref('')
const catalog = ref<Catalog>()
const page = ref(1)
const busy = ref(false)
const error = ref('')
const success = ref('')
const id = ref('')
const channel = ref('')
const vip = ref(false)
const plans = computed(() => catalog.value?.plans.filter(p => Boolean(p.tier) === vip.value))
const promo = ref('')
const voucher = ref('')
const reference = ref('')
const quote = ref<Quote>()
const consent = ref(false)
const covered = computed(() => quote.value?.amount === 0 && Boolean(quote.value.previous || quote.value.applied))
const plan = computed(() => catalog.value?.plans.find(p => p.id === id.value))
const discounts = computed(() => catalog.value?.discounts.filter(d => !d.module || d.module === plan.value?.module))
let generation = 0
const trial = ref<Plan>()
const trials = computed(() => catalog.value?.plans.filter(p => p.trial_days && p.trial_days > 0) || [])
async function startTrial() {
  if (busy.value || !trial.value) return
  const current = generation
  busy.value = true
  error.value = success.value = ''
  try {
    await apiFetch(session,api.value+'/trial',{method:'POST',body:{id:trial.value.id}})
    if (current === generation) await load(1,'Masa coba dimulai. Buka Fitur dan aktifkan modul untuk menggunakannya.')
  } catch (e) {
    if (current === generation) {
      trial.value = undefined
      if (e instanceof ApiError && e.status === 409) error.value = 'Masa coba tidak tersedia lagi. Muat ulang untuk memeriksa akses Usaha.'
      else handle(e)
    }
  } finally { if (current === generation) busy.value = false }
}
function clearQuote() {
  consent.value = false
  paper.value = undefined
  quote.value = undefined
  reference.value = error.value = success.value = ''
}
function handle(e: unknown) {
  if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.path)
  if (e instanceof ApiError && e.status === 403) {
    catalog.value = undefined
    error.value = 'Hanya Pemilik Usaha yang dapat melihat langganan.'
  } else if (e instanceof ApiError && e.status === 409 && plan.value?.items) {
    error.value = 'Paket tidak dapat ditagihkan. Periksa modul yang sudah dimiliki dan pengajuan yang masih menunggu. Muat ulang sebelum membayar.'
  } else if (e instanceof ApiError && e.status === 409) {
    error.value = 'Periksa riwayat. Jika bukti masih menunggu pemeriksaan, jangan bayar lagi. Jika tidak, periksa paket, promo, masa berlaku tagihan, dan nomor bukti.'
  } else error.value = 'Layanan langganan belum tersedia. Muat ulang dan periksa riwayat sebelum mengirim bukti lagi.'
}
async function load(target = 1, notice = '') {
  const current = ++generation
  clearQuote()
  trial.value = undefined
  success.value = notice
  vip.value = false
  id.value = channel.value = promo.value = voucher.value = ''
  catalog.value = undefined
  busy.value = true
  try {
    const [info, list] = await Promise.all([
      apiFetch<{name:string}>(session,'/api' + base.value),
      apiFetch<Catalog>(session,api.value+'?page='+target)
    ])
    if (current !== generation) return
    name.value = info.data.name
    catalog.value = list.data
    page.value = target
  } catch (e) {
    if (current === generation) handle(e)
  } finally { if (current === generation) busy.value = false }
}
onMounted(() => watch([base, () => session.token.value], () => {
  name.value = ''
  if (!session.token.value) { generation++; catalog.value = undefined; return redirectToLogin(session,route.path) }
  void load()
}, { immediate:true }))
onBeforeUnmount(() => { generation++ })

async function cancel(orderId: string) {
  if (busy.value || !window.confirm('Batalkan pengajuan ini? Jika sudah membayar, hubungi Admin terlebih dahulu. Pembatalan tidak mengembalikan uang secara otomatis.')) return
  const current = generation
  busy.value = true
  clearQuote()
  try {
    await apiFetch(session,api.value+'/cancel',{method:'POST',body:{id:orderId}})
    if (current === generation) await load(1,'Pengajuan dibatalkan. Edisi dan kredit tetap sama.')
  } catch (e) {
    if (current === generation) handle(e)
  } finally { if (current === generation) busy.value = false }
}

async function submit() {
  if (busy.value || !plan.value || !channel.value) return
  const current = generation
  const code = voucher.value.trim().toUpperCase()
  const offer = promo.value === 'voucher' ? (code ? { voucher:code } : {}) : promo.value ? { discount:promo.value } : {}
  const body = { id:id.value, channel:channel.value, ...offer }
  busy.value = true
  error.value = success.value = ''
  try {
    trial.value = undefined
    if (!quote.value) {
      const { data } = await apiFetch<Quote>(session,api.value+'/quote',{method:'POST', body})
      if (current === generation) {
        quote.value = data
        if (covered.value) reference.value = 'KREDIT-' + crypto.randomUUID()
      }
      return
    }
    if (quote.value.previous && !consent.value) return
    const change = Boolean(quote.value.previous)
    const { data } = await apiFetch<{status:string}>(session,api.value+'/checkout',{method:'POST',
      body:{...body,revision:quote.value.revision, amount:String(quote.value.amount), reference:reference.value.trim().toUpperCase()}})
    if (current === generation) await load(1,(change ? 'Perubahan edisi diajukan. ' : 'Bukti diterima. ') + (states[data.status] || 'Periksa status di riwayat') + '.')
  } catch (e) {
    if (current === generation) { clearQuote(); handle(e) }
  } finally { if (current === generation) busy.value = false }
}
const paper = ref<Receipt>()
async function printDocument(receipt?: Receipt) {
  paper.value = receipt
  await nextTick()
  window.print()
}
</script>

<template>
  <main id="konten" class="page subscriptions">
    <nav class="page-nav"><NuxtLink :to="base + '/modules'">Kembali ke Fitur</NuxtLink></nav>
    <div class="heading">
      <h1>Langganan modul</h1>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load()">Muat ulang</button>
    </div>
    <p v-if="name">{{ name }} <strong v-if="catalog?.vip"> · VIP {{ catalog.vip }}</strong></p>
    <p v-if="success" class="note" role="status">{{ success }}</p>
    <p v-if="busy" role="status">Memproses langganan…</p>
    <p v-if="error" class="alert" role="alert">{{ error }}</p>
    <template v-if="catalog">
      <p v-if="catalog.finance_credit" class="bill">Kredit langganan Keuangan <strong>{{ money(catalog.finance_credit) }}</strong>. Saldo ini otomatis mengurangi tagihan Keuangan berikutnya.</p>
      <section v-if="trials.length || catalog.trials?.length" class="card">
        <h2>Coba gratis</h2>
        <p>Satu kali per Usaha untuk setiap modul, sebelum berlangganan. Setelah masa coba habis, akses berhenti tanpa tagihan otomatis.</p>
        <p v-for="x in catalog.trials" :key="x.module"><strong>{{ labels[x.module] }}</strong> · Gratis hingga {{ date(x.valid_until) }}. <NuxtLink :to="base + '/modules'">Buka Fitur</NuxtLink></p>
        <div v-for="p in trials" :key="p.id" class="bill">
          <div class="heading">
            <strong>{{ labels[p.module] }} · {{ p.label }} {{ p.tier }}</strong>
            <button type="button" class="btn btn-secondary" :disabled="busy" @click="clearQuote(); trial=p">Coba {{ p.trial_days }} hari</button>
          </div>
          <template v-if="trial?.id === p.id">
            <p role="status">Mulai {{ p.trial_days }} hari gratis untuk {{ name }} sekarang? Waktu mulai dihitung saat Anda mengonfirmasi.</p>
            <div class="heading">
              <button type="button" class="btn" :disabled="busy" @click="startTrial">Mulai masa coba</button>
              <button type="button" class="btn btn-secondary" :disabled="busy" @click="trial=undefined">Batal</button>
            </div>
          </template>
        </div>
      </section>
      <section v-if="catalog.expiries.length" class="card">
        <h2>Masa aktif</h2>
        <p v-for="x in catalog.expiries" :key="x.module"><b>{{ labels[x.module] || x.module }}</b> · {{ expiry(x.valid_until) }} {{ date(x.valid_until) }}</p>
        <p>Untuk memperpanjang, pilih paket modul yang sama. Sisa waktu tetap dihitung.</p>
      </section>
      <form class="card" @submit.prevent="submit">
        <h2>Pilih paket</h2>
        <p v-if="!catalog.plans.length" class="note">Tidak ada paket yang tersedia di halaman ini.</p>
        <p v-else-if="!catalog.channels.length" class="note">Metode pembayaran belum tersedia. Hubungi pengelola UMNIA.</p>
        <fieldset v-else :disabled="busy">
          <p>Tarif normal berlaku jika Anda melewati pilihan harga VIP, diskon, dan voucher.</p>
          <label v-if="catalog.vip"><input v-model="vip" type="checkbox" @change="id = promo = voucher = ''; clearQuote()"> Gunakan harga VIP {{ catalog.vip }} (opsional)</label>
          <p v-if="!plans?.length" role="status">Tidak ada paket {{ vip ? 'VIP' : 'normal' }} di halaman ini. Coba halaman lain atau ubah pilihan tarif.</p>
          <div class="field">
            <label for="plan">Paket langganan</label>
            <select id="plan" v-model="id" required @change="promo = voucher = ''; clearQuote()">
              <option value="" disabled>Pilih modul dan masa sewa</option>
              <option v-for="p in plans" :key="p.id" :value="p.id">{{ labels[p.module] || p.module }} · {{ p.label }} {{ p.tier }} · {{ p.items ? 'maksimal ' : '' }}{{ money(p.price) }} / {{ p.duration }} {{ units[p.unit] }}</option>
            </select>
          </div>
          <p v-if="plan?.items" class="hint">Hanya modul yang belum dimiliki yang ditagih. Periksa rincian sebelum membayar.</p>
          <div class="pair">
            <div class="field">
              <label for="method">Metode pembayaran</label>
              <select id="method" v-model="channel" required @change="clearQuote">
                <option value="" disabled>Pilih metode</option>
                <option v-for="c in catalog.channels" :key="c.id" :value="c.id">{{ c.kind === 'qris' ? 'QRIS' : 'Transfer bank' }} · {{ c.label }}</option>
              </select>
            </div>
            <div class="field">
              <label for="promo">Potongan harga (opsional)</label>
              <select id="promo" v-model="promo" @change="clearQuote">
                <option value="">Tanpa potongan</option>
                <option v-for="d in discounts" :key="d.id" :value="d.id">{{ d.label }} · {{ d.percent }}%</option>
                <option value="voucher">Gunakan voucher</option>
              </select>
            </div>
          </div>
          <div v-if="promo === 'voucher'" class="field"><label for="voucher">Kode voucher (opsional)</label><input id="voucher" v-model="voucher" maxlength="32" pattern="\s*|[a-zA-Z0-9_\x2d]{2,32}" @input="clearQuote"></div>
          <button v-if="!quote" class="btn" type="submit">Periksa tagihan</button>
          <template v-else-if="plan">
            <article class="bill" :class="{ printable: !paper }">
              <h3>Tagihan UMNIA · {{ name }}</h3>
              <p>{{ labels[quote.module] || quote.module }} · {{ quote.code }} · {{ plan.duration }} {{ units[plan.unit] }}</p>
              <template v-if="quote.lines">
                <div v-for="line in quote.lines" :key="line.module" class="heading">
                  <span>{{ labels[line.module] }} · {{ line.owned ? 'Sudah dimiliki' : 'Modul baru' }}</span>
                  <strong>{{ money(line.amount) }}</strong>
                </div>
                <p>Harga di atas sudah memperhitungkan potongan dan kredit yang berlaku.</p>
              </template>
              <p v-else>Harga {{ plan.tier ? "VIP " + plan.tier : "normal" }} {{ money(plan.price) }} · Potongan {{ money(plan.price - quote.amount - (quote.applied || 0)) }}</p>
              <template v-if="quote.previous || quote.applied">
                <p v-if="quote.previous">Dari {{ labels[quote.previous] }} ke {{ labels[quote.module] }}. Edisi berubah segera setelah Admin menyetujui.</p>
                <p v-if="quote.previous === 'finance.advanced'">Rincian jurnal disembunyikan sampai Keuangan Lengkap aktif lagi. Catatan buku kas tetap tersedia.</p>
                <dl>
                  <div v-if="quote.previous"><dt>Nilai sisa masa aktif</dt><dd>{{ money(quote.credit || 0) }}</dd></div>
                  <div><dt>Kredit sebelumnya</dt><dd>{{ money(quote.carried || 0) }}</dd></div>
                  <div><dt>Kredit yang dipakai</dt><dd>{{ money(quote.applied || 0) }}</dd></div>
                  <div><dt>Kredit untuk periode berikutnya</dt><dd>{{ money(quote.remaining || 0) }}</dd></div>
                </dl>
                <p v-if="quote.quote_until">Admin perlu menyetujui sebelum {{ date(quote.quote_until) }}. Jika waktu habis, hubungi Admin sebelum membayar lagi.</p>
              </template>
              <strong>Total tagihan {{ money(quote.amount) }}</strong>
              <p>Perkiraan masa aktif {{ date(quote.valid_from) }} hingga {{ date(quote.valid_until) }}.</p>
              <p v-if="quote.amount">Tujuan pembayaran <b>{{ quote.destination }}</b></p>
              <p>Menunggu verifikasi Admin. UMNIA tidak memotong saldo secara otomatis.</p>
            </article>
            <button class="btn btn-secondary" type="button" @click="printDocument()">Cetak tagihan</button>
            <p v-if="covered">Tidak perlu transfer. Nomor pengajuan dibuat otomatis.</p>
            <div v-else class="field">
              <label for="proof">Nomor bukti pembayaran</label>
              <input id="proof" v-model="reference" required minlength="3" maxlength="80" pattern="[a-zA-Z0-9._\x2f\x2d]{3,80}" aria-describedby="proof-hint">
              <p id="proof-hint" class="hint">{{ quote.amount ? 'Setelah membayar, salin nomor referensi dari bank atau QRIS.' : 'Tidak perlu transfer. Minta nomor referensi paket gratis kepada Admin.' }} Gunakan 3–80 huruf, angka, titik, garis bawah, garis miring atau tanda hubung.</p>
            </div>
            <label v-if="quote.previous"><input v-model="consent" type="checkbox" required> Saya setuju mengakhiri edisi lama dan memakai nilai sisanya sesuai rincian di atas.</label>
            <button class="btn" type="submit" :disabled="!!quote.previous && !consent">{{ quote.previous ? 'Ajukan perubahan edisi' : covered ? 'Gunakan kredit' : 'Kirim bukti ke Admin' }}</button>
          </template>
        </fieldset>
      </form>
      <section class="card">
        <h2>Status pesanan</h2>
        <p v-if="!catalog.pending.length">Belum ada pesanan di halaman ini.</p>
        <table v-else>
          <thead><tr><th>Modul</th><th>Diajukan</th><th>Nomor bukti</th><th>Jumlah</th><th>Status</th></tr></thead>
          <tbody><tr v-for="order in catalog.pending" :key="order.id">
            <td data-label="Modul">{{ labels[order.module] || order.module }}<p v-for="line in order.lines" :key="line.module">{{ labels[line.module] }} · {{ money(line.amount) }}</p></td>
            <td data-label="Diajukan">{{ date(order.created_at) }}</td>
            <td data-label="Nomor bukti">{{ order.reference }}</td>
            <td data-label="Jumlah">{{ money(order.amount) }}</td>
            <td data-label="Status"><strong>{{ states[order.status] || 'Periksa dengan Admin' }}</strong>
              <template v-if="order.status === 'pending' && (order.module.startsWith('finance.') || order.lines)">
                <p v-if="order.quote_until">Batas persetujuan {{ date(order.quote_until) }}</p>
                <button class="btn btn-secondary" type="button" :disabled="busy" @click="cancel(order.id)">Batalkan pengajuan</button>
              </template>
            </td>
          </tr></tbody>
        </table>
        <p>Perubahan edisi langsung berlaku setelah disetujui. Untuk pembelian pertama, <NuxtLink :to="base + '/modules'">buka Fitur untuk mengaktifkan modul baru</NuxtLink>. Jika ditolak, hubungi Admin sebelum membayar lagi.</p>
      </section>
      <section class="card">
        <h2>Bukti pembayaran</h2>
        <p v-if="!catalog.receipts.length">Belum ada pembayaran yang disetujui di halaman ini.</p>
        <article v-for="r in catalog.receipts" :key="r.reference" class="bill" :class="{ printable: paper === r }">
          <h3>UMNIA · {{ name }} · {{ r.reference }}</h3>
          <p>{{ labels[r.module] || r.module }} · {{ r.code }} · {{ r.destination }}</p>
          <p v-for="line in r.lines" :key="line.module">{{ labels[line.module] }} · {{ line.owned ? 'Sudah dimiliki' : money(line.amount) }}</p>
          <strong>Lunas {{ money(r.amount) }}</strong> · {{ date(r.paid_at) }}
          <p v-if="r.applied">Kredit terpakai {{ money(Number(r.applied)) }} · Sisa saat itu {{ money(Number(r.remaining)) }}</p>
          <p v-if="r.replaced">Masa aktif Keuangan sudah dialihkan ke edisi lain.</p>
          <p v-else>Berlaku {{ date(r.valid_from) }} hingga {{ date(r.valid_until) }}.</p>
          <button type="button" class="btn btn-secondary" @click="printDocument(r)">Cetak bukti</button>
        </article>
      </section>
      <nav v-if="catalog.more || page > 1" aria-label="Halaman paket dan riwayat" class="heading">
        <button class="btn btn-secondary" :disabled="busy || page === 1" @click="load(page-1)">Sebelumnya</button>
        <span>Halaman {{ page }}</span>
        <button class="btn btn-secondary" :disabled="busy || !catalog.more" @click="load(page+1)">Berikutnya</button>
      </nav>
    </template>
  </main>
</template>

<style scoped>
.subscriptions { overflow-wrap:anywhere; }
.heading { display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:.75rem; }
.card { margin-block:1rem; }
fieldset { border:0; min-width:0; padding:0; margin:0; }
.pair { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr)); gap:0 1rem; }
.field { max-width:none; min-width:0; }
.field select { min-width:0; text-overflow:ellipsis; }
.btn { margin-block-start:1rem; white-space:normal; }
.bill { padding:1rem; margin-top:1rem; border-radius:1rem; background:var(--warm); border-inline-start:4px solid var(--accent); }
.bill dl div { display:flex; justify-content:space-between; flex-wrap:wrap; gap:.25rem; padding-block:.4rem; border-bottom:1px solid var(--line); }
.bill dd { margin:0; font-variant-numeric:tabular-nums; }
.bill strong { font-size:1.25rem; }
table { width:100%; border-collapse:collapse; table-layout:fixed; }
th,td { padding:.75rem; text-align:left; border-bottom:1px solid var(--line); }
th { background:var(--wash); }
@media(max-width:900px) {
  table,tbody,tr,td { display:block; }
  thead { position:absolute; clip-path:inset(50%); }
  td { display:grid; grid-template-columns:38% 1fr; gap:.5rem; }
  td::before { content:attr(data-label); color:var(--muted); }
}
@media print {
  :global(body:has(.subscriptions .printable) *:not(:has(.printable), .printable, .printable *)) { display:none !important; }
  :global(body:has(.subscriptions .printable) *:has(.printable)) { display:block !important; position:static !important; overflow:visible !important; height:auto !important; padding:0 !important; margin:0 !important; }
  .subscriptions .printable, .subscriptions .printable * { visibility:visible !important; color:black; }
  .subscriptions .printable { background:white; }
  .subscriptions .printable button { display:none; }
}
</style>
