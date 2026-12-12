<script setup lang="ts">
const route = useRoute()
const dashboard = computed(() => route.path.endsWith('/modules') || route.path === '/workspaces')
const nuxtApp = useNuxtApp()
const session = computed(() => nuxtApp.$session ?? null)
const authed = computed(() => session.value?.isAuthed.value ?? false)

function logout() {
  session.value?.clear()
  window.location.replace('/login')
}
</script>

<template>
  <div :class="{ 'workspace-shell': dashboard }">
    <a class="skip-link" href="#konten">Lewat ke konten utama</a>
    <header class="page site-header">
      <NuxtLink to="/" class="brand">UMNIA</NuxtLink>
      <nav class="site-nav" aria-label="Navigasi utama">
        <template v-if="authed">
          <NuxtLink to="/workspaces">Workspace saya</NuxtLink>
          <NuxtLink to="/workspaces/new">Buat workspace</NuxtLink>
          <button type="button" class="link-button" @click="logout">Keluar</button>
        </template>
        <NuxtLink v-else to="/login">Masuk</NuxtLink>
      </nav>
    </header>
    <NuxtPage />
  </div>
</template>
