<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'
import { calculateTrial, sampleInputs, type RentalScenario, type TrialInputs } from '~/lib/rentalSimulation'

import { moduleLessons, projectBusiness, simulationModules, type SimulationModule } from '~/lib/businessSimulation'
import { decodePaymentSummary } from '~/lib/paymentSummary'

definePageMeta({ key: route => route.path })
useHead({ title: 'Simulasi usaha — UMNIA' })

const route = useRoute()
const path = route.path
const workspaceId = String(route.params.id).toLowerCase()
const dashboard = `/workspaces/${workspaceId}/modules`
const session = useNuxtApp().$session
const ready = ref(false)
const access = ref<'loading' | 'ready' | 'denied' | 'error'>('loading')
const scenario = ref<RentalScenario>('exchange')
const inputs = reactive({ ...sampleInputs })
const result = ref<ReturnType<typeof calculateTrial>>(null)
const runAt = ref('')
const problem = ref('')
const fieldLabels: Record<keyof TrialInputs, string> = {
  original: 'Harga sewa barang awal (Rp)', replacement: 'Harga sewa barang pengganti (Rp)',
  items: 'Jumlah barang', lateDays: 'Hari terlambat per barang',
  dailyFee: 'Denda per barang per hari (Rp)', damage: 'Total kerusakan menurut petugas (Rp)'
}
const fields = computed<(keyof TrialInputs)[]>(() => scenario.value === 'exchange'
  ? ['original', 'replacement'] : ['items', 'lateDays', 'dailyFee', 'damage'])

const activeModules = ref<SimulationModule[]>([])
const chosen = ref<SimulationModule>('rental.basic')
const lesson = computed(() => moduleLessons[chosen.value])
const mode = ref<'forecast' | 'practice'>('forecast')
const days = ref(30)
const quantity = ref(''), unitPrice = ref(''), factor = ref('')
const projection = ref<ReturnType<typeof projectBusiness>>(null)
const estimateError = ref('')
const estimatedAt = ref('')
const reference = ref('')

function resetForecast() {
  ;[quantity.value, unitPrice.value, factor.value] = lesson.value.example
  projection.value = null
  estimateError.value = ''
}
watch(chosen, resetForecast, { flush: 'sync', immediate: true })
watch([days, quantity, unitPrice, factor], () => { projection.value = null; estimateError.value = '' }, { flush: 'sync' })
function forecast() {
  projection.value = projectBusiness(chosen.value, days.value, quantity.value, unitPrice.value, factor.value)
  if (!projection.value) {
    estimateError.value = chosen.value === 'finance.basic' ? 'Isi angka bulat dan persentase 0 sampai 100.' :
      chosen.value === 'rental.basic' ? 'Isi angka bulat. Lama sewa minimal satu hari dan maksimal sepanjang periode.' : 'Periksa jumlah unit dan biaya. Gunakan angka bulat positif atau nol.'
    return
  }
  estimatedAt.value = new Date().toLocaleString('id-ID')
}

async function loadReference() {
  const generation = request
  reference.value = 'Memuat ringkasan pembayaran…'
  try {
    const { data } = await apiFetch<unknown>(session, `/api/workspaces/${workspaceId}/finance/summary`)
    if (generation !== request) return
    const summary = decodePaymentSummary(data, workspaceId)
    if (!summary) throw new Error('Invalid summary')
    const idr = summary.currencies.find(item => item.currency === 'IDR')
    const count = idr ? idr.payments_count - idr.reversals_count : 0
    if (count < 0) throw new Error('Invalid count')
    if (!idr || !count) { reference.value = 'Belum ada pembayaran aktif dalam rupiah.'; return }
    const average = (BigInt(idr.paid_minor) + BigInt(Math.floor(count / 2))) / BigInt(count)
    reference.value = `Rata-rata nilai pembayaran aktif ${formatRateAmount(String(average), 'IDR')} dari ${count} pembayaran. Sumber: seluruh riwayat pembayaran rupiah usaha hingga ${new Date(summary.observed_at).toLocaleString('id-ID')}. Satu tagihan dapat dibayar beberapa kali.`
  } catch (e) {
    if (generation !== request) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, path)
    else reference.value = 'Ringkasan pembayaran belum dapat dibaca. Anda tetap dapat memakai angka contoh.'
  }
}

