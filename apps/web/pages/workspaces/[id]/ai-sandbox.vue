<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

type SandboxCase = { id: string, title: string, description: string }
type Sandbox = { configured: boolean, owner: boolean, can_manage_ai: boolean, cases: SandboxCase[] }
const route = useRoute()
const session = useNuxtApp().$session ?? null
const state = shallowRef<Sandbox | null>(null)
const selected = ref('')
const scenario = computed(() => state.value?.cases.find(c => c.id === selected.value))
const loading = ref(true)
const running = ref(false)
const error = ref('')
const suggestions = ref<string[]>([])
const reload = ref(0)
const updated = ref(false)
watch([() => route.params.id, () => session?.token.value], () => { updated.value = false })
const path = computed(() => `/api/workspaces/${route.params.id}/ai-sandbox`)
let generation = 0
useHead({ title: 'Asisten AI — UMNIA' })

onMounted(() => watch([() => route.params.id, () => session?.token.value, reload], async (_, previous, onCleanup) => {
  const current = ++generation
  onCleanup(() => { generation++ })
  state.value = null
  error.value = ''
  selected.value = ''
  suggestions.value = []
  loading.value = true
  running.value = false
  if (!session?.token.value) { await navigateTo(loginUrl(route.path)); return }
  try {
    const { data } = await apiFetch<Sandbox>(session, path.value)
    if (current !== generation) return
    if (!Array.isArray(data?.cases) || data.cases.length === 0) throw new Error('missing cases')
    state.value = data
    selected.value = data.cases[0].id
  } catch (e) {
    if (current !== generation) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.path)
    else error.value = e instanceof ApiError ? e.message : 'Contoh belum dapat dimuat.'
  } finally { if (current === generation) loading.value = false }
}, { immediate: true }))

async function ask() {
  if (!scenario.value || !state.value?.configured || !state.value.owner || running.value) return
  const current = generation
  running.value = true
  error.value = ''
  suggestions.value = []
  try {
    const { data } = await apiFetch<{ case: string, suggestions: string[] }>(session, path.value, {
      method: 'POST', body: { case: selected.value }
    })
    if (current !== generation) return
    if (data.case !== selected.value || !Array.isArray(data.suggestions) || data.suggestions.length !== 2) throw new Error('invalid response')
    suggestions.value = data.suggestions
  } catch (e) {
    if (current !== generation) return
    if (e instanceof ApiError && e.status === 401 && session) redirectToLogin(session, route.path)
    else error.value = e instanceof ApiError ? e.message : 'Saran belum dapat ditampilkan.'
  } finally { if (current === generation) running.value = false }
}
</script>

<template>
  <main id="konten" class="page sandbox">
    <nav class="page-nav" aria-label="Navigasi usaha"><NuxtLink :to="`/workspaces/${route.params.id}/modules`">Kembali ke usaha</NuxtLink></nav>
    <h1>Asisten AI</h1>
    <AiSettings v-if="state?.can_manage_ai" @saved="updated = true; reload++" />
    <p v-if="updated" role="status">Pengaturan AI tersimpan untuk Usaha ini.</p>
    <WorkspaceChat :key="reload" />
    <h2>AI Sandbox</h2>
    <p class="tagline">Coba cara AI membantu memeriksa barang sewa dengan data latihan.</p>
    <p v-if="loading" role="status">Memuat contoh latihan…</p>
    <section v-if="state" class="practice" aria-labelledby="case-title">
      <div>
        <h2 id="case-title">Latihan pemeriksaan barang</h2>
        <label for="case">Pilih contoh</label>
        <select id="case" v-model="selected" :disabled="running" @change="suggestions = []; error = ''">
          <option v-for="item in state.cases" :key="item.id" :value="item.id">{{ item.title }}</option>
        </select>
        <article v-if="scenario" class="example">
          <h3>Data percobaan</h3>
          <p>{{ scenario.description }}</p>
        </article>
      </div>
      <div class="advice">
        <h2>Saran pemeriksaan</h2>
        <p>AI memilih dua pemeriksaan untuk contoh yang Anda pilih. Data pelanggan dan transaksi tetap berada di usaha Anda.</p>
        <template v-if="state.configured && state.owner">
          <button class="btn" type="button" :disabled="running" @click="ask">{{ running ? 'Menunggu saran…' : 'Minta saran AI' }}</button>
        </template>
        <p v-else-if="!state.configured" class="note">Model AI belum terhubung. Hubungi pengelola layanan untuk mengaktifkannya di usaha ini.</p>
        <p v-else class="note">Pemilik usaha dapat meminta saran AI untuk contoh ini.</p>
        <div aria-live="polite" aria-atomic="true">
          <p v-if="running">AI sedang memeriksa contoh latihan.</p>
          <template v-if="suggestions.length">
            <h3>Urutan yang disarankan AI</h3>
            <ol><li v-for="step in suggestions" :key="step">{{ step }}</li></ol>
          </template>
        </div>
      </div>
    </section>
    <div v-if="error" role="alert" class="alert"><p>{{ error }}</p>
      <button v-if="!state" type="button" class="btn" @click="reload++">Muat ulang</button>
    </div>
  </main>
</template>

<style scoped>
.sandbox { max-width: 70rem; }
.practice { display: grid; gap: 1.75rem; margin-block: 1.5rem; border-block: 1px solid var(--line); padding-block: 1.5rem; }
.practice h2 { margin: 0 0 1rem; font-size: 1.25rem; }
.practice label { display: block; font-weight: 650; margin-block-end: .4rem; }
.practice select { min-height: 44px; font: inherit; width: 100%; }
.example { border-inline-start: .25rem solid var(--accent); padding: .85rem 1rem; background: var(--warm); margin-block-start: 1rem; }
.example h3 { margin: 0; }
.advice { background: var(--wash); border-radius: .65rem; padding: 1.25rem; }
.advice ol { padding-inline-start: 1.4rem; }
.advice li + li { margin-block-start: .5rem; }
@media (min-width: 48rem) { .practice { grid-template-columns: 1fr 1fr; } }
</style>
