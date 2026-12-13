<script setup lang="ts">
// Entri jujur: status layanan via proxy same-origin + tautan masuk/daftar.
useHead({ title: 'UMNIA — Buku catatan usaha' })

const nuxtApp = useNuxtApp()
const session = computed(() => nuxtApp.$session ?? null)
const authed = computed(() => session.value?.isAuthed.value ?? false)
const status = ref<'loading' | 'ok' | 'error'>('loading')

onMounted(async () => {
  try {
    const res = await fetch('/api/healthz')
    status.value = res.ok ? 'ok' : 'error'
  } catch {
    status.value = 'error'
  }
})
</script>

<template>
  <main id="konten" class="page">
    <h1>UMNIA</h1>
    <p class="tagline">
      Buku catatan usaha yang sederhana, dengan kemampuan sistem bisnis profesional.
    </p>
    <section class="card" aria-live="polite">
      <h2>Status layanan</h2>
      <p v-if="status === 'loading'">
        Memeriksa layanan…
      </p>
      <p v-else-if="status === 'ok'" class="ok">
        Layanan terhubung.
      </p>
      <p v-else class="error">
        Layanan belum terhubung. Muat ulang halaman ini.
      </p>
    </section>
    <section class="card">
      <h2>Mulai</h2>
      <p v-if="authed">
        Pilih usaha untuk melanjutkan.
      </p>
      <p v-else>
        Masuk untuk membuka usaha Anda. Jika belum memiliki akun, pilih Daftar.
      </p>
      <p>
        <NuxtLink v-if="authed" class="btn" to="/workspaces">Pilih usaha</NuxtLink>
        <NuxtLink v-else class="btn" to="/login">Masuk / Daftar</NuxtLink>
      </p>
    </section>
  </main>
</template>
