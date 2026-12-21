<script setup lang="ts">
import { trimGoSpace } from '~/lib/trimGoSpace'
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { exportExcel } from '~/lib/exportExcel'

const props = defineProps<{ workspace: string, kind?: 'catalog' | 'assets' | 'prices' }>()
const emit = defineEmits<{ saved: [count: number] }>()
const session = useNuxtApp().$session
const route = useRoute()
const prefix = props.kind ?? 'customer'
const catalog = prefix === 'catalog'
const assets = prefix === 'assets'
const prices = prefix === 'prices'
const rental = assets || prices
const code = /^(kode( barang)?( \(sku\))?|sku)$/i
const { label, path, fields, patterns, required } = {
  catalog: {
    label: 'barang', path: 'catalog/items', fields: ['Kode barang', 'Nama barang', 'Satuan'], required: 3,
    patterns: [code, /^nama( barang)?$/i, /^(satuan|unit)$/i]
  },
  customer: {
    label: 'pelanggan', path: 'customers', fields: ['Nama lengkap', 'Nomor WhatsApp', 'Email', 'Alamat'], required: 1,
    patterns: [/^nama( lengkap| pelanggan)?$/i, /^(nomor )?(wa|whatsapp)$/i, /^e-?mail( pelanggan)?$/i, /^alamat( pelanggan)?$/i]
  },
  assets: {
    label: 'unit', path: 'assets', fields: ['Kode barang', 'Nomor unit', 'Kondisi'], required: 2,
    patterns: [code, /^(nomor unit|serial)$/i, /^(kondisi( unit| barang)?|condition)$/i]
  },
  prices: {
    label: 'tarif', path: 'prices', fields: ['Kode barang', 'Harga (Rp)', 'Periode'], required: 3,
    patterns: [code, /^(harga|tarif)( \(Rp\))?$/i, /^periode$/i]
  }
}[prefix]
const targets = ref<string[]>([])
const alert = ref<HTMLElement>()
const picker = ref<HTMLInputElement>()
const filename = ref('')
const hiddenCode = /[\p{Cf}\p{Cc}]/u
const headings = ref<string[]>([])
const columns = ref<number[]>([])
type NumericCell = { raw: string }
const data = shallowRef<(string | NumericCell)[][]>([])
const busy = ref(false)
const error = ref('')
const issues = ref<string[]>([])
const ready = computed(() => issues.value.length > 0 && !issues.value.some(Boolean))
const rows = computed(() => data.value.map(row => columns.value.map((i, field) => {
  const cell = row[i] ?? ''
  if (typeof cell === 'string') return cell
  // Only numeric prices use a decimal point. Preserve the exact SKU when remapping.
  if (field !== 1) return cell.raw
  return cell.raw.replace(/\.0+$/, '').replace('.', ',')
})))
const pageSize = 10
const offset = ref(0)
const errorsOnly = ref(false)
const preview = ref<HTMLElement>()
const indexed = computed(() => rows.value.map((row, i) => ({ row, line: i + 2, issue: issues.value[i] })))
const invalid = computed(() => indexed.value.filter(entry => entry.issue))
const filtered = computed(() => errorsOnly.value ? invalid.value : indexed.value)
const visible = computed(() => filtered.value.slice(offset.value, offset.value + pageSize))

function resetPreview() {
  offset.value = 0
  errorsOnly.value = false
  issues.value = []
  targets.value = []
  error.value = ''
}

async function showPage(start: number) {
  offset.value = start
  await nextTick()
  preview.value?.focus()
  preview.value?.scrollIntoView({ block: 'start' })
}

watch(error, async message => {
  if (message) {
    await nextTick()
    alert.value?.focus()
  }
})

async function example() {
  busy.value = true
  error.value = ''
  try {
    await exportExcel('contoh-' + label, fields, [assets ? ['001', '0001', 'Baik'] : ['001', 'Rp 10.000,00', 'Harian']])
  } catch {
    error.value = 'Contoh Excel gagal diunduh. Silakan coba lagi.'
  } finally { busy.value = false }
}

