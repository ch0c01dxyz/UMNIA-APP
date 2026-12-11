<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

useHead({ title: 'Workspace saya — UMNIA' })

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
  <main id="konten" class="page">
    <h1>Workspace saya</h1>
    <p v-if="loading" role="status">Memuat workspace…</p>
    <div v-else-if="failed" class="alert" role="alert">
      <p>Daftar workspace belum dapat dimuat.</p>
      <button type="button" class="btn" @click="attempt++">Coba lagi</button>
    </div>
    <ul v-else-if="workspaces.length" class="card">
      <li v-for="workspace in workspaces" :key="workspace.id">
        <NuxtLink :to="`/workspaces/${workspace.id}/modules`">
          {{ workspace.name }} <small v-if="duplicateNames.has(workspace.name)">({{ workspace.id }})</small>
        </NuxtLink>
      </li>
    </ul>
    <p v-else>Anda belum memiliki workspace aktif. Buat workspace atau terima undangan dari pemilik usaha.</p>
  </main>
</template>
