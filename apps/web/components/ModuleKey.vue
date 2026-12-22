<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateTime } from '~/lib/rateTime'

const props = defineProps<{ workspace: string }>()
const session = useNuxtApp().$session
const route = useRoute()
type Status = { revision?: string, expires_at?: string, active: boolean }
const status = ref<Status>()
const secret = ref('')
const error = ref('')
const notice = ref('')
const days = ref(30)
const busy = ref(false)
const confirm = ref<'issue' | 'rotate' | 'revoke'>()
const endpoint = computed(() => window.location.origin + '/api/external/v1/workspaces/' + props.workspace + '/modules')
let generation = 0
function clear() {
  generation++
  status.value = confirm.value = undefined
  error.value = notice.value = secret.value = ''
  busy.value = false
}
watch([() => props.workspace, () => session?.token.value], clear, { flush: 'sync' })
onMounted(() => window.addEventListener('pagehide', clear))
onBeforeUnmount(() => {
  window.removeEventListener('pagehide', clear)
  clear()
})

async function run(action: 'issue' | 'rotate' | 'revoke' | 'status') {
  if (busy.value || !session?.token.value) return
  const gen = ++generation
  busy.value = true
  confirm.value = undefined
  notice.value = secret.value = error.value = ''
  try {
    const { data } = await apiFetch<Status & { token?: string }>(session, '/api/workspaces/' + props.workspace + '/module-key',
      action === 'status' ? {} : { method: 'PUT', body: {
        action, revision: status.value?.revision, days: action === 'revoke' ? undefined : days.value
      } })
    if (generation !== gen) return
    status.value = { active: data.active, expires_at: data.expires_at, revision: data.revision }
    secret.value = data.token || ''
    if (action === 'revoke') notice.value = 'Kunci dicabut. Aplikasi lain tidak dapat lagi memakai kunci itu.'
  } catch (e) {
    if (generation !== gen) return
    status.value = undefined
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError && [403, 409, 503].includes(e.status) ? e.message
      : 'Status kunci belum dapat dipastikan. Muat ulang sebelum mencoba lagi.'
  } finally {
    if (generation === gen) busy.value = false
  }
}
function toggle(event: Event) {
  clear()
  if ((event.currentTarget as HTMLDetailsElement).open) void run('status')
}
</script>

<template>
  <details class="other-modules integration" @toggle="toggle">
    <summary>Hubungkan aplikasi lain dengan kunci API</summary>
    <p>Aplikasi yang Anda percaya dapat melihat daftar modul aktif di usaha ini. Kunci ini tidak memberi akses ke pelanggan, stok, atau transaksi.</p>
    <p v-if="busy" role="status">Memeriksa kunci…</p>
    <p v-if="error" class="alert" role="alert">{{ error }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <button v-if="!status && !busy" type="button" class="btn btn-secondary" @click="run('status')">Muat ulang status</button>
    <template v-if="status && !busy">
      <div class="key-info">
        <strong>{{ status.active ? 'Kunci aktif' : status.revision ? 'Kunci kedaluwarsa' : 'Belum ada kunci' }}</strong>
        <span v-if="status.expires_at">{{ status.active ? 'Berlaku sampai' : 'Berakhir pada' }} {{ formatRateTime(status.expires_at, 'minute') }}</span>
      </div>
      <div v-if="secret" class="field">
        <label for="issued-key">Kunci API baru</label>
        <p id="key-warning" role="status">Salin sekarang dan simpan di tempat aman. Setelah ditutup, kunci ini tidak bisa ditampilkan lagi.</p>
        <textarea id="issued-key" readonly :value="secret" autocomplete="off" spellcheck="false" rows="3" aria-describedby="key-warning" @focus="($event.target as HTMLTextAreaElement).select()" />
        <button type="button" class="btn" @click="secret = ''">Sudah disimpan, tutup kunci</button>
      </div>
      <template v-else>
        <div class="field">
          <strong>Alamat API untuk aplikasi Anda</strong>
          <code>{{ endpoint }}</code>
          <small>Gunakan GET dengan kunci API. Maksimal 60 permintaan per menit.</small>
        </div>
        <div v-if="!confirm" class="key-actions">
          <div class="field">
            <label for="key-days">Masa berlaku kunci baru</label>
            <select id="key-days" v-model.number="days">
              <option v-for="n in [7, 30, 90]" :key="n" :value="n">{{ n }} hari</option>
            </select>
          </div>
          <button type="button" class="btn" @click="confirm = status.revision ? 'rotate' : 'issue'">{{ status.revision ? 'Ganti kunci' : 'Buat kunci' }}</button>
          <button v-if="status.revision" type="button" class="btn btn-secondary" @click="confirm = 'revoke'">Cabut kunci</button>
        </div>
        <div v-else class="key-actions">
          <p role="alert">{{ confirm === 'revoke' ? 'Semua aplikasi yang memakai kunci ini akan kehilangan akses.' :
            (confirm === 'rotate' ? 'Kunci lama langsung berhenti bekerja. Perbarui kunci di aplikasi Anda. ' : '') + 'Kunci baru berlaku selama ' + days + ' hari dan hanya ditampilkan sekali.' }}</p>
          <button type="button" class="btn btn-secondary" @click="confirm = undefined">Batal</button>
          <button type="button" class="btn" @click="run(confirm)">{{ confirm === 'revoke' ? 'Ya, cabut kunci' : confirm === 'rotate' ? 'Ya, ganti kunci' : 'Ya, buat kunci' }}</button>
        </div>
      </template>
    </template>
  </details>
</template>

<style scoped>
.integration { margin-block: 1rem; min-width: 0; overflow-wrap: anywhere; }
summary { cursor: pointer; font-weight: 650; padding-block: .75rem; }
.key-info, .key-actions { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; margin-block: 1rem; }
.key-info { align-items: center; justify-content: space-between; padding: 1rem; background: var(--wash); border-radius: .75rem; }
.key-actions .field { margin: 0; flex: 1 1 12rem; }
.key-actions p { flex-basis: 100%; margin: 0; }
code, textarea { display: block; width: 100%; min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; margin-block: .5rem; }
</style>
