<script setup lang="ts">
import { trimGoSpace } from '~/lib/trimGoSpace'
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

const props = defineProps<{ workspace: string, catalog?: boolean }>()
const emit = defineEmits<{ saved: [count: number] }>()
const session = useNuxtApp().$session
const route = useRoute()
const catalog = props.catalog
const prefix = catalog ? 'catalog' : 'customer'
const label = catalog ? 'barang' : 'pelanggan'
const fields = catalog ? ['Kode barang', 'Nama barang', 'Satuan'] : ['Nama lengkap', 'Nomor WhatsApp', 'Email', 'Alamat']
const patterns = catalog
  ? [/^(kode( barang)?( \(sku\))?|sku)$/i, /^nama( barang)?$/i, /^(satuan|unit)$/i]
  : [/^nama( lengkap| pelanggan)?$/i, /^(nomor )?(wa|whatsapp)$/i, /^e-?mail( pelanggan)?$/i, /^alamat( pelanggan)?$/i]
const picker = ref<HTMLInputElement>()
const filename = ref('')
const hiddenCode = /[\p{Cf}\p{Cc}]/u
const headings = ref<string[]>([])
const columns = ref<number[]>([])
const data = shallowRef<string[][]>([])
const busy = ref(false)
const error = ref('')
const issues = ref<string[]>([])
const ready = computed(() => issues.value.length > 0 && !issues.value.some(Boolean))
const rows = computed(() => data.value.map(row => columns.value.map(i => row[i] || '')))
function payload([first, second, third, fourth]: string[]) {
  return catalog ? { sku: first, name: second, unit: third }
    : { name: first, contact: { whatsapp: second, email: third, address: fourth } }
}
let active = true
onBeforeUnmount(() => { active = false })

async function load(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
  filename.value = ''
  error.value = ''
  data.value = []
  issues.value = []
  if (!/\.xlsx$/i.test(file.name) || file.size > 2 * 1024 * 1024) {
    error.value = 'Pilih berkas .xlsx berukuran maksimal 2 MB.'
    return
  }
  busy.value = true
  try {
    const { readSheet } = await import('read-excel-file/browser')
    const sheet = await readSheet(file, catalog ? { trim: false, parseNumber: (value: string) => value } : {})
    if (sheet.length < 2 || sheet.length > 201 || sheet.some(row => row.length > 50)) {
      error.value = 'Gunakan satu baris judul diikuti 1 sampai 200 baris data dan maksimal 50 kolom.'
      return
    }
    filename.value = file.name
    headings.value = sheet[0].map((cell, i) => String(cell ?? '').trim() || 'Kolom ' + (i + 1))
    columns.value = patterns.map(pattern => headings.value.findIndex(heading => pattern.test(heading)))
    data.value = sheet.slice(1).map(row => row.map(cell => catalog ? trimGoSpace(String(cell ?? '')) : String(cell ?? '').trim()))
  } catch {
    error.value = 'Berkas tidak dapat dibaca. Gunakan format Excel .xlsx tanpa kata sandi.'
  } finally {
    busy.value = false
  }
}

async function submit(confirm: boolean) {
  if (busy.value || !rows.value.length || (confirm && !ready.value)) return
  const used = columns.value.filter(i => i >= 0)
  if ((catalog ? used.length !== fields.length : columns.value[0] < 0) || new Set(used).size !== used.length) {
    error.value = catalog ? 'Pilih tiga kolom berbeda untuk kode, nama barang, dan satuan.' : 'Pilih kolom nama dan gunakan kolom berbeda untuk tiap isian.'
    return
  }
  error.value = ''
  busy.value = true
  try {
    const result = await apiFetch<{ issues: string[], saved: number }>(session,
      '/api/workspaces/' + props.workspace + (catalog ? '/catalog/items/import' : '/customers/import'), { method: 'POST', body: { rows: rows.value.map(payload), confirm } })
    if (!active) return
    if (confirm && result.status === 201 && result.data.saved === rows.value.length) {
      emit('saved', result.data.saved)
      return
    }
    if (!Array.isArray(result.data.issues) || result.data.issues.length !== rows.value.length) throw new Error()
    issues.value = result.data.issues
    if (!ready.value) error.value = 'Belum ada yang disimpan. Perbaiki baris bertanda di Excel lalu pilih ulang berkas.'
  } catch (e) {
    if (!active) return
    issues.value = []
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError ? e.message : 'Periksa daftar ' + label + ' sebelum mencoba kembali.'
  } finally { busy.value = false }
}
</script>

