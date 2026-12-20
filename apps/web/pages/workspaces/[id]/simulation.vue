<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'
import { calculateTrial, sampleInputs, type RentalScenario, type TrialInputs } from '~/lib/rentalSimulation'

import { moduleLessons, projectBusiness, simulationModules, type SimulationModule } from '~/lib/businessSimulation'
import { guidedLessons as trainingLessons } from '~/lib/guidedLessons'
import { type TrainingLessonId } from '~/lib/trainingLessons'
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
  paid: 'Sudah dibayar untuk sewa awal (Rp)', original: 'Harga sewa barang awal (Rp)', replacement: 'Harga sewa barang pengganti (Rp)',
  items: 'Jumlah barang', lateDays: 'Hari terlambat per barang',
  dailyFee: 'Denda per barang per hari (Rp)', damage: 'Total kerusakan menurut petugas (Rp)'
}
const fields = computed<(keyof TrialInputs)[]>(() => scenario.value === 'exchange'
  ? ['original', 'paid', 'replacement'] : ['items', 'lateDays', 'dailyFee', 'damage'])

const activeModules = ref<SimulationModule[]>([])
const group = ref<SimulationModule | 'core'>('rental.basic')
const chosen = computed<SimulationModule>(() => group.value === 'core' ? 'rental.basic' : group.value)
const lesson = computed(() => moduleLessons[chosen.value])
const mode = ref<'playback' | 'forecast' | 'practice'>('playback')
const owner = ref(false)
const workspaceName = ref('')
const aiConfigured = ref(false)
type DemoSource = 'workspace' | 'example' | 'ai'
type DemoItem = { label: string, quantity: number, unitPrice: number }
const source = ref<'workspace' | 'example'>('example')
const useAI = ref(false)
const demo = shallowRef<{ module: SimulationModule, source: DemoSource, items: DemoItem[], baseline: string } | null>(null)
const canManageData = ref(false)
const canInviteMembers = ref(false)
const topic = ref<TrainingLessonId | 'overview'>('overview')
const availableLessons = computed(() => trainingLessons.filter(item => {
  const id: string = item.id
  if (group.value === 'core') {
    if (id === 'member') return canInviteMembers.value
    return id.startsWith('member-') && owner.value
  }
  if (!activeModules.value.includes(group.value)) return false
  if (group.value === 'inventory.basic') return ['stock', 'stock-out'].includes(id) && canManageData.value
  if (group.value === 'finance.basic') {
    if (id === 'finance-deposits') return owner.value
    return id === 'finance-overdue' && canManageData.value && activeModules.value.includes('rental.basic')
  }
  if (group.value !== 'rental.basic') return false
  if (['rental-approval', 'rental-loss-approval', 'rental-exchange'].includes(id)) return owner.value && financeActive.value
  if (!canManageData.value) return false
  if (['rental-payment', 'rental-deposit', 'rental-invoice', 'rental-collection'].includes(id)) return financeActive.value
  return id.startsWith('rental-') || ['customer','customer-contact','catalog','catalog-removal','rate','unit'].includes(id)
}))
const groups = computed(() => [
  ...activeModules.value.map(id => ({ id, label: moduleLessons[id].name })),
  ...(canInviteMembers.value || owner.value ? [{ id: 'core' as const, label: 'Sistem utama · Pegawai dan anggota' }] : [])
])
const training = computed(() => {
  const selected = availableLessons.value.find(item => item.id === topic.value)
  if (!selected) return
  const rental = activeModules.value.includes('rental.basic')
  const finance = activeModules.value.includes('finance.basic')
  const visibleMenu = (label: string) => {
    if (['Draf sewa', 'Tarif', 'Unit'].includes(label)) return rental
    if (label === 'Stok') return activeModules.value.includes('inventory.basic')
    if (label === 'Ringkasan pembayaran') return finance
    if (label === 'Pembayaran') return rental && finance
    return true
  }
  return { ...selected, steps: selected.steps.map(step => 'menu' in step && Array.isArray(step.menu)
    ? { ...step, menu: step.menu.filter(visibleMenu) } : step) }
})
const trainingRunning = ref(false)
const practiceDataset = { module: 'core' as const, source: 'example' as const, items: [] }
const preparing = ref(false)
const demoMessage = ref('')
let preparation = 0
function clearDemo() {
  trainingRunning.value = false
  preparation++
  demo.value = null
  preparing.value = false
  demoMessage.value = ''
}
watch(group, () => {
  mode.value = 'playback'
  topic.value = group.value === 'core' ? availableLessons.value[0]?.id ?? 'overview' : 'overview'
  clearDemo()
}, { flush: 'sync' })
watch([chosen, mode, source, useAI, topic], clearDemo, { flush: 'sync' })
async function startSelectedTour() {
  const selectedGroup = group.value
  const selectedTopic = topic.value
  await checkAccess(true)
  if (access.value !== 'ready' || selectedGroup !== group.value || selectedTopic !== topic.value) return
  if (training.value) {
    demoMessage.value = ''
    trainingRunning.value = true
  } else if (topic.value === 'overview' && activeModules.value.includes(chosen.value)) {
    await startDemo()
  }
}
async function startDemo() {
  clearDemo()
  const seq = preparation
  const module = chosen.value
  const origin = source.value === 'workspace' ? 'workspace' : useAI.value ? 'ai' : 'example'
  if (!activeModules.value.includes(module) || (origin !== 'example' && !owner.value)) return
  preparing.value = true
  try {
    let items: DemoItem[]
    let baseline = ''
    if (origin === 'example') {
      const samples = { 'rental.basic': [['Kamera', 3, 75000], ['Tenda', 2, 50000]], 'inventory.basic': [['Lampu', 6, 0], ['Kabel', 12, 0]], 'finance.basic': [['Pembayaran tunai', 1, 125000], ['Pembayaran transfer', 1, 80000]] } as const
      items = samples[module].map(([label, quantity, unitPrice]) => ({ label, quantity, unitPrice }))
    } else {
      const endpoint = origin === 'ai' ? 'simulation-examples' : 'simulation-snapshot/' + module
      const { data } = await apiFetch<{ workspace_id: string, module: string, items: DemoItem[], baseline?: string }>(session, '/api/workspaces/' + workspaceId + '/' + endpoint,
        origin === 'ai' ? { method: 'POST', body: { module, workspace_context: true } } : {})
      if (seq !== preparation) return
      if (data.workspace_id !== workspaceId || data.module !== module) throw new Error('Invalid workspace sample')
      baseline = data.baseline ?? ''
      items = data.items
      if (!Array.isArray(items) || items.some(row => typeof row.label !== 'string' || !Number.isSafeInteger(row.quantity) || !Number.isSafeInteger(row.unitPrice) || row.quantity < 0 || row.unitPrice < 0)) throw new Error('invalid example')
    }
    if (!items.length) { demoMessage.value = 'Belum ada data untuk modul ini. Pilih data contoh untuk mulai belajar.'; return }
    demo.value = { module, source: origin, items, baseline }
  } catch (e) {
    if (seq === preparation) demoMessage.value = e instanceof ApiError ? e.message : 'Data latihan belum dapat disiapkan. Coba lagi.'
  } finally { if (seq === preparation) preparing.value = false }
}
function endDemo() {
  clearDemo()
  demoMessage.value = 'Pemutaran selesai. Data sesi sudah dihapus.'
}

