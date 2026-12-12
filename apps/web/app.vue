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

function toggleTheme() {
  dark.value = !dark.value
  document.documentElement.dataset.theme = dark.value ? 'dark' : 'light'
  try { localStorage.setItem('umnia-theme', document.documentElement.dataset.theme) } catch { /* Private browsing still supports the current tab. */ }
}

let stop: (() => void) | undefined
onBeforeUnmount(() => stop?.())
onMounted(() => {
  const syncTheme = () => { dark.value = document.documentElement.dataset.theme === 'dark' }
  syncTheme()
  ready.value = true
  const before = router.beforeEach(() => { navigating.value = true })
  const after = router.afterEach(() => { navigating.value = false })
  const failed = router.onError(() => { navigating.value = false })
  const observer = new MutationObserver(syncTheme)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  stop = () => { before(); after(); failed(); observer.disconnect() }
})

function logout() {
  session.value?.clear()
  window.location.replace('/login')
}
</script>

<template>
  <div class="workspace-shell">
    <div v-if="!ready || navigating" class="load-track" role="status" aria-label="Memuat halaman"><span /></div>
    <a class="skip-link" href="#konten">Lewat ke konten utama</a>
    <header class="site-header">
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
    <NuxtPage />
  </div>
</template>
