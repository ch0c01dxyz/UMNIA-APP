<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'
import { collectionDate, scheduleLabel } from '~/lib/collectionSchedule'

definePageMeta({ key: route => route.path })
useHead({ title: 'Profil pelanggan — UMNIA' })

const states = { draft: 'Draf', priced: 'Menunggu serah terima', out: 'Sedang disewa', returned: 'Dikembalikan', damaged: 'Kembali rusak', lost: 'Dilaporkan hilang' }
const methods = { cash: 'Tunai', transfer: 'Transfer', deposit: 'Deposit' }
const labels = { profile: 'Sewa', payments: 'Pembayaran', deposit: 'Deposit', collections: 'Penagihan' }
type Section = keyof typeof labels
type Schedule = { follow_up: string | null, promised_on: string | null }
type Rental = Schedule & {
  id: string, item: string, serial: string | null, status: keyof typeof states, starts_at: string, ends_at: string,
  recovered_at: string | null, pending: boolean, currency: string | null, total_minor: string, paid_minor: string,
  outstanding_minor: string, late_minor: string, damage_minor: string, loss_minor: string, reduction_minor: string, exchange_minor: string
}
type Transaction = { id: string, rental_contract_id: string, at_time: string, item: string,
  amount_minor: string, currency: string, method: keyof typeof methods, reversed_at: string | null }
type Contact = Schedule & { rental_contract_id: string, item: string, note: string, at_time: string }
type Summary = { contracts: number, active: number, due_minor: string, matured_minor: string, other_currencies: number }
type ResponseData<T> = { name: string, balance_minor: string, today: string, rental: boolean, finance: boolean, data: T }
type Profile = ResponseData<{ summary: Summary, rows: Rental[] } | null> & {
  can_manage: boolean, contact: { whatsapp: string, email: string, address: string, revision: string } | null
}
type History<T> = ResponseData<{ has_more: boolean, rows: T[] }>

const route = useRoute()
const session = useNuxtApp().$session
const ws = String(route.params.id)
const customer = String(route.params.customer)
const path = route.path
const root = '/workspaces/' + ws
const api = '/api' + root + '/customers/' + customer + '/'
const profile = ref<Profile>()
const section = ref<Section>('profile')
const payments = ref<Transaction[]>([])
const contacts = ref<Contact[]>([])
const page = ref(1)
const more = ref(false)
const busy = ref(false)
const error = ref('')
const summary = computed(() => profile.value?.data?.summary)
const money = (value: string, currency = 'IDR') => formatRateAmount(value, currency)
const time = (value: string) => new Date(value).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Jakarta' }) + ' WIB'
const sections = computed<Section[]>(() => profile.value?.finance
  ? ['profile', 'payments', 'deposit', 'collections'] : profile.value?.rental ? ['profile', 'deposit'] : ['deposit'])
let generation = 0
onBeforeUnmount(() => { generation++ })

async function load(target: Section = 'profile', n = 1) {
  const id = ++generation
  busy.value = true
  error.value = ''
  more.value = false
  payments.value = []
  contacts.value = []
  page.value = n
  section.value = target
  if (!session?.token.value || !session.subjectId.value) return redirectToLogin(session, path)
  try {
    const result = await apiFetch<Profile>(session, api + 'profile?page=' + (target === 'profile' ? n : 1))
    if (generation !== id) return
    profile.value = result.data
    if (!sections.value.includes(target)) section.value = sections.value[0]
    if (section.value === 'profile') {
      more.value = !!summary.value && summary.value.contracts > n * 10
    } else if (section.value === 'payments') {
      const { data } = await apiFetch<History<Transaction>>(session, api + 'payments?page=' + n)
      if (generation !== id) return
      payments.value = data.data.rows
      more.value = data.data.has_more
    } else if (section.value === 'collections') {
      const { data } = await apiFetch<History<Contact>>(session, api + 'collections?page=' + n)
      if (generation !== id) return
      contacts.value = data.data.rows
      more.value = data.data.has_more
    }
  } catch (e) {
    if (id !== generation) return
    profile.value = undefined
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, path)
    error.value = e instanceof ApiError ? e.message : 'Profil belum dapat dimuat. Periksa koneksi dan coba lagi.'
  } finally {
    if (generation === id) busy.value = false
  }
}
watch([() => session?.token.value, () => session?.subjectId.value], () => {
  profile.value = undefined
  load()
}, { flush: 'sync' })
onMounted(() => load())
</script>

