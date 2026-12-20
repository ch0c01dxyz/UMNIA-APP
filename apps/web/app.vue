<script setup lang="ts">
import { destinations } from "~/lib/workspaceNavigation"
import { apiFetch } from '~/lib/api'
const route = useRoute()
const router = useRouter()
const nuxtApp = useNuxtApp()
const session = computed(() => nuxtApp.$session ?? null)
const authed = computed(() => session.value?.isAuthed.value ?? false)
const ready = ref(false)
const navigating = ref(false)
const dark = ref(false)
const home = computed(() => route.params.id ? `/workspaces/${route.params.id}/modules` : '/workspaces')

const collapsed = ref(false)
const mobile = ref(false)
const menuOpen = ref(false)
const toggleButton = ref<HTMLButtonElement | null>(null)
const workspaceBase = computed(() => authed.value && route.params.id ? `/workspaces/${route.params.id}` : '')

const stockVisible = useState<boolean>('stock-navigation', () => false)
let stockRequest = 0
watch([workspaceBase, () => session.value?.token.value, () => session.value?.subjectId.value], () => {
  stockRequest++
  stockVisible.value = false
}, { flush: 'sync' })

// Ordinary workspace entry already reads installation status on the Fitur page.
// On a direct link, opening navigation can verify it without adding reads to the page itself.
async function refreshStockMenu() {
  const s = session.value
  if (!workspaceBase.value || !s?.token.value || route.path === home.value) return
  const request = ++stockRequest
  try {
    const { data } = await apiFetch<{ module_id: string, status: string }>(s, '/api' + workspaceBase.value + '/modules/inventory.basic')
    if (request === stockRequest && route.path !== home.value) stockVisible.value = data.module_id === 'inventory.basic' && data.status === 'active'
  } catch {
    if (request === stockRequest && route.path !== home.value) stockVisible.value = false
  }
}
const navigation = computed(() => [...(workspaceBase.value
  ? destinations.filter(([slug]) => slug !== 'inventory' || stockVisible.value).map(([slug,label,icon]) => ({to:`${workspaceBase.value}/${slug}`, label, icon}))
  : [{to: authed.value ? '/workspaces' : '/', label: authed.value ? 'Daftar usaha' : 'Beranda', icon:destinations[0][2]}]),
  { to: workspaceBase.value + '/panduan', label: 'Panduan & API', icon: 'M12 6Q7 3 2 5V20Q7 18 12 21Q17 18 22 20V5Q17 3 12 6V21' }
])
const section = computed(() => navigation.value.find(link => link.to === route.path)?.label ??
  ({'customer-profile':'Profil pelanggan','subscriptions':'Langganan modul','rental-payments':'Pembayaran', 'rental-prices':'Penawaran harga', 'rental-custody':'Serah terima', 'rental-settings':'Pengaturan denda'}[route.path.split('/')[3] as string] ?? 'Usaha'))
function toggleMenu() {
  if (mobile.value ? !menuOpen.value : collapsed.value) void refreshStockMenu()
  if (mobile.value) { menuOpen.value = !menuOpen.value; return }
  collapsed.value = !collapsed.value
  try { localStorage.setItem('umnia-sidebar', collapsed.value ? 'compact' : 'expanded') } catch {}
}
function revealMenuLink(event: FocusEvent) {
  if (event.target instanceof HTMLAnchorElement && event.target.matches(':focus-visible')) {
    event.target.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }
}
function closeMenu() {
  menuOpen.value = false
  toggleButton.value?.focus()
}
watch(() => route.fullPath, () => { menuOpen.value = false })
function toggleTheme() {
  dark.value = !dark.value
  document.documentElement.dataset.theme = dark.value ? 'dark' : 'light'
  try { localStorage.setItem('umnia-theme', document.documentElement.dataset.theme) } catch { /* Private browsing still supports the current tab. */ }
}

let stop: (() => void) | undefined
onBeforeUnmount(() => stop?.())
onMounted(() => {
  const syncTheme = () => { dark.value = document.documentElement.dataset.theme === 'dark' }
  const media = window.matchMedia('(max-width: 48rem)')
  const syncMobile = () => { mobile.value = media.matches; menuOpen.value = false }
  syncMobile()
  media.addEventListener('change', syncMobile)
  try { collapsed.value = localStorage.getItem('umnia-sidebar') === 'compact' } catch {}
  syncTheme()
  ready.value = true
  const before = router.beforeEach(() => { navigating.value = true })
  const after = router.afterEach(() => { navigating.value = false })
  const failed = router.onError(() => { navigating.value = false })
  const observer = new MutationObserver(syncTheme)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  stop = () => { before(); after(); failed(); observer.disconnect(); media.removeEventListener('change', syncMobile) }
})

function logout() {
  session.value?.clear()
  window.location.replace('/login')
}
</script>

<template>
  <div class="workspace-shell antialiased" :class="{ compact: collapsed, 'drawer-open': menuOpen }" @keydown.esc="menuOpen && closeMenu()">
    <div v-if="!ready || navigating" class="load-track" role="status" aria-label="Memuat halaman"><span /></div>
    <a class="skip-link" href="#konten">Lewat ke konten utama</a>
    <header class="site-header">
      <button ref="toggleButton" type="button" class="menu-toggle" aria-label="Menu navigasi" aria-controls="business-menu" :aria-expanded="mobile ? menuOpen : !collapsed" @click="toggleMenu">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18 M3 12h12 M3 18h18"/></svg>
      </button>
      <NuxtLink :to="authed ? home : '/'" class="brand"><span class="brand-mark shadow-sm" aria-hidden="true">U</span>UMNIA</NuxtLink>
      <nav class="site-nav" aria-label="Navigasi utama">
        <template v-if="authed">
          <NuxtLink to="/workspaces">Usaha saya</NuxtLink>
          <NuxtLink to="/workspaces/new">Tambah usaha</NuxtLink>
          <button type="button" class="link-button" @click="logout">Keluar</button>
        </template>
        <NuxtLink v-else to="/login">Masuk</NuxtLink>
        <button type="button" class="theme-control" aria-label="Mode gelap" :aria-pressed="dark" @click="toggleTheme">
          <span aria-hidden="true" class="theme-symbol">{{ dark ? '☾' : '☀' }}</span><span>{{ dark ? 'Gelap' : 'Terang' }}</span>
        </button>
      </nav>
    </header>
    <button v-if="menuOpen" type="button" class="menu-shade" aria-label="Tutup navigasi" @click="closeMenu" />
    <nav id="business-menu" @focusin="revealMenuLink" :aria-label="workspaceBase ? 'Menu usaha' : 'Menu aplikasi'">
      <NuxtLink v-for="link in navigation" :key="link.to" :to="link.to" :title="link.label" :aria-label="link.label" @click="menuOpen = false">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="link.icon"/></svg><span>{{ link.label }}</span>
      </NuxtLink>
    </nav>
    <div class="work-area" :inert="menuOpen"><NuxtPage /></div>
    <footer class="shell-footer"><span>UMNIA</span><span aria-hidden="true">/</span>{{ section }}</footer>
  </div>
</template>
