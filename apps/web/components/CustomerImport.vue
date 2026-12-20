<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

const props = defineProps<{ workspace: string }>()
const emit = defineEmits<{ saved: [count: number] }>()
const session = useNuxtApp().$session
const route = useRoute()
const fields = ['Nama lengkap', 'Nomor WhatsApp', 'Email', 'Alamat']
const headings = ref<string[]>([])
const columns = ref<number[]>([])
const data = shallowRef<string[][]>([])
const busy = ref(false)
const error = ref('')
const issues = ref<string[]>([])
const ready = computed(() => issues.value.length > 0 && !issues.value.some(Boolean))
const rows = computed(() => data.value.map(row => {
  const [name, whatsapp, email, address] = columns.value.map(i => row[i] || '')
  return { name, contact: { whatsapp, email, address } }
}))
let active = true
onBeforeUnmount(() => { active = false })

async function load(event: Event) {
  const picker = event.target as HTMLInputElement
  const file = picker.files?.[0]
  picker.value = ''
  error.value = ''
  data.value = []
  issues.value = []
  if (!file) return
  if (!/\.xlsx$/i.test(file.name) || file.size > 2 * 1024 * 1024) {
    error.value = 'Pilih berkas .xlsx berukuran maksimal 2 MB.'
    return
  }
  busy.value = true
  try {
    const { readSheet } = await import('read-excel-file/browser')
    const sheet = await readSheet(file)
    if (sheet.length < 2 || sheet.length > 201 || sheet[0].length > 50) {
      error.value = 'Gunakan satu baris judul diikuti 1 sampai 200 baris data dan maksimal 50 kolom.'
      return
    }
    headings.value = sheet[0].map((cell, i) => String(cell ?? '').trim() || 'Kolom ' + (i + 1))
    columns.value = [/^nama( lengkap| pelanggan)?$/i, /^(nomor )?(wa|whatsapp)$/i, /^e-?mail( pelanggan)?$/i, /^alamat( pelanggan)?$/i]
      .map(pattern => headings.value.findIndex(label => pattern.test(label)))
    data.value = sheet.slice(1).map(row => row.map(cell => String(cell ?? '').trim()))
  } catch {
    error.value = 'Berkas tidak dapat dibaca. Gunakan format Excel .xlsx tanpa kata sandi.'
  } finally {
    busy.value = false
  }
}

async function submit(confirm: boolean) {
  if (busy.value || !rows.value.length || (confirm && !ready.value)) return
  const used = columns.value.filter(i => i >= 0)
  if (columns.value[0] < 0 || new Set(used).size !== used.length) {
    error.value = 'Pilih kolom nama dan gunakan kolom berbeda untuk tiap isian.'
    return
  }
  error.value = ''
  busy.value = true
  try {
    const result = await apiFetch<{ issues: string[], saved: number }>(session,
      '/api/workspaces/' + props.workspace + '/customers/import', { method: 'POST', body: { rows: rows.value, confirm } })
    if (!active) return
    if (confirm && result.status === 201 && result.data.saved === rows.value.length) {
      emit('saved', result.data.saved)
      return
    }
    issues.value = result.data.issues
    if (!ready.value) error.value = 'Belum ada yang disimpan. Perbaiki baris bertanda di Excel lalu pilih ulang berkas.'
  } catch (e) {
    if (!active) return
    issues.value = []
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError ? e.message : 'Periksa daftar pelanggan sebelum mencoba kembali.'
  } finally { busy.value = false }
}
</script>

<template>
  <details class="card" :aria-busy="busy">
    <summary>Impor pelanggan dari Excel</summary>
    <p>Siapkan judul kolom di baris pertama lembar pertama. Gunakan format teks untuk nomor WhatsApp agar angka nol di depan tetap ada. Saldo dan transaksi tidak ikut diimpor.</p>
    <label class="field" for="customer-excel">Pilih file Excel (.xlsx, maksimal 2 MB dan 200 pelanggan)</label>
    <input id="customer-excel" type="file" accept=".xlsx" :disabled="busy" @change="load">
    <template v-if="data.length">
      <p>Cocokkan judul kolom dengan data pelanggan. Hanya nama yang wajib diisi.</p>
      <div class="mapping">
        <div v-for="(label, i) in fields" :key="label">
          <label :for="'customer-column-' + i">{{ label }}</label>
          <select :id="'customer-column-' + i" v-model="columns[i]" :disabled="busy" @change="issues = []; error = ''">
            <option :value="-1">{{ i ? 'Lewati' : 'Pilih kolom nama' }}</option>
            <option v-for="(heading, n) in headings" :key="n" :value="n">{{ n + 1 }}. {{ heading }}</option>
          </select>
        </div>
      </div>
      <h3>Pratinjau pelanggan</h3>
      <WorkspaceDataTable directory caption="Pratinjau pelanggan" :headers="['Baris', ...fields, 'Hasil pemeriksaan']">
        <tr v-for="(row, i) in rows" :key="i">
          <td data-label="Baris">{{ i + 2 }}</td><td data-label="Nama">{{ row.name }}</td>
          <td data-label="WhatsApp">{{ row.contact.whatsapp || '—' }}</td>
          <td data-label="Email">{{ row.contact.email || '—' }}</td>
          <td data-label="Alamat">{{ row.contact.address || '—' }}</td>
          <td data-label="Hasil">{{ issues.length ? issues[i] || 'Siap' : 'Belum diperiksa' }}</td>
        </tr>
      </WorkspaceDataTable>
      <button v-if="!ready" type="button" class="btn" :disabled="busy" @click="submit(false)">Periksa {{ rows.length }} pelanggan</button>
      <button v-else type="button" class="btn" :disabled="busy" @click="submit(true)">Simpan {{ rows.length }} pelanggan</button>
    </template>
    <p v-if="busy" role="status">Memproses data pelanggan…</p>
    <p v-if="error" role="alert" class="alert">{{ error }}</p>
  </details>
</template>

<style scoped>
summary { cursor: pointer; font-weight: 650; }
.mapping { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,13rem),1fr)); gap: .8rem; }
label { display: block; margin-bottom: .35rem; }
.mapping > div { min-width: 0; }
input,select { min-width: 0; width: 100%; }
td { overflow-wrap: anywhere; }
</style>