<template>
  <details class="card" :aria-busy="busy">
    <summary>Impor {{ label }} dari Excel</summary>
    <p v-if="catalog">Siapkan kolom kode barang, nama barang, dan satuan di lembar pertama. Gunakan format teks untuk kode seperti 001. Stok, unit sewa, dan tarif dicatat terpisah.</p>
    <p v-else>Siapkan judul kolom di baris pertama lembar pertama. Gunakan format teks untuk nomor WhatsApp agar angka nol di depan tetap ada. Saldo dan transaksi tidak ikut diimpor.</p>
    <p :id="prefix + '-limit'">Berkas .xlsx, maksimal 2 MB dan 200 {{ label }}.</p>
    <input :id="prefix + '-excel'" ref="picker" hidden type="file" accept=".xlsx" aria-label="Pilih file Excel" :disabled="busy" @change="load">
    <button class="btn btn-secondary" type="button" :aria-describedby="prefix + '-limit'" :disabled="busy" @click="picker?.click()">{{ filename ? 'Ganti file Excel' : 'Pilih file Excel' }}</button>
    <p v-if="filename" class="filename">{{ filename }}</p>
    <template v-if="data.length">
      <p v-if="catalog">Pilih kolom sesuai judulnya di Excel. Semua isian wajib. Kode yang sudah terpakai tidak bisa diimpor lagi.</p>
      <p v-else>Cocokkan judul kolom dengan data pelanggan. Hanya nama yang wajib diisi.</p>
      <div class="mapping">
        <div v-for="(field, i) in fields" :key="field">
          <label :for="prefix + '-column-' + i">{{ field }}</label>
          <select :id="prefix + '-column-' + i" v-model="columns[i]" :disabled="busy" @change="issues = []; error = ''">
            <option :value="-1">{{ catalog ? 'Pilih kolom' : i ? 'Lewati' : 'Pilih kolom nama' }}</option>
            <option v-for="(heading, n) in headings" :key="n" :value="n">{{ n + 1 }}. {{ heading }}</option>
          </select>
        </div>
      </div>
      <h3>Pratinjau {{ label }}</h3>
      <WorkspaceDataTable directory :caption="'Pratinjau ' + label" :headers="['Baris', ...fields, 'Hasil pemeriksaan']">
        <tr v-for="(row, i) in rows" :key="i">
          <td data-label="Baris">{{ i + 2 }}</td>
          <td v-for="(value, j) in row" :key="j" :data-label="fields[j]">
            {{ value || '—' }}
            <strong v-if="catalog && j === 0 && hiddenCode.test(value)">Kode memuat karakter tak terlihat. Periksa kembali di Excel.</strong>
          </td>
          <td data-label="Hasil">{{ issues.length ? issues[i] || 'Siap' : 'Belum diperiksa' }}</td>
        </tr>
      </WorkspaceDataTable>
      <button v-if="!ready" type="button" class="btn" :disabled="busy" @click="submit(false)">Periksa {{ rows.length }} {{ label }}</button>
      <button v-else type="button" class="btn" :disabled="busy" @click="submit(true)">Simpan {{ rows.length }} {{ label }}</button>
    </template>
    <p v-if="busy" role="status">Memproses data {{ label }}…</p>
    <p v-if="error" role="alert" class="alert">{{ error }}</p>
  </details>
</template>

<style scoped>
summary { cursor: pointer; font-weight: 650; }
.mapping { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,13rem),1fr)); gap: .8rem; }
label { display: block; margin-bottom: .35rem; }
.mapping > div { min-width: 0; }
input,select { min-width: 0; width: 100%; }
td, .filename { overflow-wrap: anywhere; }
</style>