const financeActive = computed(() => activeModules.value.includes('finance.basic'))
const periodCosts = ref(''), variableCosts = ref(''), inventoryRevenue = ref('')
const days = ref(30)
const quantity = ref(''), unitPrice = ref(''), factor = ref('')
const projection = ref<ReturnType<typeof projectBusiness>>(null)
const estimateError = ref('')
const estimatedAt = ref('')
const reference = ref('')

function resetForecast() {
  ;[quantity.value, unitPrice.value, factor.value] = lesson.value.example
  periodCosts.value = '200000'
  variableCosts.value = '50000'
  inventoryRevenue.value = '900000'
  projection.value = null
  estimateError.value = ''
}
watch(chosen, resetForecast, { flush: 'sync', immediate: true })
watch([days, quantity, unitPrice, factor, periodCosts, variableCosts, inventoryRevenue, financeActive], () => { projection.value = null; estimateError.value = '' }, { flush: 'sync' })
function forecast() {
  projection.value = projectBusiness(chosen.value, days.value, quantity.value, unitPrice.value, factor.value,
    financeActive.value ? { periodCosts: periodCosts.value, variableCosts: variableCosts.value, inventoryRevenue: inventoryRevenue.value } : undefined)
  if (!projection.value) {
    estimateError.value = chosen.value === 'finance.basic' ? 'Isi angka bulat dan persentase 0 sampai 100.' :
      chosen.value === 'rental.basic' ? 'Isi angka bulat. Lama sewa minimal satu hari dan maksimal sepanjang periode.' : 'Periksa jumlah unit dan biaya. Gunakan angka bulat positif atau nol.'
    if (financeActive.value) estimateError.value += ' Periksa juga pendapatan dan biaya periode. Isi nominal rupiah bulat dalam rentang perhitungan.'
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
async function checkAccess(refresh = false) {
  const generation = ++request
  if (!refresh) {
    access.value = 'loading'
    activeModules.value = []
    reference.value = ''
    clearDemo()
    canManageData.value = false
    canInviteMembers.value = false
    topic.value = 'overview'
    owner.value = false
    workspaceName.value = ''
    aiConfigured.value = false
    source.value = 'example'
    useAI.value = false
    mode.value = 'playback'
    days.value = 30
    resetForecast()
    result.value = null
    problem.value = ''
    Object.assign(inputs, sampleInputs)
  }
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
    const { data } = await apiFetch<{
      workspace_id: string, workspace_name: string, owner: boolean, configured: boolean, simulation_modules: string[], can_manage_data?: boolean, can_invite_members?: boolean
    }>(session, `/api/workspaces/${workspaceId}/ai-sandbox`)
    if (generation !== request) return
    if (data?.workspace_id !== workspaceId || typeof data.workspace_name !== 'string' ||
        typeof data.owner !== 'boolean' || !Array.isArray(data.simulation_modules)) throw new Error('Invalid simulation context')
    workspaceName.value = data.workspace_name
    if (owner.value && !data.owner || canManageData.value && !data.can_manage_data) clearDemo()
    owner.value = data.owner
    aiConfigured.value = data.configured === true
    if (!refresh || !owner.value) source.value = owner.value ? 'workspace' : 'example'
    const enabled = simulationModules.filter(id => data.simulation_modules.includes(id))
    if (refresh && activeModules.value.some(id => !enabled.includes(id))) {
      clearDemo()
      reference.value = ''
      projection.value = null
      result.value = null
    }
    activeModules.value = enabled
    canManageData.value = data.can_manage_data === true
    canInviteMembers.value = data.can_invite_members === true
    if (!groups.value.some(item => item.id === group.value)) group.value = groups.value[0]?.id ?? 'core'
    if (refresh && ((topic.value !== 'overview' && !training.value) || !groups.value.length)) clearDemo()
    if (group.value === 'core' && !training.value) topic.value = availableLessons.value[0]?.id ?? 'overview'
    else if (topic.value !== 'overview' && !training.value) topic.value = 'overview'
    access.value = 'ready'
  } catch (error) {
    if (generation !== request) return
    clearDemo()
    if (error instanceof ApiError && error.status === 401) redirectToLogin(session, path)
    else access.value = error instanceof ApiError && [403, 404].includes(error.status) ? 'denied' : 'error'
  }
}
watch([ready, () => session?.token.value, () => session?.subjectId.value], () => checkAccess(), { flush: 'sync' })
let refreshTimer: number
function refreshAccess() {
  if (access.value === 'ready' && !document.hidden) void checkAccess(true)
}
onMounted(() => {
  ready.value = true
  window.addEventListener('focus', refreshAccess)
  refreshTimer = window.setInterval(refreshAccess, 15000)
})
onBeforeUnmount(() => {
  request++
  clearDemo()
  window.removeEventListener('focus', refreshAccess)
  window.clearInterval(refreshTimer)
})

watch([scenario, inputs], () => { result.value = null; problem.value = '' }, { flush: 'sync' })

function runTrial() {
  result.value = calculateTrial(scenario.value, inputs)
  if (!result.value) {
    problem.value = 'Periksa angka. Gunakan rupiah bulat hingga 9.999.999.999. Jumlah barang 1–999 dan hari terlambat 0–999. Kurangi angka jika total terlalu besar.'
    return
  }
  runAt.value = new Date().toLocaleString('id-ID')
}
const money = (value: number | bigint) => formatRateAmount(String(value), 'IDR')
</script>

<template>
  <main id="konten" class="page simulation">
    <nav aria-label="Lokasi halaman"><NuxtLink :to="access === 'ready' ? dashboard : '/workspaces'">← Kembali ke usaha</NuxtLink></nav>
    <header class="intro">
      <span class="watermark">DATA PERCOBAAN</span>
      <h1>Simulasi usaha</h1>
      <p v-if="access === 'ready'">Usaha aktif: <strong>{{ workspaceName }}</strong></p>
      <p>Pelajari cara kerja modul usaha Anda. Coba ubah angka dan lihat dampaknya sebelum mengambil keputusan.</p>
    </header>
    <p v-if="access === 'loading'" role="status">Memeriksa akses usaha…</p>
    <p v-else-if="access === 'denied'" role="alert">Anda belum memiliki akses ke usaha ini.</p>
    <div v-else-if="access === 'error'" role="alert">
      <p>Akses usaha belum dapat diperiksa.</p>
      <button class="btn" @click="checkAccess()">Coba lagi</button>
    </div>
    <section v-else-if="!groups.length" class="card">
      <h2>Belum ada modul aktif untuk dicoba</h2>
      <NuxtLink :to="dashboard">Lihat pengaturan modul</NuxtLink>
    </section>
    <template v-else>
      <div class="choices">
        <div class="field"><label for="simulation-module">Kelompok simulasi</label>
          <select id="simulation-module" v-model="group">
            <option v-for="item in groups" :key="item.id" :value="item.id">{{ item.label }}</option>
          </select>
        </div>
        <div v-if="group !== 'core'" class="field"><label for="simulation-mode">Apa yang ingin Anda pelajari?</label>
          <select id="simulation-mode" v-model="mode">
            <option value="playback">Tur otomatis di layar simulasi</option>
            <option v-if="activeModules.length" value="forecast">Perkirakan hasil usaha</option>
            <option v-if="group === 'rental.basic'" value="practice">Latihan tukar dan pengembalian barang</option>
          </select>
        </div>
        <div v-if="mode === 'playback' && availableLessons.length" class="field">
          <label for="training-topic">Materi tur</label>
          <select id="training-topic" v-model="topic">
            <option v-if="group !== 'core'" value="overview">Membaca ringkasan data modul</option>
            <option v-for="item in availableLessons" :key="item.id" :value="item.id">{{ item.title }}</option>
          </select>
        </div>

      </div>
      <section v-if="mode === 'playback' && training" class="card">
        <h2>{{ training.title }}</h2>
        <p>{{ training.goal }}</p>
        <p class="training-route"><strong>Menu yang akan dibuka</strong><br>{{ training.location.join(' → ') }}</p>
        <p class="muted">{{ training.steps.length }} langkah dengan data latihan.</p>
        <button v-if="!trainingRunning" class="btn" type="button" @click="startSelectedTour">Mulai tur otomatis</button>
        <SimulationPlayer v-else :dataset="practiceDataset" :guided-lesson="training" @complete="endDemo" @stop="endDemo" />
        <p v-if="demoMessage" role="status">{{ demoMessage }}</p>
      </section>
      <section v-else-if="mode === 'playback' && group !== 'core'" class="card">
        <h2>Tur {{ lesson.name.toLowerCase() }}</h2>
        <p>Ikuti gerakan kursor untuk melihat menu, membuka data, dan membaca hasilnya.</p>
        <div class="field"><label for="demo-source">Sumber data latihan</label>
          <select id="demo-source" v-model="source">
            <option value="example">Data contoh</option>
            <option v-if="owner" value="workspace">Salinan data usaha saya</option>
          </select>
        </div>
        <p v-if="source === 'workspace'">Mulai tur untuk menyalin hingga 20 catatan {{ lesson.name.toLowerCase() }} dari {{ workspaceName }} ke memori tab. Identitas diganti dengan label latihan. Salinan dihapus saat tur selesai, dihentikan, atau halaman ditutup.</p>
        <template v-else-if="owner && aiConfigured">
          <label><input v-model="useAI" type="checkbox" aria-describedby="ai-data-scope"> Buat contoh baru dengan AI</label>
          <p id="ai-data-scope">AI akan menerima nama modul dan kisaran rata-rata dari hingga 20 catatan di {{ workspaceName }}. Nama pelanggan, rincian transaksi, dan identitas usaha tetap tersimpan di UMNIA.</p>
        </template>
        <p v-else-if="owner">AI belum diaktifkan. Data contoh tetap tersedia untuk tur ini.</p>
        <p v-if="!demo"><button class="btn" type="button" :disabled="preparing" @click="startSelectedTour">{{ preparing ? 'Menyiapkan data…' : 'Mulai tur otomatis' }}</button></p>
        <p v-if="demoMessage" role="status">{{ demoMessage }}</p>
        <p v-if="demo?.baseline">Acuan contoh AI dari {{ workspaceName }}: {{ demo.baseline }}</p>
        <SimulationPlayer v-if="demo" :dataset="demo" @complete="endDemo" @stop="endDemo" />
      </section>
      <div v-else-if="mode === 'forecast'" class="panels">
        <form class="card" @submit.prevent="forecast">
          <h2>Perkiraan {{ lesson.name.toLowerCase() }}</h2>
          <ol><li v-for="step in lesson.steps" :key="step">{{ step }}</li></ol>
          <div class="field"><label for="projection-days">Periode percobaan</label>
            <select id="projection-days" v-model.number="days"><option v-for="n in [7,30,90]" :value="n" :key="n">{{ n }} hari</option></select></div>
          <p class="muted">Angka awal adalah contoh. Isi perkiraan untuk keseluruhan periode pilihan Anda.</p>
          <div class="field"><label for="projection-quantity">{{ lesson.quantity }}</label><input id="projection-quantity" v-model="quantity" inputmode="numeric" maxlength="5" required></div>
          <div class="field"><label for="projection-price">{{ lesson.amount }}</label><input id="projection-price" v-model="unitPrice" inputmode="numeric" maxlength="14" required></div>
          <div class="field"><label for="projection-factor">{{ lesson.factor }}</label><input id="projection-factor" v-model="factor" inputmode="numeric" maxlength="6" required></div>
          <fieldset v-if="financeActive" class="profit-inputs">
            <legend>Asumsi untuk menghitung laba</legend>
            <p v-if="chosen === 'finance.basic'">Gunakan tagihan untuk barang atau jasa yang sudah diberikan selama periode ini. Pisahkan uang muka dan deposit pelanggan.</p>
            <div v-if="chosen === 'inventory.basic'" class="field"><label for="projection-revenue">Pendapatan terkait pemakaian stok selama periode (Rp)</label>
              <input id="projection-revenue" v-model="inventoryRevenue" inputmode="numeric" maxlength="19" required></div>
            <div class="field"><label for="projection-costs">Biaya tetap selama {{ days }} hari (Rp)</label>
              <input id="projection-costs" v-model="periodCosts" inputmode="numeric" maxlength="19" aria-describedby="projection-costs-hint" required>
              <p id="projection-costs-hint" class="hint">Biaya yang tetap dibayar meski tidak ada penjualan, misalnya sewa tempat. Isi 0 jika tidak ada.</p></div>
            <div class="field"><label for="projection-variable">Biaya variabel selama {{ days }} hari (Rp)</label>
              <input id="projection-variable" v-model="variableCosts" inputmode="numeric" maxlength="19" aria-describedby="variable-hint" required>
              <p id="variable-hint" class="hint">Jumlah biaya yang berubah mengikuti penjualan, misalnya kemasan dan ongkir. Isi 0 jika tidak ada.
                <span v-if="chosen === 'inventory.basic'">Biaya pemakaian stok sudah dihitung otomatis. Jangan masukkan lagi.</span></p></div>
          </fieldset>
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
            <template v-if="financeActive && projection.profit">
              <h3>Perkiraan laba rugi · {{ days }} hari</h3>
              <dl>
                <dt>Pendapatan periode ini</dt><dd>{{ money(projection.profit.revenue) }}</dd>
                <dt>Biaya tetap</dt><dd>{{ money(projection.profit.fixed) }}</dd>
                <dt>Biaya variabel<span v-if="chosen === 'inventory.basic'"> (termasuk stok {{ money(projection.profit.inventoryCost) }})</span></dt><dd>{{ money(projection.profit.variable) }}</dd>
                <dt>Total biaya</dt><dd>{{ money(projection.profit.costs) }}</dd>
                <dt><strong>{{ projection.profit.net < 0 ? 'Perkiraan rugi' : projection.profit.net === 0 ? 'Impas' : 'Perkiraan laba' }}</strong></dt>
                <dd :class="{ loss: projection.profit.net < 0, gain: projection.profit.net > 0 }"><strong>{{ money(Math.abs(projection.profit.net)) }}</strong></dd>
              </dl>
              <p>Pendapatan dikurangi total biaya selama periode pilihan. Hasil dihitung sebelum pajak.</p>
              <h3>Titik impas (BEP) · {{ days }} hari</h3>
              <p v-if="!projection.profit.revenue">Isi perkiraan pendapatan di atas nol agar perbandingan biaya variabel dengan pendapatan bisa dihitung.</p>
              <template v-else-if="projection.profit.target !== null">
                <p>Pendapatan minimum agar tidak rugi <strong>{{ money(projection.profit.target) }}</strong>.</p>
                <p v-if="projection.profit.net < 0">Anda masih perlu menambah pendapatan sebesar <strong>{{ money(projection.profit.target - BigInt(projection.profit.revenue)) }}</strong>.</p>
                <p v-else>Perkiraan pendapatan sudah menutup seluruh biaya.</p>
                <p class="hint">Target dibulatkan ke atas dengan asumsi biaya tetap dan persentase biaya variabel terhadap pendapatan tidak berubah.</p>
              </template>
              <p v-else-if="projection.profit.variable > projection.profit.revenue">Biaya variabel melebihi pendapatan. Menambah penjualan akan memperbesar rugi. Coba naikkan harga atau kurangi biaya per transaksi.</p>
              <p v-else-if="projection.profit.fixed">Seluruh pendapatan habis untuk biaya variabel. Agar biaya tetap ikut tertutup, coba naikkan harga atau kurangi biaya per transaksi.</p>
              <p v-else>Usaha impas di setiap tingkat penjualan karena tidak ada biaya tetap dan biaya variabel sama dengan pendapatan.</p>
              <p v-if="chosen === 'finance.basic'" class="hint">Dasar hitungnya adalah nilai tagihan atas barang atau jasa yang sudah diberikan, termasuk yang belum dibayar.</p>
            </template>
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
              <dt>Pengurangan sisa tagihan</dt><dd>{{ money(result.reduction ?? 0) }}</dd>
              <dt>Tambahan deposit pelanggan</dt><dd>{{ money(result.credit) }}</dd>
            </template>
          </dl>
          <p>{{ scenario === 'exchange' ? 'Jika lebih murah, selisih mengurangi sisa tagihan dahulu. Sisanya masuk deposit. Jika lebih mahal, selisihnya menjadi tambahan tagihan.' : 'Jumlah barang × hari terlambat × denda harian, ditambah total kerusakan yang dinilai petugas.' }}</p>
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
.profit-inputs { min-width: 0; margin: 1.25rem 0 0; padding: 1rem; border: 1px solid var(--line); border-radius: .65rem; }
dd.loss { color: var(--danger); }
dd.gain { color: var(--ok); }
.profit-inputs legend { font-weight: 650; padding-inline: .3rem; }
.run { margin: 1.25rem 0 0; min-height: 44px; }
dl { margin: 1rem 0; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .6rem; }
dt, dd { padding-bottom: .45rem; border-bottom: 1px solid #ccd5da; }
dd { margin: 0; text-align: end; font-weight: 700; font-variant-numeric: tabular-nums; }
.details { margin-top: 1rem; color: inherit; font-size: .875rem; }
@media (min-width: 48rem) { .panels { grid-template-columns: 1fr 1fr; } }
@media (max-width: 32rem) { dl { grid-template-columns: 1fr; gap: .2rem; } dt { border: 0; } dd { text-align: start; } }
</style>
