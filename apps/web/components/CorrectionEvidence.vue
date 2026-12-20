<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { documentImage } from '~/lib/documentImage'

const props = defineProps<{ workspace: string, proposal: string }>()
const session = useNuxtApp().$session
const route = useRoute()
const messages = {
  empty: 'Belum ada bukti untuk usulan ini.',
  verified: 'Bukti tersimpan. Kedua salinan cocok.',
  missing: 'Gambar ini berasal dari cadangan. Kirim ulang untuk memulihkan berkas yang hilang.',
  offline: 'Bukti tersimpan. Penyimpanan gambar belum dapat dihubungi. Coba kirim ulang nanti.',
  mismatch: 'Isi berkas berbeda dari cadangan yang ditampilkan. Hubungi pengelola sebelum menyetujui koreksi.'
}
type Result = { state: keyof typeof messages, png?: string, can_upload?: boolean, unavailable?: boolean }
const viewer = ref<HTMLDialogElement>()
const picker = ref<HTMLInputElement>()
const open = ref(false)
const busy = ref(false)
const result = ref<Result>()
const preview = ref('')
const error = ref('')
let generation = 0
function clear() {
  generation++
  open.value = busy.value = false
  result.value = undefined
  preview.value = error.value = ''
}
watch([() => session?.token.value, () => session?.subjectId.value, () => props.workspace, () => props.proposal], clear, { flush: 'sync' })
onBeforeUnmount(clear)

async function load(body?: { png: string } | { publish: true }) {
  if (busy.value || !session?.token.value) return
  const id = generation
  open.value = busy.value = true
  error.value = ''
  try {
    const path = '/api/workspaces/' + props.workspace + '/reversal-proposals/' + props.proposal + '/evidence'
    const { data } = await apiFetch<Result>(session, path, body ? { method: 'POST', body } : {})
    if (id !== generation) return
    result.value = data
    preview.value = ''
  } catch (err) {
    if (id !== generation) return
    result.value = undefined
    preview.value = ''
    if (err instanceof ApiError && err.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = err instanceof ApiError && err.status < 500 ? err.message : 'Status bukti belum diketahui. Muat ulang untuk memeriksa apakah gambar sudah tersimpan.'
  } finally {
    if (id === generation) busy.value = false
  }
}

async function choose(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || busy.value) return
  const id = generation
  preview.value = error.value = ''
  if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 4194304) {
    error.value = 'Pilih gambar PNG atau JPG maksimal 4 MB.'
    return
  }
  busy.value = true
  try {
    const png = await documentImage(file, 512, 512)
    if (id === generation) preview.value = png
  } catch {
    if (id === generation) error.value = 'Gambar belum bisa digunakan. Potong bagian yang tidak perlu agar tulisan tetap terbaca dan ukuran lebih kecil.'
  } finally {
    if (id === generation) busy.value = false
  }
}
</script>

<template>
  <div class="proof">
    <button type="button" class="btn btn-secondary" :aria-expanded="open" :disabled="busy" @click="open ? clear() : load()">
      {{ open ? 'Tutup bukti' : 'Bukti koreksi' }}
    </button>
    <div v-if="open" class="proof-body">
      <div role="status">
        <span v-if="busy">Memproses gambar…</span>
        <span v-else-if="preview">Pratinjau · Gambar belum disimpan.</span>
        <span v-else-if="result?.unavailable">Penyimpanan bukti belum dihubungkan. Hubungi pengelola layanan.</span>
        <span v-else-if="result">{{ messages[result.state] }}</span>
      </div>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <button v-if="error && !result" type="button" class="btn btn-secondary" @click="load()">Muat ulang bukti</button>
      <template v-if="result?.can_upload">
        <input ref="picker" hidden type="file" aria-label="Pilih bukti" accept="image/png,image/jpeg" :disabled="busy" @change="choose">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="picker?.click()">{{ preview ? 'Pilih gambar lain' : 'Pilih gambar (opsional)' }}</button>
        <small>PNG atau JPG hingga 4 MB. Tutupi data pribadi yang tidak diperlukan. Hanya Anda dan Pemilik yang dapat melihat bukti ini di aplikasi.</small>
      </template>
      <template v-if="preview || result?.png">
        <img :src="'data:image/png;base64,' + (preview || result?.png)" :alt="preview ? 'Pratinjau bukti koreksi' : 'Bukti koreksi tersimpan'">
        <button type="button" class="btn btn-secondary" @click="viewer?.showModal()">Perbesar gambar</button>
        <dialog ref="viewer" aria-label="Periksa gambar bukti">
          <button type="button" class="btn btn-secondary" @click="viewer?.close()">Tutup gambar</button>
          <img :src="'data:image/png;base64,' + (preview || result?.png)" alt="Bukti koreksi diperbesar">
        </dialog>
      </template>
      <template v-if="preview">
        <strong>Pastikan tulisan terbaca. Gambar yang disimpan tidak bisa diganti.</strong>
        <div class="proof-actions">
          <button type="button" class="btn" :disabled="busy" @click="load({ png: preview })">Simpan bukti</button>
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="preview = ''">Batal</button>
        </div>
      </template>
      <button v-if="result?.state === 'missing' || result?.state === 'offline'" type="button" class="btn btn-secondary" :disabled="busy" @click="load({ publish: true })">Kirim ulang salinan</button>
    </div>
  </div>
</template>

<style scoped>
.proof { min-width: 0; margin-block: .75rem; }
.proof-body { display: grid; grid-template-columns: minmax(0, 1fr); gap: .75rem; margin-top: .5rem; padding: 1rem; border: 1px solid var(--line); border-radius: 1rem; background: var(--wash); }
.proof-body img { max-width: 100%; height: auto; border: 1px solid var(--line); border-radius: .65rem; background: white; }
.proof-body small { font-size: .9rem; color: var(--muted); }
.proof-body input[hidden] { display: none; }
.proof-body dialog { width: min(95vw, 50rem); max-width: none; padding: .75rem; border-radius: 1rem; border: 1px solid var(--line); background: var(--surface); }
.proof-body dialog::backdrop { background: rgb(2 6 23 / 75%); }
.proof-body dialog img { display: block; width: 100%; margin-top: .625rem; }
.proof-actions { display: flex; flex-wrap: wrap; gap: .625rem; }
.proof .btn { min-height: 44px; justify-self: start; }
</style>
