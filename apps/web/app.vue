<script setup lang="ts">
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
const destinations = [
  ['modules','Fitur','M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z'],
  ['rentals','Draf sewa','M6 3h12v18H6z M9 8h6 M9 12h6 M9 16h4'],
  ['customers','Pelanggan','M15 8a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M4 21v-2a8 8 0 0 1 16 0v2'],
  ['prices','Tarif','M3 3h8l10 10-8 8L3 11z M7 7h1'],
  ['catalog','Barang','M3 7l9-5 9 5v10l-9 5-9-5z M3 7l9 5 9-5 M12 12v10'],
  ['inventory','Stok','M3 21V9l9-6 9 6v12z M7 21V11h10v10 M7 15h10'],
  ['assets','Unit','M4 5h16v12H4z M8 21h8 M12 17v4'],
  ['payment-summary','Ringkasan pembayaran','M2 5h20v14H2z M2 10h20 M6 15h4'],
  ['ai-sandbox','Asisten AI','M12 2l3 7 7 3-7 3-3 7-3-7-7-3 7-3z'],
  ['simulation','Simulasi','M3 4h18v16H3z M10 8l6 4-6 4z'],
  ['members','Anggota','M12 7a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M2 20v-2a7 7 0 0 1 14 0v2 M16 5a3 3 0 0 1 0 6 M18 14a5 5 0 0 1 4 5']
]
const navigation = computed(() => workspaceBase.value
  ? destinations.map(([slug,label,icon]) => ({to:`${workspaceBase.value}/${slug}`, label, icon}))
  : [{to: authed.value ? '/workspaces' : '/', label: authed.value ? 'Daftar usaha' : 'Beranda', icon:destinations[0][2]}])
const section = computed(() => navigation.value.find(link => link.to === route.path)?.label ??
  ({'rental-payments':'Pembayaran', 'rental-prices':'Penawaran harga', 'rental-custody':'Serah terima', 'rental-settings':'Pengaturan denda'}[route.path.split('/')[3] as string] ?? 'Usaha'))
function toggleMenu() {
  if (mobile.value) { menuOpen.value = !menuOpen.value; return }
  collapsed.value = !collapsed.value
  try { localStorage.setItem('umnia-sidebar', collapsed.value ? 'compact' : 'expanded') } catch {}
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
  <div class="workspace-shell" :class="{ compact: collapsed, 'drawer-open': menuOpen }" @keydown.esc="menuOpen && closeMenu()">
    <div v-if="!ready || navigating" class="load-track" role="status" aria-label="Memuat halaman"><span /></div>
    <a class="skip-link" href="#konten">Lewat ke konten utama</a>
    <header class="site-header">
      <button ref="toggleButton" type="button" class="menu-toggle" aria-label="Menu navigasi" aria-controls="business-menu" :aria-expanded="mobile ? menuOpen : !collapsed" @click="toggleMenu">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18 M3 12h12 M3 18h18"/></svg>
      </button>
      <NuxtLink :to="authed ? home : '/'" class="brand"><span class="brand-mark" aria-hidden="true">U</span>UMNIA</NuxtLink>
      <nav class="site-nav" aria-label="Navigasi utama">
        <template v-if="authed">
          <NuxtLink to="/workspaces">Workspace saya</NuxtLink>
          <NuxtLink to="/workspaces/new">Buat workspace</NuxtLink>
          <button type="button" class="link-button" @click="logout">Keluar</button>
        </template>
        <NuxtLink v-else to="/login">Masuk</NuxtLink>
        <button type="button" class="theme-control" aria-label="Mode gelap" :aria-pressed="dark" @click="toggleTheme">
          <span aria-hidden="true" class="theme-symbol">{{ dark ? '☾' : '☀' }}</span><span>{{ dark ? 'Gelap' : 'Terang' }}</span>
        </button>
      </nav>
    </header>
    <button v-if="menuOpen" type="button" class="menu-shade" aria-label="Tutup navigasi" @click="closeMenu" />
    <nav id="business-menu" :aria-label="workspaceBase ? 'Navigasi workspace' : 'Menu aplikasi'">
      <NuxtLink v-for="link in navigation" :key="link.to" :to="link.to" :title="link.label" :aria-label="link.label" @click="menuOpen = false">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="link.icon"/></svg><span>{{ link.label }}</span>
      </NuxtLink>
    </nav>
    <div class="work-area" :inert="menuOpen"><NuxtPage /></div>
    <footer class="shell-footer"><span>UMNIA</span><span aria-hidden="true">/</span>{{ section }}</footer>
  </div>
</template>
