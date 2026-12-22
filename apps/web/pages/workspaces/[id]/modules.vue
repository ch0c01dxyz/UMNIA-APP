<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

useHead({ title: 'Beranda usaha — UMNIA' })

interface Manifest { id: string, version: string, display: { name_id: string, description_id: string } }
interface ModuleState { module_id: string, version: string | null, status: 'active' | 'inactive' }
interface CardState { installation: ModuleState | null, loading: boolean, readError: string | null, activationError: string | null }

const activationModules = ['rental.basic', 'finance.basic', 'finance.advanced', 'inventory.basic'] as const
type ActivationModule = typeof activationModules[number]
const emptyCard = (): CardState => ({ installation: null, loading: false, readError: null, activationError: null })

const route = useRoute()
const session = useNuxtApp().$session ?? null
const wsId = computed(() => String(route.params.id ?? ''))

const workspace = ref<{ name: string, owner_subject_id: string } | null>(null)
const owner = computed(() => !!session?.subjectId.value && workspace.value?.owner_subject_id === session.subjectId.value)
const checking = ref(true)
const loading = ref(false)
const pageError = ref<string | null>(null)
const noPermission = ref(false)
const catalog = ref<Manifest[]>([])
const cards = reactive<Record<ActivationModule, CardState>>({ 'rental.basic': emptyCard(), 'finance.basic': emptyCard(), 'finance.advanced': emptyCard(), 'inventory.basic': emptyCard() })
const financeEdition = computed(() => activationModules.find(id => id.startsWith('finance.') && cards[id].installation?.status === 'active'))
const availableCards = computed(() => activationModules.flatMap(id => {
  const manifest = catalog.value.find(item => item.id === id)
  return manifest ? [{ id, manifest, card: cards[id] }] : []
}))
const otherModules = computed(() => catalog.value.filter(item => !activationModules.some(id => id === item.id)))
const stockVisible = useState<boolean>('stock-navigation', () => false)
const readingModules = computed(() => activationModules.some(id => cards[id].loading))
const confirming = ref<ActivationModule | null>(null)
const activating = ref<ActivationModule | null>(null)
let generation = 0

onMounted(() => {
  watch([wsId, () => session?.token.value], load, { immediate: true })
})
onBeforeUnmount(() => { generation++ })

function context() {
  const s = session
  const token = s?.token.value
  const workspace = wsId.value
  const gen = generation
  return s && token ? {
    s,
    workspace,
    current: () => gen === generation && workspace === wsId.value && token === s.token.value
  } : null
}

function errorMessage(err: unknown) {
  return err instanceof ApiError ? err.message : 'Terjadi kesalahan. Coba lagi.'
}

async function load() {
  generation++
  const ctx = context()
  if (!ctx) {
    navigateTo(loginUrl(route.fullPath))
    return
  }
  stockVisible.value = false
  checking.value = false
  loading.value = true
  pageError.value = null
  noPermission.value = false
  confirming.value = null
  activating.value = null
  workspace.value = null
  catalog.value = []
  for (const id of activationModules) cards[id] = emptyCard()
  try {
    const [list, details] = await Promise.all([
      apiFetch<{ modules: Manifest[] }>(ctx.s, `/api/workspaces/${ctx.workspace}/modules`),
      apiFetch<{ id: string, name: string, owner_subject_id: string }>(ctx.s, `/api/workspaces/${ctx.workspace}`)
    ])
    if (!ctx.current()) return
    workspace.value = details.data.id === ctx.workspace ? details.data : null
    catalog.value = list.data.modules
    for (const { id } of availableCards.value) void readState(id)
  } catch (err) {
    if (!ctx.current()) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(ctx.s, route.fullPath)
      return
    }
    noPermission.value = err instanceof ApiError && err.status === 403
    pageError.value = errorMessage(err)
  } finally {
    if (ctx.current()) loading.value = false
  }
}