const periods = new Map([['hari', 'day'], ['harian', 'day'], ['minggu', 'week'], ['mingguan', 'week'], ['bulan', 'month'], ['bulanan', 'month']])
function payload([first, second, third, fourth]: string[]) {
  if (assets) return { sku: first, serial: second, condition: /^baik$/i.test(third) ? 'ready' : third }
  if (prices) {
    const match = /^(?:Rp\.?\s*)?(\d+|\d{1,3}(?:\.\d{3})+)(?:,00)?$/i.exec(second)
    const amount = match ? match[1].replaceAll('.', '').replace(/^0+(?=\d)/, '') : ''
    return { sku: first, amount_minor: amount, billing_period: periods.get(third.toLowerCase()) ?? third }
  }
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
  resetPreview()
  data.value = []
  if (!/\.xlsx$/i.test(file.name) || file.size > 2 * 1024 * 1024) {
    error.value = 'Pilih berkas .xlsx berukuran maksimal 2 MB.'
    return
  }
  busy.value = true
  try {
    const { readSheet } = await import('read-excel-file/browser')
    const sheet = await readSheet(file, props.kind ? {
      trim: false,
      parseNumber: (raw: string) => prices ? { raw } : raw
    } : {})
    if (sheet.length < 2 || sheet.length > 201 || sheet.some(row => row.length > 50)) {
      error.value = 'Gunakan satu baris judul diikuti 1 sampai 200 baris data dan maksimal 50 kolom.'
      return
    }
    filename.value = file.name
    headings.value = sheet[0].map((cell, i) => String(cell ?? '').trim() || 'Kolom ' + (i + 1))
    if (assets && headings.value.filter(h => patterns[2].test(h)).length > 1) {
      filename.value = ''
      error.value = 'Gunakan satu kolom Kondisi agar kondisi tiap unit dapat diperiksa.'
      return
    }
    if (prices && headings.value.some(h => /^(berlaku sejak|berakhir|tanggal|valid_from|valid_to)\b/i.test(h))) {
      filename.value = ''
      error.value = 'Berkas berisi tanggal. Salin hanya tarif yang ingin diberlakukan sekarang ke contoh Excel. Untuk menjadwalkan tarif, gunakan formulir Atur tarif.'
      return
    }
    columns.value = patterns.map(pattern => headings.value.findIndex(heading => pattern.test(heading)))
    data.value = sheet.slice(1).map(row => row.map(cell => {
      if (prices && cell && typeof cell === 'object' && 'raw' in cell && typeof cell.raw === 'string') return { raw: cell.raw }
      return props.kind ? trimGoSpace(String(cell ?? '')) : String(cell ?? '').trim()
    }))
  } catch {
    error.value = 'Berkas tidak dapat dibaca. Gunakan format Excel .xlsx tanpa kata sandi.'
  } finally {
    busy.value = false
  }
}

async function submit(confirm: boolean) {
  if (busy.value || !rows.value.length || (confirm && !ready.value)) return
  const used = columns.value.filter(i => i >= 0)
  if (assets && headings.value.some(h => patterns[2].test(h)) && !patterns[2].test(headings.value[columns.value[2]] || '')) {
    error.value = 'Pilih kolom Kondisi agar unit rusak atau hilang tidak tercatat sebagai baik.'
    return
  }
  if (columns.value.slice(0, required).some(i => i < 0) || new Set(used).size !== used.length) {
    error.value = rental ? 'Pilih kolom berbeda untuk ' + fields.slice(0, required).join(', ') + '.'
      : catalog ? 'Pilih tiga kolom berbeda untuk kode, nama barang, dan satuan.' : 'Pilih kolom nama dan gunakan kolom berbeda untuk tiap isian.'
    return
  }
  error.value = ''
  busy.value = true
  try {
    const result = await apiFetch<{ issues: string[], saved: number, targets?: string[] }>(session,
      '/api/workspaces/' + props.workspace + '/' + path + '/import', {
        method: 'POST', body: { rows: rows.value.map(payload), confirm, ...(confirm && rental ? { targets: targets.value } : {}) }
      })
    if (!active) return
    if (confirm && result.status === 201 && result.data.saved === rows.value.length) {
      emit('saved', result.data.saved)
      return
    }
    if (!Array.isArray(result.data.issues) || result.data.issues.length !== rows.value.length) throw new Error()
    issues.value = result.data.issues
    if (rental && ready.value) {
      if (result.data.targets?.length !== rows.value.length) throw new Error()
      targets.value = result.data.targets
    }
    if (!ready.value) {
      offset.value = 0
      errorsOnly.value = true
      error.value = invalid.value.length + ' baris perlu diperbaiki. Belum ada yang disimpan. Perbaiki data pada baris tersebut di Excel, lalu pilih ulang berkas.'
    }
  } catch (e) {
    if (!active) return
    resetPreview()
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError ? e.message : 'Periksa daftar ' + label + ' sebelum mencoba kembali.'
  } finally { busy.value = false }
}
</script>

