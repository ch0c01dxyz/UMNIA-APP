<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'
import { calculateTrial, sampleInputs, type RentalScenario, type TrialInputs } from '~/lib/rentalSimulation'

definePageMeta({ key: route => route.path })
useHead({ title: 'Simulasi persewaan — UMNIA' })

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

let request = 0
async function checkAccess() {
  const generation = ++request
  access.value = 'loading'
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
    if (generation === request) access.value = data?.id === workspaceId ? 'ready' : 'error'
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
      <h1>Simulasi persewaan</h1>
      <p>Coba tukar barang atau hitung biaya pengembalian dengan angka contoh. Data usaha Anda tetap terpisah.</p>
    </header>
    <p v-if="access === 'loading'" role="status">Memeriksa akses usaha…</p>
    <p v-else-if="access === 'denied'" role="alert">Anda belum memiliki akses ke usaha ini.</p>
    <div v-else-if="access === 'error'" role="alert">
      <p>Akses usaha belum dapat diperiksa.</p>
      <button class="btn" @click="checkAccess">Coba lagi</button>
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
.preview { background: #f4f7f8; border-color: #d7e0e2; }
.field input, .field select, .btn { border-radius: .4rem; }
.run { margin: 1.25rem 0 0; min-height: 44px; }
dl { margin: 1rem 0; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .6rem; }
dt, dd { padding-bottom: .45rem; border-bottom: 1px solid #ccd5da; }
dd { margin: 0; text-align: end; font-weight: 700; font-variant-numeric: tabular-nums; }
.details { margin-top: 1rem; color: #475569; font-size: .875rem; }
@media (min-width: 48rem) { .panels { grid-template-columns: 1fr 1fr; } }
@media (max-width: 32rem) { dl { grid-template-columns: 1fr; gap: .2rem; } dt { border: 0; } dd { text-align: start; } }
</style>
