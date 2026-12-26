<script setup lang="ts">
// Barang katalog workspace (GET/POST /workspaces/{id}/catalog/items).
// Server
// otoritatif: baca butuh view_workspace, simpan butuh manage_business_data;
// kasir melihat formulir dan menerima 403 saat simpan. SKU dipertahankan
// apa adanya (trim saja, tanpa uppercase); duplikat SKU menjadi 409.
// Hanya 201 dengan baris yang valid yang mengonfirmasi simpan; create
// TIDAK idempotent (R1).
import { trimGoSpace } from '~/lib/trimGoSpace'
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'
import { focusChangeStatus } from '~/lib/focusChangeStatus'

useHead({ title: 'Barang — UMNIA' })

interface Workspace { id: string, name: string, owner_subject_id: string }
interface CatalogRow { id: string, workspace_id: string, sku: string, name: string, unit: string, status: string, revision: number, created_at: string, updated_at: string }

const PAGE_LIMIT = 50
const SKU_MAX_RUNES = 64
const NAME_MAX_RUNES = 200
const UNIT_MAX_RUNES = 32
const SKU_CONFLICT = 'sku sudah dipakai di usaha ini'
const runeLen = (s: string) => [...s].length

// Baris tersimpan minimum: id ada, workspace cocok, ketiga field string
// dan sama dengan yang dikirim (server hanya trim, tanpa normalisasi lain).
function isValidCatalogRow(row: unknown, ws: string, sku: string, name: string, unit: string): row is CatalogRow {
  return !!row && typeof row === 'object' &&
    typeof (row as CatalogRow).id === 'string' && (row as CatalogRow).id !== '' &&
    (row as CatalogRow).workspace_id === ws &&
    (row as CatalogRow).sku === sku &&
    (row as CatalogRow).name === name &&
    (row as CatalogRow).unit === unit
}

const route = useRoute()
const session = useNuxtApp().$session ?? null
const wsId = computed(() => String(route.params.id ?? ''))

const checking = ref(true)
const loading = ref(false)
const pageError = ref<string | null>(null)
const noPermission = ref(false)
const workspace = ref<Workspace | null>(null)
const canManage = ref(false)
const changeNotice = ref('')
const changeStatus = ref<HTMLElement>()
const items = ref<CatalogRow[]>([])
const pageOffset = ref(0)
const nextOffset = ref(0)
const hasMore = ref(false)
const loadingMore = ref(false)
const loadMoreError = ref<string | null>(null)
const reloadError = ref<string | null>(null)

const sku = ref('')
const itemName = ref('')
const unit = ref('')
const skuError = ref<string | null>(null)
const nameError = ref<string | null>(null)
const unitError = ref<string | null>(null)
const formError = ref<string | null>(null)
const formDenied = ref<string | null>(null)
const unknownOutcome = ref(false)
// Kunci kirim ulang (R1-1): sesudah hasil tak diketahui, kirim biasa
// dengan nilai yang sama tidak boleh POST lagi; hanya tombol "Kirim lagi
// (berisiko duplikat)" yang boleh. Nilai yang diubah adalah kiriman baru.
const submitLocked = ref(false)
const lockedPayload = ref('')
const submitBlocked = computed(() => submitLocked.value && JSON.stringify([trimGoSpace(sku.value), trimGoSpace(itemName.value), trimGoSpace(unit.value)]) === lockedPayload.value)
const busy = ref(false)
const saved = ref<CatalogRow | null>(null)
const savedHeading = ref<HTMLElement | null>(null)
const formAlert = ref<HTMLElement | null>(null)
const skuInput = ref<HTMLInputElement | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)
const unitInput = ref<HTMLInputElement | null>(null)