<template>
  <main id="konten" class="page customer" :aria-busy="busy">
    <NuxtLink :to="root + '/customers'">← Daftar pelanggan</NuxtLink>
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div><small>Profil pelanggan</small><h1>{{ profile?.name || 'Pelanggan' }}</h1></div>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load()">Muat ulang profil</button>
    </header>
    <p v-if="error" role="alert" class="alert">{{ error }}</p>
    <template v-if="profile">
      <section class="metrics" aria-label="Ringkasan pelanggan">
        <div><span>Saldo deposit</span><strong>{{ money(profile.balance_minor) }}</strong><small>Terpisah dari tagihan</small></div>
        <div v-if="summary"><span>Sedang disewa</span><strong>{{ summary.active }} barang</strong><small>{{ summary.contracts }} catatan termasuk draf</small></div>
        <template v-if="summary && profile.finance">
          <div><span>Piutang sewa</span><strong>{{ money(summary.due_minor) }}</strong><small>Sejak barang diserahkan</small></div>
          <div :class="{ due: summary.matured_minor !== '0' }"><span>Sudah jatuh tempo</span><strong>{{ money(summary.matured_minor) }}</strong><small>Bagian dari piutang</small></div>
        </template>
      </section>
      <CustomerContact v-if="profile.can_manage && !busy" :contact="profile.contact" :endpoint="api + 'contact'"
        @saved="profile.contact = $event" />
      <p v-if="summary?.other_currencies">Ringkasan uang hanya mencakup rupiah. Lihat mata uang lain pada setiap sewa.</p>
      <p v-if="!profile.finance" class="muted">Rincian pembayaran dan penagihan memerlukan akses pengelola data serta Persewaan dan Keuangan aktif.</p>
      <nav v-if="sections.length > 1" aria-label="Bagian profil pelanggan" class="flex flex-wrap gap-2">
        <button v-for="key in sections" :key="key" type="button" class="btn" :class="{ 'btn-secondary': section !== key }"
          :aria-pressed="section === key" :disabled="busy" @click="load(key)">{{ labels[key] }}</button>
      </nav>
    </template>
    <p v-if="busy" role="status">Memuat data pelanggan…</p>
    <template v-else-if="profile">
      <CustomerDepositHistory v-if="section === 'deposit'" :workspace="ws" :customer="customer" :name="profile.name" embedded :allow-payment-links="profile.finance" />
      <section v-else class="card records">
        <template v-if="section === 'profile' && profile.data">
          <h2>Riwayat sewa</h2>
          <p v-if="!profile.data.rows.length">Belum ada sewa untuk pelanggan ini.</p>
          <WorkspaceDataTable v-else directory caption="Sewa terbaru dan status barang" :headers="profile.finance ? ['Barang', 'Periode sewa', 'Tagihan dan denda', 'Pembayaran'] : ['Barang', 'Periode sewa']">
            <tr v-for="row in profile.data.rows" :key="row.id">
              <td data-label="Barang">
                <strong>{{ row.item }}</strong>
                <small v-if="row.serial">Unit {{ row.serial }}</small>
                <small>{{ states[row.status] }}</small>
                <small v-if="row.recovered_at">Dipulihkan {{ time(row.recovered_at) }}</small>
              </td>
              <td data-label="Periode sewa">
                {{ time(row.starts_at) }}<small>sampai {{ time(row.ends_at) }}</small>
                <NuxtLink :to="root + (row.status === 'draft' ? '/rental-prices/' : '/rental-custody/') + row.id">{{ row.status === 'draft' ? 'Lihat harga' : 'Serah terima' }}</NuxtLink>
              </td>
              <td v-if="profile.finance" data-label="Tagihan dan denda">
                <template v-if="row.currency">
                  <strong>{{ money(row.total_minor, row.currency) }}</strong>
                  <small v-if="row.late_minor !== '0'">Terlambat +{{ money(row.late_minor, row.currency) }}</small>
                  <small v-if="row.damage_minor !== '0'">Kerusakan +{{ money(row.damage_minor, row.currency) }}</small>
                  <small v-if="row.loss_minor !== '0'">Kehilangan +{{ money(row.loss_minor, row.currency) }}</small>
                  <small v-if="row.exchange_minor !== '0'">Tukar barang −{{ money(row.exchange_minor, row.currency) }}</small>
                  <small v-if="row.reduction_minor !== '0'">Pengurangan −{{ money(row.reduction_minor, row.currency) }}</small>
                </template>
                <span v-else>Harga belum disetujui</span>
              </td>
              <td v-if="profile.finance" data-label="Pembayaran">
                <template v-if="row.currency">
                  <small>Dibayar {{ money(row.paid_minor, row.currency) }}</small>
                  <strong>{{ row.outstanding_minor === '0' ? 'Lunas' : 'Sisa ' + money(row.outstanding_minor, row.currency) }}</strong>
                  <small v-if="row.pending">Menunggu persetujuan</small>
                  <template v-else>
                    <small v-if="row.follow_up">{{ scheduleLabel(row.follow_up, profile.today) }}</small>
                    <small v-if="row.promised_on">{{ scheduleLabel(row.promised_on, profile.today, true) }}</small>
                  </template>
                  <NuxtLink :to="root + '/rental-payments/' + row.id">Buka pembayaran</NuxtLink>
                </template>
                <span v-else>—</span>
              </td>
            </tr>
          </WorkspaceDataTable>
        </template>
        <template v-else-if="section === 'payments'">
          <h2>Riwayat pembayaran</h2>
          <p v-if="!payments.length">Belum ada pembayaran yang disetujui.</p>
          <WorkspaceDataTable v-else directory caption="Pembayaran sewa dan pembatalan" :headers="['Barang', 'Disetujui', 'Metode', 'Jumlah', 'Status']">
            <tr v-for="row in payments" :key="row.id">
              <td data-label="Barang"><NuxtLink :to="root + '/rental-payments/' + row.rental_contract_id">{{ row.item }}</NuxtLink></td>
              <td data-label="Disetujui">{{ time(row.at_time) }}</td>
              <td data-label="Metode">{{ methods[row.method] }}</td>
              <td data-label="Jumlah">{{ money(row.amount_minor, row.currency) }}</td>
              <td data-label="Status">{{ row.reversed_at ? 'Dibatalkan ' + time(row.reversed_at) : 'Disetujui' }}</td>
            </tr>
          </WorkspaceDataTable>
        </template>
        <template v-else>
          <h2>Riwayat penagihan</h2>
          <p v-if="!contacts.length">Belum ada catatan penagihan.</p>
          <WorkspaceDataTable v-else directory caption="Jadwal sesuai catatan pada saat itu" :headers="['Barang', 'Waktu', 'Catatan internal', 'Jadwal saat dicatat']">
            <tr v-for="(row,i) in contacts" :key="i">
              <td data-label="Barang"><NuxtLink :to="root + '/rental-payments/' + row.rental_contract_id">{{ row.item }}</NuxtLink></td>
              <td data-label="Waktu">{{ time(row.at_time) }}</td>
              <td data-label="Catatan internal" class="whitespace-pre-wrap">{{ row.note }}</td>
              <td data-label="Jadwal saat dicatat">
                <small v-if="row.follow_up">Hubungi {{ collectionDate(row.follow_up) }}</small>
                <small v-if="row.promised_on">Janji bayar {{ collectionDate(row.promised_on) }}</small>
                <span v-if="!row.follow_up && !row.promised_on">—</span>
              </td>
            </tr>
          </WorkspaceDataTable>
        </template>
        <nav v-if="page > 1 || more" class="flex flex-wrap items-center gap-3" aria-label="Halaman riwayat pelanggan">
          <button class="btn btn-secondary" :disabled="page === 1" @click="load(section,page-1)">Sebelumnya</button>
          <span>Halaman {{ page }}</span>
          <button class="btn btn-secondary" :disabled="!more" @click="load(section,page+1)">Berikutnya</button>
        </nav>
      </section>
    </template>
  </main>
</template>

<style scoped>
.customer,.records { display:grid; gap:1.1rem; grid-template-columns:minmax(0,1fr); overflow-wrap:anywhere; font-variant-numeric:tabular-nums }
.metrics { display:grid; gap:.75rem; grid-template-columns:repeat(2,minmax(0,1fr)) }
.metrics div { display:grid; gap:.4rem; padding:1rem; background:var(--surface); border:1px solid var(--line); border-radius:1rem }
.metrics strong { font-size:clamp(1.2rem,2vw,1.5rem) }
.metrics .due { border-color:var(--link); color:var(--link) }
.metrics div:only-child { grid-column:1/-1 }
.customer button[aria-pressed="true"] { color:var(--on-action); background:var(--action) }
@media (min-width:70rem) { .metrics { grid-template-columns:repeat(auto-fit,minmax(11rem,1fr)) } }
@media (max-width:44rem) {
  .metrics div { padding:.7rem; gap:.25rem }
  .metrics strong { font-size:1rem }
  .metrics small,.metrics span { font-size:.82rem }
  .records td > * { grid-column:2 }
}
small { display:block; color:var(--muted); font-size:.9rem }
td a { display:inline-block; padding:.4rem 0 }
</style>