let request = 0
async function checkAccess() {
  const generation = ++request
  access.value = 'loading'
  activeModules.value = []
  reference.value = ''
  mode.value = 'forecast'
  days.value = 30
  resetForecast()
  result.value = null
  problem.value = ''
  Object.assign(inputs, sampleInputs)
  if (!ready.value) return
  if (!session?.token.value || !session.subjectId.value) {
    await navigateTo(loginUrl(path), { replace: true })
    return
  }
  if (!/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(workspaceId)) {
    access.value = 'denied'
    return
  }
  try {
    const { data } = await apiFetch<{ id: string }>(session, `/api/workspaces/${workspaceId}`)
    if (generation !== request) return
    if (data?.id !== workspaceId) throw new Error('Invalid workspace')
    const modules = await Promise.all(simulationModules.map(async id => {
      const { data: module } = await apiFetch<{ module_id: string, status: string, version: string | null }>(session, `/api/workspaces/${workspaceId}/modules/${id}`)
      if (module?.module_id !== id || !['active','inactive'].includes(module.status) || (module.status === 'active' && !module.version)) throw new Error('Invalid installation')
      return module.status === 'active' ? id : null
    }))
    if (generation !== request) return
    activeModules.value = modules.filter((id): id is SimulationModule => id !== null)
    if (activeModules.value.length) chosen.value = activeModules.value[0]!
    access.value = 'ready'
  } catch (error) {
    if (generation !== request) return
    if (error instanceof ApiError && error.status === 401) redirectToLogin(session, path)
    else access.value = error instanceof ApiError && [403, 404].includes(error.status) ? 'denied' : 'error'
  }
}
watch([ready, () => session?.token.value, () => session?.subjectId.value], checkAccess)
onMounted(() => { ready.value = true })
onBeforeUnmount(() => { request++ })

watch([scenario, inputs], () => { result.value = null; problem.value = '' }, { flush: 'sync' })

function runTrial() {
  result.value = calculateTrial(scenario.value, inputs)
  if (!result.value) {
    problem.value = 'Periksa angka. Gunakan rupiah bulat hingga 9.999.999.999. Jumlah barang 1–999 dan hari terlambat 0–999. Kurangi angka jika total terlalu besar.'
    return
  }
  runAt.value = new Date().toLocaleString('id-ID')
}
const money = (value: number) => formatRateAmount(String(value), 'IDR')
</script>