async function readState(id: ActivationModule) {
  const ctx = context()
  const card = cards[id]
  if (!ctx || card.loading) return
  card.loading = true
  card.readError = null
  card.installation = null
  try {
    const { data } = await apiFetch<ModuleState>(ctx.s, `/api/workspaces/${ctx.workspace}/modules/${id}`)
    if (!ctx.current()) return
    if (data?.module_id !== id || (data.status !== 'inactive' && data.status !== 'active') ||
      (data.status === 'active' && (typeof data.version !== 'string' || !data.version))) {
      card.readError = 'Status fitur tidak dapat dibaca.'
      return
    }
    if (id === 'inventory.basic') stockVisible.value = data.status === 'active'
    card.installation = data
    card.activationError = null
  } catch (err) {
    if (!ctx.current()) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(ctx.s, route.fullPath)
      return
    }
    card.readError = errorMessage(err)
  } finally {
    if (ctx.current()) card.loading = false
  }
}

async function retryState(id: ActivationModule) {
  const ctx = context()
  if (!ctx) return
  await readState(id)
  await nextTick()
  if (!ctx.current() || document.activeElement !== document.body) return
  const target = cards[id].readError ? `retry-${id}` : `status-${id}`
  document.getElementById(target)?.focus()
}

async function changeConfirmation(id: ActivationModule, open: boolean) {
  const ctx = context()
  if (!ctx || activating.value !== null || (open && cards[id].installation?.status !== 'inactive')) return
  confirming.value = open ? id : null
  cards[id].activationError = null
  await nextTick()
  if (ctx.current()) document.getElementById(`${open ? 'confirm' : 'activate'}-${id}`)?.focus()
}

async function activate(id: ActivationModule) {
  const ctx = context()
  const manifest = availableCards.value.find(item => item.id === id)?.manifest
  const card = cards[id]
  if (!ctx || !manifest || card.installation?.status !== 'inactive' || confirming.value !== id || activating.value !== null) return
  activating.value = id
  card.activationError = null
  try {
    try {
      await apiFetch<ModuleState>(ctx.s, `/api/workspaces/${ctx.workspace}/modules/${id}/activate`, {
        method: 'POST', body: { version: manifest.version }
      })
    } catch (err) {
      if (!ctx.current()) return
      if (err instanceof ApiError && err.status === 401) {
        redirectToLogin(ctx.s, route.fullPath)
        return
      }
      if (err instanceof ApiError && [400, 403, 404, 409, 422].includes(err.status)) {
        card.activationError = err.status === 403 && err.message.includes('belum menjadi hak')
          ? 'Fitur ini belum tersedia untuk usaha Anda; hubungi pengelola layanan.' : err.message
        return
      }
      // The write may have reached the server. Recover with a read, never a second POST.
    }
    if (!ctx.current()) return
    confirming.value = null
    await readState(id)
    if (!ctx.current()) return
    const observed = cards[id].installation
    if (observed?.status !== 'active' || observed.version !== manifest.version) {
      card.activationError = 'Hasil aktivasi belum dapat dipastikan. Periksa status fitur sebelum mencoba lagi.'
    }
  } finally {
    if (ctx.current()) {
      activating.value = null
      await nextTick()
      if (ctx.current()) document.getElementById(`status-${id}`)?.focus()
    }
  }
}
</script>

