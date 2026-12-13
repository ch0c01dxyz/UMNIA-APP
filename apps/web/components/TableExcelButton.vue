<script setup lang="ts" generic="T">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { exportExcel } from '~/lib/exportExcel'

const props = withDefaults(defineProps<{
  path: string
  filename: string
  headers: string[]
  cells: (item: T) => string[]
  collection?: string
}>(), { collection: 'items' })
const session = useNuxtApp().$session
const route = useRoute()
const busy = ref(false)
const error = ref('')
let generation = 0
function reset() {
  generation++
  busy.value = false
  error.value = ''
}
watch([() => props.path, () => session?.token.value], reset, { flush: 'sync' })
onBeforeUnmount(reset)

async function download() {
  if (busy.value || !session?.token.value) return
  const current = generation
  const rows: string[][] = []
  busy.value = true
  error.value = ''
  try {
    const limit = 100
    for (let offset = 0; ; offset += limit) {
      const { data } = await apiFetch<Record<string, T[]>>(session, props.path + '?limit=' + limit + '&offset=' + offset)
      if (generation !== current) return
      const batch = data[props.collection]
      if (!Array.isArray(batch)) throw new Error('Invalid list')
      for (const item of batch) rows.push(props.cells(item))
      if (batch.length < limit) break
    }
    await exportExcel(props.filename, props.headers, rows)
  } catch (e) {
    if (generation !== current) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.fullPath)
    else error.value = e instanceof ApiError ? e.message : 'Ekspor belum berhasil. Silakan coba lagi.'
  } finally {
    if (generation === current) busy.value = false
  }
}
</script>
<template>
  <div>
    <button type="button" class="btn btn-secondary" :disabled="busy" @click="download">{{ busy ? 'Menyiapkan Excel…' : 'Ekspor Excel' }}</button>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
  </div>
</template>