<template>
  <main id="konten" class="page simulation">
    <nav aria-label="Lokasi halaman"><NuxtLink :to="access === 'ready' ? dashboard : '/workspaces'">← Kembali ke usaha</NuxtLink></nav>
    <header class="intro">
      <span class="watermark">DATA PERCOBAAN</span>
      <h1>Simulasi usaha</h1>
      <p>Pelajari cara kerja modul usaha Anda. Coba ubah angka dan lihat dampaknya sebelum mengambil keputusan.</p>
    </header>
    <p v-if="access === 'loading'" role="status">Memeriksa akses usaha…</p>
    <p v-else-if="access === 'denied'" role="alert">Anda belum memiliki akses ke usaha ini.</p>
    <div v-else-if="access === 'error'" role="alert">
      <p>Akses usaha belum dapat diperiksa.</p>
      <button class="btn" @click="checkAccess">Coba lagi</button>
    </div>
    <section v-else-if="!activeModules.length" class="card">
      <h2>Belum ada modul aktif untuk dicoba</h2>
      <NuxtLink :to="dashboard">Lihat pengaturan modul</NuxtLink>
    </section>
    <template v-else>
      <div class="choices">
        <div class="field"><label for="simulation-mode">Apa yang ingin Anda pelajari?</label>
          <select id="simulation-mode" v-model="mode">
            <option value="forecast">Perkirakan hasil usaha</option>
            <option v-if="activeModules.includes('rental.basic')" value="practice">Latihan tukar dan pengembalian barang</option>
          </select>
        </div>
        <div v-if="mode === 'forecast'" class="field"><label for="simulation-module">Modul usaha</label>
          <select id="simulation-module" v-model="chosen">
            <option v-for="id in activeModules" :key="id" :value="id">{{ moduleLessons[id].name }}</option>
          </select>
        </div>
      </div>
      <div v-if="mode === 'forecast'" class="panels">
        <form class="card" @submit.prevent="forecast">
          <h2>Perkiraan {{ lesson.name.toLowerCase() }}</h2>
          <ol><li v-for="step in lesson.steps" :key="step">{{ step }}</li></ol>
          <div class="field"><label for="projection-days">Periode percobaan</label>
            <select id="projection-days" v-model.number="days"><option v-for="n in [7,30,90]" :value="n" :key="n">{{ n }} hari</option></select></div>
          <p class="muted">Angka awal adalah contoh. Isi perkiraan untuk keseluruhan periode pilihan Anda.</p>
          <div class="field"><label for="projection-quantity">{{ lesson.quantity }}</label><input id="projection-quantity" v-model="quantity" inputmode="numeric" maxlength="5" required></div>
          <div class="field"><label for="projection-price">{{ lesson.amount }}</label><input id="projection-price" v-model="unitPrice" inputmode="numeric" maxlength="14" required></div>
          <div class="field"><label for="projection-factor">{{ lesson.factor }}</label><input id="projection-factor" v-model="factor" inputmode="numeric" maxlength="6" required></div>
          <p v-if="estimateError" class="field-error" role="alert">{{ estimateError }}</p>
          <button class="btn run" type="submit">Hitung perkiraan</button>
        </form>
        <section class="card preview" aria-live="polite" aria-atomic="true"><h2>Hasil perkiraan</h2>
          <p v-if="!projection">Pilih <strong>Hitung perkiraan</strong> untuk melihat total dan rata-rata harian.</p>
          <template v-else>
            <p class="watermark">DATA PERCOBAAN</p>
            <dl><dt>{{ lesson.total }} · {{ days }} hari</dt><dd>{{ money(projection.total) }}</dd>
              <dt>{{ lesson.average }}</dt><dd>{{ money(projection.daily) }}</dd>
              <template v-if="chosen === 'inventory.basic'"><dt>{{ projection.balance < 0 ? 'Kekurangan stok' : 'Sisa stok' }}</dt><dd>{{ Math.abs(projection.balance) }} unit</dd></template>
              <template v-if="chosen === 'finance.basic'"><dt>Tagihan belum terbayar</dt><dd>{{ money(projection.balance) }}</dd></template>
            </dl>
            <p>{{ lesson.explanation }}</p><p class="details">Sumber: asumsi pada formulir · {{ chosen }} / v1 · {{ estimatedAt }}. Rata-rata dibulatkan ke rupiah terdekat.</p>
          </template>
          <div v-if="chosen === 'finance.basic'"><h3>Bandingkan dengan catatan usaha</h3>
            <button class="btn btn-secondary" type="button" @click="loadReference">Lihat rata-rata pembayaran aktual</button>
            <p v-if="reference">{{ reference }}</p>
          </div>
        </section>
      </div>
      <div v-else class="panels">
      <form class="card" @submit.prevent="runTrial">
        <h2>Pilih percobaan</h2>
        <div class="field">
          <label for="scenario">Apa yang ingin dicoba?</label>
          <select id="scenario" v-model="scenario">
            <option value="exchange">Tukar barang sewa</option>
            <option value="return">Pengembalian dan denda</option>
          </select>
        </div>
        <p class="muted">{{ scenario === 'exchange' ? 'Bandingkan harga untuk periode sewa yang sama.' : 'Contoh ini memakai denda tetap. Semua barang di bawah terlambat selama jumlah hari yang sama.' }}</p>
        <div v-for="field in fields" :key="field" class="field">
          <label :for="field">{{ fieldLabels[field] }}</label>
          <input :id="field" v-model="inputs[field]" inputmode="numeric" maxlength="15" required>
        </div>
        <p v-if="problem" class="field-error" role="alert">{{ problem }}</p>
        <button type="submit" class="btn run">Hitung simulasi</button>
      </form>
      <section class="card preview" aria-live="polite" aria-atomic="true">
        <h2>Hasil percobaan</h2>
        <p v-if="!result">Isi angka contoh, lalu pilih <strong>Hitung simulasi</strong> untuk melihat dampaknya.</p>
        <template v-else>
          <p class="watermark">DATA PERCOBAAN</p>
          <dl>
            <template v-if="scenario === 'return'">
              <dt>Denda keterlambatan</dt><dd>{{ money(result.late) }}</dd>
              <dt>Denda kerusakan</dt><dd>{{ money(result.damage) }}</dd>
            </template>
            <dt>Tambahan tagihan</dt><dd>{{ money(result.charge) }}</dd>
            <template v-if="scenario === 'exchange'">
              <dt>Tambahan deposit pelanggan</dt><dd>{{ money(result.credit) }}</dd>
            </template>
          </dl>
          <p>{{ scenario === 'exchange' ? 'Harga pengganti yang lebih murah menambah deposit pelanggan. Jika lebih mahal, selisihnya menjadi tambahan tagihan.' : 'Jumlah barang × hari terlambat × denda harian, ditambah total kerusakan yang dinilai petugas.' }}</p>
          <p class="details">Contoh {{ scenario === 'exchange' ? 'tukar barang' : 'pengembalian' }} · rental-simulation-v1 · {{ runAt }}<br>Perhitungan hanya memakai angka di halaman ini, sebelum pajak atau diskon.</p>
        </template>
      </section>
    </div>
    </template>
  </main>
