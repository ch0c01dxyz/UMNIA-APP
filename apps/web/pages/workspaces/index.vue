<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

useHead({ title: 'Usaha saya — UMNIA' })

const session = useNuxtApp().$session ?? null
const workspaces = ref<{ id: string, name: string }[]>([])
const duplicateNames = computed(() => {
  const seen = new Set<string>()
  const duplicates = new Set<string>()
  for (const { name } of workspaces.value) {
    if (seen.has(name)) duplicates.add(name)
    seen.add(name)
  }
  return duplicates
})
const loading = ref(true)
const failed = ref(false)
const attempt = ref(0)

onMounted(() => {
  watch([() => session?.token.value, attempt], async ([token], _, onCleanup) => {
    let current = true
    onCleanup(() => { current = false })
    workspaces.value = []
    failed.value = false
    loading.value = true
    if (!session || !token) {
      await navigateTo(loginUrl('/workspaces'))
      return
    }
    try {
      const { data } = await apiFetch<{ workspaces: typeof workspaces.value }>(session, '/api/workspaces')
      if (current) workspaces.value = data.workspaces
    } catch (err) {
      if (!current) return
      if (err instanceof ApiError && err.status === 401) redirectToLogin(session, '/workspaces')
      else failed.value = true
    } finally {
      if (current) loading.value = false
    }
  }, { immediate: true })
})
</script>

<template>
  <main id="konten" class="page directory">
    <h1>Usaha saya</h1>
    <p class="muted">Pilih nama usaha untuk melihat anggota, fitur, dan catatan usahanya.</p>
    <p v-if="loading" role="status">Memuat daftar usaha…</p>
    <div v-else-if="failed" class="alert" role="alert">
      <p>Daftar usaha belum dapat dimuat.</p>
      <button type="button" class="btn" @click="attempt++">Coba lagi</button>
    </div>
    <ul v-else-if="workspaces.length" class="directory-list">
      <li v-for="workspace in workspaces" :key="workspace.id">
        <NuxtLink :to="`/workspaces/${workspace.id}/modules`">
          <span>{{ workspace.name }} <small v-if="duplicateNames.has(workspace.name)">({{ workspace.id }})</small></span><b aria-hidden="true">→</b>
        </NuxtLink>
      </li>
    </ul>
    <p v-else>Belum ada usaha yang terhubung ke akun Anda. Jika Anda pemiliknya, pilih Tambah usaha. Jika Anda pegawai, minta undangan dari pemilik atau manajer.</p>
  </main>
</template>

<style scoped>
.directory { padding-top: clamp(1.5rem, 4vw, 3rem); max-width: 56rem; background: transparent; color: var(--ink); }
.directory-list { padding: 0; margin-top: 1.25rem; list-style: none; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(15rem, 100%), 1fr)); gap: .75rem; }
.directory-list a { display: flex; align-items: center; justify-content: space-between; gap: .75rem; height: 100%; min-height: 4.25rem; padding: 1rem 1.25rem; border: 1px solid var(--line); border-radius: .75rem; background: var(--surface); color: var(--ink); text-decoration: none; font-weight: 650; }
.directory-list a:hover { border-color: var(--link); background: var(--wash); }
.directory-list small { display: block; font-weight: 400; color: var(--muted); }
</style>