// Penjaga generasi: hasil muat yang tiba sesudah reset/create/pindah
// workspace/logout diabaikan; muat-lebih lama tidak boleh menempel ke
// prefix baru. inFlight dijaga sinkron (bukan hanya tombol disabled).
// postGen: kepemilikan POST — kelanjutan POST basi (sukses, galat,
// nextTick, refresh) tidak boleh menyentuh halaman/sesi/daftar pengganti.
// loadMoreGen: kepemilikan flag loadingMore — finally basi tidak boleh
// menghapus busy milik permintaan baru, dan reset daftar membersihkannya.
let listGen = 0
let postGen = 0
let loadMoreGen = 0
let inFlight = false

function stale(gen: number) {
  return gen !== listGen
}

function stalePost(gen: number) {
  return gen !== postGen
}

onMounted(async () => {
  if (!session?.token.value) {
    navigateTo(loginUrl(route.fullPath))
    return
  }
  checking.value = false
  await load()
})

watch(wsId, async () => {
  canManage.value = false
  changeNotice.value = ''
  listGen++
  postGen++
  loadMoreGen++
  loadingMore.value = false
  loadMoreError.value = null
  submitLocked.value = false
  lockedPayload.value = ''
  saved.value = null
  unknownOutcome.value = false
  await load()
})

onUnmounted(() => {
  listGen++
  postGen++
  loadMoreGen++
})

