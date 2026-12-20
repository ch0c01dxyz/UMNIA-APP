<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateTime, parseRateTime } from '~/lib/rateTime'

const props = defineProps<{ workspace: string, asset: string, serial: string }>()
const session = useNuxtApp().$session
const route = useRoute()
const start = ref('')
const end = ref('')
const busy = ref(false)
const result = ref('')
const problem = ref('')
const from = computed(() => parseRateTime(start.value))
const until = computed(() => parseRateTime(end.value))
const invalid = computed(() => from.value && until.value && until.value.micros <= from.value.micros)
let generation = 0
function reset() {
  generation++
  result.value = problem.value = ''
  busy.value = false
}
watch([start, end, () => session.token.value], reset, { flush: 'sync' })
onBeforeUnmount(reset)

async function check() {
  if (!from.value || !until.value || invalid.value || busy.value) return
  const current = generation
  const a = from.value.iso
  const b = until.value.iso
  busy.value = true
  result.value = problem.value = ''
  try {
    const { status, data } = await apiFetch<{ asset_id: string, starts_at: string, ends_at: string, available: boolean }>(
      session, `/api/workspaces/${props.workspace}/assets/${props.asset}/availability?starts_at=${a}&ends_at=${b}`)
    if (current !== generation) return
    if (status !== 200 || data.asset_id !== props.asset || data.starts_at !== a || data.ends_at !== b || typeof data.available !== 'boolean') throw new Error()
    result.value = data.available ? 'Unit tersedia saat diperiksa.' : 'Unit tidak tersedia. Periksa kondisi, status barang, atau pilih waktu lain.'
  } catch (err) {
    if (current !== generation) return
    if (err instanceof ApiError && err.status === 401) return redirectToLogin(session, route.fullPath)
    problem.value = err instanceof ApiError && err.status === 403 ? 'Anda tidak dapat melihat jadwal ini.' : 'Jadwal belum dapat diperiksa. Coba lagi.'
  } finally {
    if (current === generation) busy.value = false
  }
}
</script>

<template>
  <form class="schedule" :aria-label="'Jadwal unit ' + serial" @submit.prevent="check">
    <strong>Jadwal unit {{ serial }}</strong>
    <label>Mulai (WIB)<input v-model="start" type="datetime-local" required></label>
    <label>Selesai (WIB)<input v-model="end" type="datetime-local" required></label>
    <p v-if="invalid" role="alert" class="field-error">Waktu selesai harus setelah waktu mulai.</p>
    <button type="submit" class="btn" :disabled="busy || !from || !until || !!invalid">{{ busy ? 'Memeriksa…' : 'Periksa ketersediaan' }}</button>
    <p v-if="problem" role="alert" class="field-error">{{ problem }}</p>
    <div role="status">
      <template v-if="result && from && until">
        <strong>{{ result }}</strong>
        <p>{{ formatRateTime(from.iso) }} sampai {{ formatRateTime(until.iso) }}.</p>
      </template>
    </div>
    <small>Pemeriksaan ini tidak memesan unit. Jadwal bisa berubah.</small>
  </form>
</template>

<style scoped>
.schedule, .schedule label { display: grid; grid-template-columns: minmax(0, 1fr); gap: .5rem; min-width: 0 }
.schedule { grid-column: 1 / -1; margin-top: .7rem; padding: .75rem; border-radius: .85rem; background: var(--wash); white-space: normal; overflow-wrap: anywhere }
.schedule input, .schedule button { min-width: 0; width: 100%; white-space: normal }
.schedule p { margin: 0 }
</style>