</template>

<style scoped>
.simulation { max-width: 68rem; padding-block: 1.25rem 3rem; }
nav a { display: inline-flex; align-items: center; min-height: 44px; }
.intro { margin: .75rem 0 1rem; }
.intro h1 { margin: .3rem 0; font-size: clamp(1.8rem, 4vw, 2.5rem); }
.intro p { max-width: 65ch; }
.watermark { display: inline-block; font-size: .75rem; font-weight: 750; letter-spacing: .07em; padding: .3rem .6rem; color: #654111; background: #fff1c4; border-radius: .35rem; }
.panels { display: grid; gap: 1rem; align-items: start; }
.card { margin: 0; padding: clamp(1rem, 3vw, 1.6rem); border-radius: .8rem; }
.card h2 { margin-top: 0; font-size: 1.25rem; }
.choices { display: flex; flex-wrap: wrap; gap: 1rem; margin-bottom: 1.25rem; }
.choices .field { min-width: min(100%, 17rem); }
.preview { align-self: start; }
.field input, .field select, .btn { border-radius: .4rem; }
.run { margin: 1.25rem 0 0; min-height: 44px; }
dl { margin: 1rem 0; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .6rem; }
dt, dd { padding-bottom: .45rem; border-bottom: 1px solid #ccd5da; }
dd { margin: 0; text-align: end; font-weight: 700; font-variant-numeric: tabular-nums; }
.details { margin-top: 1rem; color: inherit; font-size: .875rem; }
@media (min-width: 48rem) { .panels { grid-template-columns: 1fr 1fr; } }
@media (max-width: 32rem) { dl { grid-template-columns: 1fr; gap: .2rem; } dt { border: 0; } dd { text-align: start; } }
</style>