async function load() {
  const s = session
  if (!s) return
  const gen = ++listGen
  loadMoreGen++
  loadingMore.value = false
  loadMoreError.value = null
  loading.value = true
  pageError.value = null
  noPermission.value = false
  reloadError.value = null
  try {
    const ws = await apiFetch<Workspace>(s, `/api/workspaces/${wsId.value}`)
    if (stale(gen)) return
    workspace.value = ws.data
    const list = await apiFetch<{ items: CatalogRow[], can_manage?: boolean }>(s, `/api/workspaces/${wsId.value}/catalog/items?limit=${PAGE_LIMIT}`)
    if (stale(gen)) return
    canManage.value = list.data.can_manage === true
    items.value = list.data.items
    pageOffset.value = 0
    nextOffset.value = list.data.items.length
    hasMore.value = list.data.items.length === PAGE_LIMIT
  } catch (err) {
    if (stale(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    if (err instanceof ApiError && err.status === 403) {
      noPermission.value = true
      pageError.value = err.message
      return
    }
    if (err instanceof ApiError) pageError.value = err.message
    else pageError.value = 'Terjadi kesalahan. Coba lagi.'
  } finally {
    if (!stale(gen)) loading.value = false
  }
}

async function loadMore(back = false) {
  const s = session
  if (!s || loadingMore.value || (back ? pageOffset.value === 0 : !hasMore.value)) return
  const gen = listGen
  const myLoad = ++loadMoreGen
  const wantOffset = back ? Math.max(0, pageOffset.value - PAGE_LIMIT) : nextOffset.value
  loadingMore.value = true
  loadMoreError.value = null
  try {
    const res = await apiFetch<{ items: CatalogRow[], can_manage?: boolean }>(s, `/api/workspaces/${wsId.value}/catalog/items?limit=${PAGE_LIMIT}&offset=${wantOffset}`)
    if (stale(gen)) return
    if (!back && res.data.items.length === 0) {
      hasMore.value = false
      return
    }
    canManage.value = res.data.can_manage === true
    items.value = res.data.items
    pageOffset.value = wantOffset
    nextOffset.value = wantOffset + res.data.items.length
    hasMore.value = res.data.items.length === PAGE_LIMIT
  } catch (err) {
    if (stale(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    if (err instanceof ApiError) loadMoreError.value = err.message
    else loadMoreError.value = 'Terjadi kesalahan. Coba lagi.'
  } finally {
    // Hanya pemilik flag saat ini yang boleh mematikannya; finally basi
    // tidak boleh mematikan busy milik muat-lebih baru.
    if (myLoad === loadMoreGen) loadingMore.value = false
  }
}

async function refreshListAfterSave() {
  const s = session
  if (!s) return
  const gen = ++listGen
  // Reset daftar yang koheren: muat-lebih lama dibatalkan kepemilikannya
  // dan flag-nya dibersihkan supaya paginasi baru tetap bisa dipakai.
  loadMoreGen++
  loadingMore.value = false
  loadMoreError.value = null
  reloadError.value = null
  try {
    const list = await apiFetch<{ items: CatalogRow[], can_manage?: boolean }>(s, `/api/workspaces/${wsId.value}/catalog/items?limit=${PAGE_LIMIT}`)
    if (stale(gen)) return
    canManage.value = list.data.can_manage === true
    items.value = list.data.items
    pageOffset.value = 0
    nextOffset.value = list.data.items.length
    hasMore.value = list.data.items.length === PAGE_LIMIT
  } catch (err) {
    if (stale(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    reloadError.value = 'Data tersimpan, tetapi daftar gagal dimuat ulang. Coba muat ulang daftar.'
  }
}

// Hasil tak diketahui (jaringan/timeout/500/502, status sukses yang tak
// terduga, atau baris 201 yang cacat): pertahankan isian, kunci kirim
// biasa atas nilai yang sama, tanpa ulang otomatis.
function setUnknownOutcome(payload: string, gen: number) {
  unknownOutcome.value = true
  submitLocked.value = true
  lockedPayload.value = payload
  nextTick().then(() => {
    if (!stalePost(gen)) formAlert.value?.focus()
  })
}

async function submitCreate(resend = false) {
  const s = session
  if (!s || inFlight) return
  const vSku = trimGoSpace(sku.value)
  const vName = trimGoSpace(itemName.value)
  const vUnit = trimGoSpace(unit.value)
  const payloadKey = JSON.stringify([vSku, vName, vUnit])
  if (!resend && submitLocked.value && payloadKey === lockedPayload.value) return
  skuError.value = null
  nameError.value = null
  unitError.value = null
  formError.value = null
  formDenied.value = null
  let firstBad: HTMLInputElement | null = null
  if (vSku === '' || runeLen(vSku) > SKU_MAX_RUNES) {
    skuError.value = 'Kode barang (SKU) wajib diisi dan maksimal 64 karakter'
    firstBad = skuInput.value
  }
  if (vName === '' || runeLen(vName) > NAME_MAX_RUNES) {
    nameError.value = 'Nama barang wajib diisi dan maksimal 200 karakter'
    if (!firstBad) firstBad = nameInput.value
  }
  if (vUnit === '' || runeLen(vUnit) > UNIT_MAX_RUNES) {
    unitError.value = 'Satuan wajib diisi dan maksimal 32 karakter'
    if (!firstBad) firstBad = unitInput.value
  }
  if (firstBad) {
    await nextTick()
    firstBad.focus()
    return
  }
  const gen = postGen
  // Kiriman baru yang lolos validasi: kunci lama dibuka, banner tak
  // diketahui ditutup, lalu POST dikirim.
  submitLocked.value = false
  lockedPayload.value = ''
  unknownOutcome.value = false
  inFlight = true
  busy.value = true
  try {
    const { status, data } = await apiFetch<CatalogRow>(s, `/api/workspaces/${wsId.value}/catalog/items`, {
      method: 'POST',
      body: { sku: vSku, name: vName, unit: vUnit }
    })
    if (stalePost(gen)) return
    // Hanya 201 dengan baris yang valid yang mengonfirmasi simpan.
    if (status !== 201 || !isValidCatalogRow(data, wsId.value, vSku, vName, vUnit)) {
      setUnknownOutcome(payloadKey, gen)
      return
    }
    saved.value = data
    sku.value = ''
    itemName.value = ''
    unit.value = ''
    unknownOutcome.value = false
    submitLocked.value = false
    lockedPayload.value = ''
    items.value = []
    pageOffset.value = 0
  nextOffset.value = 0
    hasMore.value = false
    await nextTick()
    if (stalePost(gen)) return
    savedHeading.value?.focus()
    await refreshListAfterSave()
  } catch (err) {
    if (stalePost(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    if (err instanceof ApiError && err.status === 400) {
      // Pesan 400 katalog mencakup tiga field sekaligus: jangan
      // mendiagnosis satu field secara salah — tampilkan level formulir.
      // Kegagalan yang diketahui mengembalikan formulir ke keadaan
      // koreksi normal: kunci kirim ulang dibuka.
      submitLocked.value = false
      lockedPayload.value = ''
      formError.value = err.message
      await nextTick()
      if (!stalePost(gen)) formAlert.value?.focus()
      return
    }
    if (err instanceof ApiError && err.status === 403) {
      // Hasil izin formulir: data/daftar tetap, sesi tidak dibersihkan.
      submitLocked.value = false
      lockedPayload.value = ''
      formDenied.value = err.message
      await nextTick()
      if (!stalePost(gen)) formAlert.value?.focus()
      return
    }
    if (err instanceof ApiError && err.status === 409) {
      submitLocked.value = false
      lockedPayload.value = ''
      skuError.value = SKU_CONFLICT
      await nextTick()
      if (!stalePost(gen)) skuInput.value?.focus()
      return
    }
    // 500/502/jaringan: hasil tidak diketahui, mungkin sudah tersimpan.
    setUnknownOutcome(payloadKey, gen)
  } finally {
    inFlight = false
    busy.value = false
  }
}

async function resendCreate() {
  await submitCreate(true)
}
async function changed(notice: string) {
  changeNotice.value = notice
  nextTick(() => focusChangeStatus(changeStatus.value))
  saved.value = null
  await refreshListAfterSave()
}

const importKey = ref(0)
async function imported(count: number) {
  importKey.value++
  await changed(count + ' barang berhasil diimpor.')
}

const tableHeaders = ['Kode barang', 'Nama', 'Satuan']
function exportCells(row: CatalogRow): string[] {
  return [row.sku, row.name, row.unit]
}
</script>

<template>
  <main id="konten" class="page">
    <h1>Barang</h1>
    <p v-if="checking">Memeriksa sesi masuk…</p>
    <template v-else>
      <p v-if="loading" role="status">Memuat…</p>
      <div v-else-if="noPermission" class="alert" role="alert">
        <h2>Tidak ada izin</h2>
        <p>{{ pageError }}</p>
        <p>
          <NuxtLink :to="`/workspaces/${wsId}/modules`">Lihat fitur usaha</NuxtLink>
        </p>
      </div>
      <div v-else-if="pageError" class="alert" role="alert">
        <h2>Ada masalah</h2>
        <p>{{ pageError }}</p>
        <p><button type="button" class="btn btn-secondary" @click="load">Coba lagi</button></p>
      </div>
      <template v-else-if="workspace">
        <p class="tagline">Usaha: <strong>{{ workspace.name }}</strong></p>
        

        <MasterImport v-if="canManage" kind="catalog" :key="[wsId, session?.subjectId.value, importKey].join(':')" :workspace="wsId" @saved="imported" />
        <section class="card" aria-labelledby="list-heading">
          <div class="directory-heading">
            <h2 id="list-heading">Daftar barang</h2>
            <a class="btn btn-secondary" href="#add-heading">Tambah barang</a>
          </div>
          <p v-if="changeNotice" ref="changeStatus" tabindex="-1" role="status">{{ changeNotice }}</p>
          <p v-if="reloadError" class="alert" role="alert">
            {{ reloadError }}
            <button type="button" class="btn btn-secondary" @click="refreshListAfterSave">Muat ulang daftar</button>
          </p>
          <p v-if="items.length === 0 && !reloadError" class="muted">Belum ada barang.</p>
          <WorkspaceDataTable directory v-else caption="Daftar barang" :headers="canManage ? [...tableHeaders, 'Tindakan'] : tableHeaders">
            <template #tools><TableExcelButton :path="`/api/workspaces/${wsId}/catalog/items`" filename="barang" :headers="tableHeaders" :cells="exportCells" /></template>
            <tr v-for="row in items" :key="row.id">
                <td data-label="Kode barang">{{ row.sku }}</td>
                <td data-label="Nama barang" class="record-name">{{ row.name }}</td>
                <td data-label="Satuan">{{ row.unit }}</td>
                <td data-label="Tindakan" v-if="canManage"><MasterRecordActions :row="row" :disabled="loadingMore || busy" @saved="changed" /></td>
            </tr>
          </WorkspaceDataTable>
          <p v-if="loadMoreError" class="alert" role="alert">{{ loadMoreError }}</p>
          <TablePager :offset="pageOffset" :size="PAGE_LIMIT" :more="hasMore" :busy="loadingMore" @previous="loadMore(true)" @next="loadMore()" />
        </section>

        <section class="card" aria-labelledby="add-heading">
          <h2 id="add-heading" tabindex="-1">Tambah barang</h2>
          <p class="small muted">
            Daftarkan jenis barang sekali saja. Jumlah barang dan nomor tiap unit dicatat terpisah.
          </p>
          <div v-if="formDenied" ref="formAlert" class="alert" role="alert" tabindex="-1">
            <p>{{ formDenied }}</p>
          </div>
          <div v-else-if="formError" ref="formAlert" class="alert" role="alert" tabindex="-1">
            <p>{{ formError }}</p>
          </div>
          <div v-if="unknownOutcome" ref="formAlert" class="alert" role="alert" tabindex="-1">
            <h3>Hasil penyimpanan tidak diketahui</h3>
            <p>
              Permintaan mungkin sudah tersimpan atau belum. Daftar yang tampil mungkin hanya
              sebagian; data yang belum terlihat tetap mungkin sudah tersimpan. Periksa daftar
              sebelum mengirim lagi — pengiriman ulang dapat membuat duplikat.
            </p>
            <p>
              <button type="button" class="btn btn-secondary" @click="load">Muat ulang daftar</button>
              <button type="button" class="btn btn-secondary" @click="resendCreate">Kirim lagi (berisiko duplikat)</button>
            </p>
          </div>
          <form @submit.prevent="submitCreate()" novalidate>
            <div class="field">
              <label for="item-sku">Kode barang (SKU)</label>
              <input
                id="item-sku"
                ref="skuInput"
                v-model="sku"
                type="text"
                autocomplete="off"
                :aria-invalid="skuError !== null"
                :aria-describedby="skuError ? 'item-sku-error' : undefined"
              >
              <p v-if="skuError" id="item-sku-error" class="field-error">{{ skuError }}</p>
              <p v-else class="hint">Maksimal 64 karakter. Huruf besar/kecil dibedakan.</p>
            </div>
            <div class="field">
              <label for="item-name">Nama barang</label>
              <input
                id="item-name"
                ref="nameInput"
                v-model="itemName"
                type="text"
                autocomplete="off"
                :aria-invalid="nameError !== null"
                :aria-describedby="nameError ? 'item-name-error' : undefined"
              >
              <p v-if="nameError" id="item-name-error" class="field-error">{{ nameError }}</p>
              <p v-else class="hint">Maksimal 200 karakter.</p>
            </div>
            <div class="field">
              <label for="item-unit">Satuan</label>
              <input
                id="item-unit"
                ref="unitInput"
                v-model="unit"
                type="text"
                autocomplete="off"
                :aria-invalid="unitError !== null"
                :aria-describedby="unitError ? 'item-unit-error' : undefined"
              >
              <p v-if="unitError" id="item-unit-error" class="field-error">{{ unitError }}</p>
              <p v-else class="hint">Contoh satuan: buah, kilogram, atau dus. Maksimal 32 karakter.</p>
            </div>
            <button type="submit" class="btn" :disabled="busy || submitBlocked">
              {{ busy ? 'Menyimpan…' : 'Simpan barang' }}
            </button>
          </form>

          <div v-if="saved" class="card alert-ok" aria-labelledby="saved-heading">
            <h3 id="saved-heading" ref="savedHeading" tabindex="-1">Barang tersimpan</h3>
            <p>
              <strong>{{ saved.sku }}</strong> — {{ saved.name }} ({{ saved.unit }}) sudah tersimpan.
            </p>
          </div>
        </section>
      </template>
    </template>
  </main>
</template>