<template>
  <details class="card" :aria-busy="busy">
    <summary>Impor {{ label }} dari Excel</summary>
    <p v-if="assets">Masukkan kode dari menu Barang dan nomor unik setiap unit. Hanya unit baru dalam kondisi baik yang dapat ditambahkan. Jika kolom kondisi kosong, unit dicatat sebagai Baik.</p>
    <p v-else-if="prices">Tambahkan satu tarif per barang yang belum punya tarif aktif atau terjadwal. Tarif berlaku sejak Anda menekan Simpan. Gunakan rupiah bulat seperti 10000 atau Rp 10.000,00 dan pilih Harian, Mingguan, atau Bulanan.</p>
    <p v-else-if="catalog">Siapkan kolom kode barang, nama barang, dan satuan di lembar pertama. Gunakan format teks untuk kode seperti 001. Stok, unit sewa, dan tarif dicatat terpisah.</p>
    <p v-else>Siapkan judul kolom di baris pertama lembar pertama. Gunakan format teks untuk nomor WhatsApp agar angka nol di depan tetap ada. Saldo dan transaksi tidak ikut diimpor.</p>
    <p :id="prefix + '-limit'">Berkas .xlsx, maksimal 2 MB dan 200 {{ label }}.</p>
    <p v-if="rental">Ganti data contoh dengan data Usaha Anda. Gunakan format teks untuk kode dan nomor seperti 001.</p>
    <p v-if="error" ref="alert" role="alert" tabindex="-1" class="alert">{{ error }}</p>
    <div class="file-actions">
      <button v-if="rental" class="btn btn-secondary" type="button" :disabled="busy" @click="example">Unduh contoh Excel</button>
      <input :id="prefix + '-excel'" ref="picker" hidden type="file" accept=".xlsx" aria-label="Pilih file Excel" :disabled="busy" @change="load">
      <button class="btn btn-secondary" type="button" :aria-describedby="prefix + '-limit'" :disabled="busy" @click="picker?.click()">{{ filename ? 'Ganti file Excel' : 'Pilih file Excel' }}</button>
    </div>
    <p v-if="filename" class="filename">{{ filename }}</p>
    <template v-if="data.length">
      <p v-if="catalog">Pilih kolom sesuai judulnya di Excel. Semua isian wajib. Kode yang sudah terpakai tidak bisa diimpor lagi.</p>
      <p v-else-if="rental">Cocokkan judul kolom dengan isian di bawah. {{ assets ? 'Kolom kondisi boleh kosong.' : 'Semua kolom wajib diisi.' }}</p>
      <p v-else>Cocokkan judul kolom dengan data pelanggan. Hanya nama yang wajib diisi.</p>
      <div class="mapping">
        <div v-for="(field, i) in fields" :key="field">
          <label :for="prefix + '-column-' + i">{{ field }}</label>
          <select :id="prefix + '-column-' + i" v-model="columns[i]" :disabled="busy" @change="resetPreview">
            <option :value="-1">{{ i >= required ? 'Lewati' : props.kind ? 'Pilih kolom' : 'Pilih kolom nama' }}</option>
            <option v-for="(heading, n) in headings" :key="n" :value="n">{{ n + 1 }}. {{ heading }}</option>
          </select>
        </div>
      </div>
      <div class="preview-actions">
        <button v-if="!ready" type="button" class="btn" :disabled="busy" @click="submit(false)">Periksa {{ rows.length }} {{ label }}</button>
        <button v-else type="button" class="btn" :disabled="busy" @click="submit(true)">Simpan {{ rows.length }} {{ label }}</button>
        <span v-if="ready" role="status">Semua baris siap disimpan.</span>
        <span v-else-if="rows.length > pageSize">Pemeriksaan mencakup seluruh berkas.</span>
      </div>
      <h3 ref="preview" tabindex="-1" class="preview-heading">Pratinjau {{ label }} · {{ rows.length }} baris</h3>
      <div v-if="invalid.length" class="preview-actions">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="errorsOnly = !errorsOnly; offset = 0">
          {{ errorsOnly ? 'Lihat semua baris' : 'Lihat ' + invalid.length + ' baris bermasalah' }}
        </button>
      </div>
      <p v-if="filtered.length > pageSize || invalid.length" role="status">
        {{ errorsOnly ? 'Perlu diperbaiki' : 'Semua data' }} · {{ offset + 1 }}–{{ offset + visible.length }} dari {{ filtered.length }}.
        Nomor baris mengikuti Excel.
      </p>
      <WorkspaceDataTable directory :caption="'Pratinjau ' + label" :headers="['Baris', ...fields, 'Hasil pemeriksaan']">
        <tr v-for="{ row, line, issue } in visible" :key="line">
          <td data-label="Baris">{{ line }}</td>
          <td v-for="(value, j) in row" :key="j" :data-label="fields[j]">
            {{ value || '—' }}
            <strong v-if="props.kind && (j === 0 || (assets && j === 1)) && hiddenCode.test(value)">Kode memuat karakter tak terlihat. Periksa kembali di Excel.</strong>
          </td>
          <td data-label="Hasil" :class="{ problem: issue }">{{ issues.length ? issue || 'Siap' : 'Belum diperiksa' }}</td>
        </tr>
      </WorkspaceDataTable>
      <TablePager :offset="offset" :size="pageSize" :more="offset + pageSize < filtered.length" :busy="busy"
        next-label="Berikutnya" @previous="showPage(offset - pageSize)" @next="showPage(offset + pageSize)" />
    </template>
    <p v-if="busy" role="status">Memproses data {{ label }}…</p>
  </details>
</template>

<style scoped>
.preview-heading { scroll-margin-top: 7rem; }
.problem { color: var(--danger); font-weight: 650; }
.preview-actions { margin-block: .75rem; align-items: center; }
.preview-actions, .file-actions { display: flex; flex-wrap: wrap; gap: .75rem; }
summary { cursor: pointer; font-weight: 650; }
.mapping { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,13rem),1fr)); gap: .8rem; }
label { display: block; margin-bottom: .35rem; }
.mapping > div { min-width: 0; }
input,select { min-width: 0; width: 100%; }
td, .filename { overflow-wrap: anywhere; }
</style>