<template>
  <main id="konten" class="page dashboard">
    <div class="dashboard-heading">
      <div><p class="context">Beranda usaha</p><h1>{{ workspace?.name || 'Beranda' }}</h1></div>
      <NuxtLink v-if="owner" :to="`/workspaces/${wsId}/subscriptions`" class="btn btn-secondary">Langganan modul</NuxtLink>
      <NuxtLink v-if="workspace" to="/workspaces" class="switch">Ganti usaha</NuxtLink>
    </div>
    <p v-if="checking">Memeriksa sesi masuk…</p>
    <template v-else>
      <p v-if="loading" role="status">Memuat…</p>
      <div v-else-if="noPermission" class="alert" role="alert">
        <h2>Tidak ada izin</h2>
        <p>{{ pageError }}</p>
        <p>
          <NuxtLink :to="`/workspaces/${wsId}/members`">Kembali ke daftar anggota</NuxtLink>
        </p>
      </div>
      <div v-else-if="pageError" class="alert" role="alert">
        <h2>Ada masalah</h2>
        <p>{{ pageError }}</p>
        <p><button type="button" class="btn btn-secondary" @click="load">Coba lagi</button></p>
      </div>
      <template v-else>
        <BusinessOverview v-if="workspace && !readingModules" :workspace="wsId" />
        <div class="dashboard-grid">
          <section class="trial shadow-lg" aria-labelledby="trial-heading">
            <h2 id="trial-heading">Ruang percobaan</h2>
            <p class="trial-intro">Pelajari alur usaha dan coba perkiraan sebelum mengambil keputusan.</p>
            <div class="trial-tools">
              <NuxtLink :to="`/workspaces/${wsId}/ai-sandbox`" class="trial-tool">
                <strong>Asisten AI</strong><span>Tanyakan ringkasan dari fitur yang dapat Anda akses di usaha ini.</span>
                <span class="tool-action">Buka Asisten AI <b aria-hidden="true">→</b></span>
              </NuxtLink>
              <NuxtLink :to="`/workspaces/${wsId}/simulation`" class="trial-tool">
                <strong>Simulasi usaha</strong><span>Perkirakan pendapatan dan rata-rata sesuai modul usaha Anda.</span>
                <span class="tool-action">Mulai simulasi <b aria-hidden="true">→</b></span>
              </NuxtLink>
            </div>
          </section>
          
          <section v-if="availableCards.length" class="module-summary" aria-label="Ringkasan fitur">
            <div v-for="{ id, manifest, card } in availableCards" :key="id">
              <span>{{ manifest.display.name_id }}</span>
              <strong :class="{ ok: card.installation?.status === 'active' }">
                {{ card.loading ? 'Memuat…' : card.readError ? 'Gagal dimuat' : card.installation?.status === 'active' ? 'Aktif' : 'Belum aktif' }}
              </strong>
            </div>
          </section>
          <section id="module-settings" class="module-settings" aria-labelledby="settings-title">
            <h2 id="settings-title">Pengaturan modul</h2>
            <p class="muted">Lihat fitur yang aktif dan atur penggunaannya di usaha Anda.</p>
            <div class="module-grid">
              <section v-for="{ id, manifest, card } in availableCards" :key="id" class="card module-card" :aria-labelledby="`heading-${id}`">
                <h3 :id="`heading-${id}`">{{ manifest.display.name_id }}</h3>
                <p v-if="id === 'finance.advanced'">Semua fitur Keuangan Sederhana dan rincian debit serta kredit untuk 20 transaksi buku kas terbaru.</p>
                <p v-else>{{ manifest.display.description_id }}</p>
                <p class="small muted">Versi katalog: {{ manifest.version }}</p>
                <p v-if="card.activationError" :id="`status-${id}`" tabindex="-1" class="alert" role="alert">{{ card.activationError }}</p>
                <p v-if="card.loading" role="status">Memuat status fitur…</p>
                <div v-else-if="card.readError" class="alert" :role="card.activationError ? undefined : 'alert'">
                  <p>{{ card.readError }}</p>
                  <button :id="`retry-${id}`" type="button" class="btn btn-secondary" :disabled="activating !== null" @click="retryState(id)">
                    Muat ulang status {{ manifest.display.name_id }}
                  </button>
                </div>
                <template v-else-if="card.installation">
                  <p v-if="card.installation.status === 'active'" :id="card.activationError ? undefined : `status-${id}`" tabindex="-1" class="ok" role="status">
                    {{ id === 'rental.basic' ? `Aktif (versi ${card.installation.version}).` : `${manifest.display.name_id} aktif · versi ${card.installation.version}` }}
                  </p>
                  <NuxtLink v-if="card.installation.status === 'active' && id === 'rental.basic' && owner" class="settings-link" :to="`/workspaces/${wsId}/rental-settings`">Atur denda persewaan</NuxtLink>
                  <NuxtLink v-if="card.installation.status === 'active' && id === 'rental.basic' && owner" class="settings-link" :to="`/workspaces/${wsId}/document-profile`">Profil dokumen sewa</NuxtLink>
                  <NuxtLink v-if="card.installation.status === 'active' && id.startsWith('finance.')" class="settings-link" :to="`/workspaces/${wsId}/payment-summary`">Lihat catatan pembayaran</NuxtLink>
                  <NuxtLink v-if="owner && card.installation.status === 'active' && id.startsWith('finance.')" class="settings-link" :to="`/workspaces/${wsId}/finance`">Laba rugi &amp; pengeluaran</NuxtLink>
                  <NuxtLink v-if="card.installation.status === 'active' && id === 'inventory.basic'" class="settings-link" :to="`/workspaces/${wsId}/inventory`">Kelola stok barang</NuxtLink>
                  <template v-if="card.installation.status === 'inactive'">
                    <p :id="card.activationError ? undefined : `status-${id}`" tabindex="-1" role="status">
                      {{ id === 'rental.basic' ? 'Belum aktif.' : `${manifest.display.name_id} belum diaktifkan.` }}
                    </p>
                    <NuxtLink v-if="owner && id.startsWith('finance.') && financeEdition" class="settings-link" :to="`/workspaces/${wsId}/subscriptions`">Beralih ke {{ manifest.display.name_id }}</NuxtLink>
                    <template v-else-if="confirming !== id">
                      <button :id="`activate-${id}`" type="button" class="btn" :disabled="activating !== null" @click="changeConfirmation(id, true)">
                        Aktifkan {{ manifest.display.name_id }}
                      </button>
                    </template>
                    <div v-else class="card">
                      <h3 :id="`confirm-${id}`" tabindex="-1">Periksa sebelum mengaktifkan</h3>
                      <p>
                        Mengaktifkan <strong>{{ manifest.display.name_id }}</strong>
                        versi {{ manifest.version }} untuk usaha ini.
                      </p>
                      <p v-if="id.startsWith('finance.')">Staf yang berwenang dapat mengusulkan pembayaran untuk disetujui pemilik.</p>
                      <p>
                        <button type="button" class="btn" :disabled="activating !== null" @click="activate(id)">
                          {{ activating === id ? 'Memproses…' : 'Ya, aktifkan' }}
                        </button>
                        <button type="button" class="btn btn-secondary" :disabled="activating !== null" @click="changeConfirmation(id, false)">
                          Batal
                        </button>
                      </p>
                    </div>
                  </template>
                </template>
              </section>
            </div>
            <FinanceEditionPreview v-if="owner && financeEdition" :key="'preview-' + wsId + financeEdition" :advanced="financeEdition === 'finance.advanced'" :workspace="wsId" />
            <ModuleKey v-if="owner" :key="'key-' + wsId" :workspace="wsId" />
            <ModuleBackup v-if="owner" :key="wsId" :workspace="wsId" />
            <details v-if="otherModules.length" class="other-modules">
              <summary>Fitur lain</summary>
              <ul class="plain">
                <li v-for="m in otherModules" :key="m.id">
                  <strong>{{ m.display.name_id }}</strong> (versi {{ m.version }}) — {{ m.display.description_id }}
                  <br>
                  <span class="small muted">Modul ini tidak dapat diaktifkan dari halaman ini.</span>
                </li>
              </ul>
            </details>
            <p v-if="catalog.length === 0" class="muted">Katalog kosong.</p>
          </section>
        </div>
      </template>
    </template>
  </main>
</template>
<style scoped>
.dashboard {
  max-width: 76rem;
  padding: 1.75rem clamp(1rem, 3vw, 3rem) 4rem;
  color: var(--ink);
  background: transparent;
}
.dashboard-heading, .trial-tools { display: flex; gap: 1rem; }
.dashboard-heading { flex-wrap: wrap; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
.context, .nav-group h3 { color: var(--muted); font-size: .8125rem; font-weight: 650; }
.context { margin: 0 0 .25rem; }
.dashboard h1 { font-size: clamp(1.75rem, 3.8vw, 2.75rem); line-height: 1.12; }
.dashboard h2 { margin: 0 0 .3rem; font-size: 1.35rem; line-height: 1.25; }
.switch, .settings-link { display: inline-flex; align-items: center; min-height: 44px; color: var(--link); font-weight: 650; }
.switch { flex-shrink: 0; font-size: .88rem; }
.dashboard-grid { display: grid; grid-template-columns: minmax(0,1fr); gap: 1.5rem; align-items: start; }
.trial { grid-column: 1; padding: clamp(1.25rem, 3vw, 2rem); background: radial-gradient(ellipse at top right, var(--color-orange-900), transparent 55%), var(--color-slate-950); border-radius: 1rem; color: white; }
.trial h2 { font-size: clamp(1.45rem, 3vw, 2rem); }
.trial-intro { margin: 0; color: var(--color-slate-200); }
.trial-tools { margin-top: 1.25rem; }
.trial-tool { display: flex; flex: 1; flex-direction: column; gap: .35rem; min-width: 0; padding: 1.1rem 1.25rem; border: 1px solid var(--color-slate-600); border-radius: .75rem; background: var(--color-slate-900); color: #fff; text-decoration: none; }
.trial-tool:hover { background: var(--color-slate-800); border-color: var(--color-orange-400); }
.trial-tool strong { font-size: 1.25rem; }
.trial-tool > span { color: var(--color-slate-200); font-size: .9rem; }
.trial-tool .tool-action { display: flex; align-items: center; justify-content: space-between; margin-top: auto; padding-top: .7rem; font-weight: 650; color: #fff; }
.tool-action b { color: var(--color-orange-400); font-size: 1.2rem; }
.trial-tool:hover .tool-action { text-decoration: underline; }
.trial-tool:focus-visible { outline: 3px solid #fff; outline-offset: 3px; }
.activity-nav { grid-column: 1; grid-row: 1 / span 2; display: block; padding: 1.1rem; border: 1px solid var(--line); background: var(--surface); border-radius: .85rem; }
.activity-nav h2 { font-size: 1.15rem; }
.nav-group { display: flex; flex-direction: column; padding-top: .75rem; margin-top: .75rem; border-top: 1px solid var(--line); }
.nav-group h3 { margin: 0 .4rem .25rem; }
.nav-group a { padding: .5rem .4rem; border-radius: .4rem; font-weight: 580; color: var(--ink); text-decoration: none; }
.nav-group a:hover, .nav-group a:focus-visible { background: var(--wash); text-decoration: underline; }
.module-summary { display: grid; gap: .75rem; grid-template-columns: repeat(auto-fit,minmax(min(12rem,100%),1fr)); }
.module-summary div { display: grid; gap: .4rem; border: 1px solid var(--line); padding: 1rem; background: var(--surface); border-radius: 1rem; }
.module-summary span { font-size: .9rem; color: var(--muted); }
.module-settings { grid-column: 1; min-width: 0; }
.module-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr)); gap: .9rem; margin-top: 1rem; }
.module-card { padding: 1.1rem; margin: 0; border-radius: .75rem; border-color: var(--line); }
.module-card h3 { margin: 0; font-size: 1.08rem; }
.module-card p, .settings-link { font-size: .94rem; }
.module-card .settings-link { display: flex; width: fit-content; max-width: 100%; }
.module-card .small { font-size: .8rem; }
.module-card .ok { width: fit-content; border-radius: .375rem; padding: .2rem .55rem; background: var(--ok-bg); font-weight: 650; }
.module-card .btn { margin: .5rem .2rem .25rem 0; padding: .55rem .75rem; }
.other-modules { margin-top: 1rem; padding: .4rem 1rem; border: 1px solid var(--line); border-radius: .75rem; background: var(--surface); }
.other-modules summary { min-height: 44px; padding: .65rem 0; font-weight: 650; cursor: pointer; }
@media (max-width: 52rem) {
  .dashboard-grid { grid-template-columns: 1fr; gap: 1rem; }
  .trial, .activity-nav, .module-settings { grid-column: 1; grid-row: auto; }
  .activity-nav { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); align-items: start; gap: .6rem; }
  .activity-nav h2 { grid-column: 1 / -1; }
  .nav-group { margin: 0; }
}
@media (max-width: 34rem) {
  .dashboard { padding-top: 1.2rem; }
  .dashboard-heading { align-items: flex-start; }
  .trial-tools { flex-direction: column; gap: .65rem; }
  .trial-tool { padding: .9rem 1rem; }
  .activity-nav { display: block; }
  .nav-group { flex-flow: row wrap; gap: 0 .3rem; margin-top: .5rem; }
  .nav-group h3 { flex-basis: 100%; }
}
</style>
