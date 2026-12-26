<script setup lang="ts">
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'
import { focusChangeStatus } from '~/lib/focusChangeStatus'

import { formatRateAmount } from '~/lib/billingPeriod'
import { exportExcel } from '~/lib/exportExcel'

definePageMeta({ key: route => route.path })
useHead({ title: 'Pelanggan — UMNIA' })

interface Workspace { id: string, name: string, owner_subject_id: string }
interface CustomerRow { id: string, workspace_id: string, type: string, display_name: string, created_at: string, updated_at: string, deposit_minor?: string, whatsapp?: string, email?: string, due_minor?: string, overdue_minor?: string, pending?: boolean }
interface CustomerList { items: CustomerRow[], can_manage?: boolean, can_adjust_deposit?: boolean, can_view_bills?: boolean }

const PAGE_LIMIT = 50
const NAME_MAX_RUNES = 200
const NAME_ERROR = 'display_name wajib diisi dan maksimal 200 karakter'
const runeLen = (s: string) => [...s].length

// strings.TrimSpace Go: JS trim berbeda — Go memangkas U+0085 tapi TIDAK
// memangkas U+FEFF; JS sebaliknya. Samakan dengan Go sebelum validasi
// panjang (rune) dan pengiriman, supaya server menerima yang klien
// nyatakan valid dan identitas nilai tidak berubah diam-diam.
const GO_TRIM_RE = /^[\t\n\v\f\r \u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]+|[\t\n\v\f\r \u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]+$/g
const trimGoSpace = (s: string) => s.replace(GO_TRIM_RE, '')

// Baris tersimpan minimum: id ada, workspace cocok, display_name string
// dan sama dengan yang dikirim (server hanya trim, tanpa normalisasi lain).
function isValidCustomerRow(row: unknown, ws: string, name: string): row is CustomerRow {
  return !!row && typeof row === 'object' &&
    typeof (row as CustomerRow).id === 'string' && (row as CustomerRow).id !== '' &&
    (row as CustomerRow).workspace_id === ws &&
    (row as CustomerRow).display_name === name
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
const canViewBills = ref(false)
const contact = ref({ whatsapp: '', email: '', address: '' })
const term = ref('')
const filter = ref('all')
const applied = ref({ search: '', filter: 'all' })
const filtered = computed(() => !!applied.value.search || applied.value.filter !== 'all')
function clearSearch() {
  term.value = ''
  filter.value = 'all'
  applied.value = { search: '', filter: 'all' }
}
function clearContact() {
  contact.value.whatsapp = contact.value.email = contact.value.address = ''
}
const changeNotice = ref('')
const changeStatus = ref<HTMLElement>()
const items = ref<CustomerRow[]>([])
const pageOffset = ref(0)
const canAdjust = ref(false)
const exporting = ref(false)
const exportError = ref('')
const historyCustomer = ref<CustomerRow | null>(null)
const selected = ref<CustomerRow | null>(null)
const adjustmentBusy = ref(false)
const adjustmentNotice = ref('')
const direction = ref<'credit' | 'debit'>('credit')
const amount = ref('')
const reason = ref('')
const review = ref<{ direction: 'credit' | 'debit', amount_minor: string, reason: string } | null>(null)
const retryKey = ref('')
const uncertain = ref(false)
const adjustmentError = ref('')
const reviewHeading = ref<HTMLElement>()
const editorHeading = ref<HTMLElement>()
const formatDeposit = (value?: string) => value != null && /^-?\d+$/.test(value) ? formatRateAmount(value, 'IDR') : 'Belum tersedia'
const exportHeaders = ['Nama pelanggan', 'Saldo deposit (Rp)']
const hasMore = ref(false)
const loadingMore = ref(false)
const loadMoreError = ref<string | null>(null)
const reloadError = ref<string | null>(null)
const reloadOffset = ref(0)

const displayName = ref('')
const nameError = ref<string | null>(null)
const formError = ref<string | null>(null)
const formDenied = ref<string | null>(null)
const unknownOutcome = ref(false)
// Kunci kirim ulang (R1-1): sesudah hasil tak diketahui, kirim biasa
// dengan nilai yang sama tidak boleh POST lagi; hanya tombol "Kirim lagi
// (berisiko duplikat)" yang boleh. Nilai yang diubah adalah kiriman baru.
const submitLocked = ref(false)
const lockedPayload = ref('')
const submitBlocked = computed(() => submitLocked.value && trimGoSpace(displayName.value) === lockedPayload.value)
const busy = ref(false)
const saved = ref<CustomerRow | null>(null)
const savedHeading = ref<HTMLElement | null>(null)
const formAlert = ref<HTMLElement | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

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

watch([wsId, () => session?.token.value], async () => {
  items.value = []
  canManage.value = canViewBills.value = false
  clearSearch()
  clearContact()
  changeNotice.value = ''
  workspace.value = null
  historyCustomer.value = null
  selected.value = review.value = null
  canAdjust.value = uncertain.value = adjustmentBusy.value = exporting.value = false
  adjustmentError.value = adjustmentNotice.value = exportError.value = ''
  displayName.value = ''
  listGen++
  postGen++
  loadMoreGen++
  loadingMore.value = false
  loadMoreError.value = null
  submitLocked.value = false
  lockedPayload.value = ''
  saved.value = null
  unknownOutcome.value = false
  if (session?.token.value) await load()
}, { flush: 'sync' })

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
    const list = await readCustomers(0, PAGE_LIMIT + 1)
    if (stale(gen)) return
    showPage(list, 0)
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

async function readCustomers(offset: number, limit: number | 'export', criteria = applied.value) {
  const query = limit === 'export' ? '/export?offset=' + offset : '?limit=' + limit + (offset ? '&offset=' + offset : '')
  const res = await apiFetch<CustomerList>(session, `/api/workspaces/${wsId.value}/customers/search${query}`, {
    method: 'POST', body: criteria
  })
  if (!Array.isArray(res.data?.items) || res.data.items.some(row => row.workspace_id !== wsId.value)) throw new Error('Invalid customer list')
  return res.data
}

function showPage(list: CustomerList, offset: number) {
  reloadError.value = null
  items.value = list.items.slice(0, PAGE_LIMIT)
  pageOffset.value = offset
  hasMore.value = list.items.length > PAGE_LIMIT
  canManage.value = list.can_manage === true
  canViewBills.value = list.can_view_bills === true
  historyCustomer.value = null
  canAdjust.value = list.can_adjust_deposit === true
}

const importKey = ref(0)
async function imported(count: number) {
  importKey.value++
  clearSearch()
  saved.value = null
  changeNotice.value = count + ' pelanggan berhasil diimpor.'
  await refreshListAfterSave()
}

async function changed(notice: string) {
  changeNotice.value = notice
  nextTick(() => focusChangeStatus(changeStatus.value))
  saved.value = null
  await refreshListAfterSave(items.value.length === 1 ? Math.max(0, pageOffset.value - PAGE_LIMIT) : pageOffset.value)
}

async function changePage(offset: number, criteria = applied.value) {
  const s = session
  if (!s || loadingMore.value || offset < 0 || selected.value) return
  const gen = listGen
  const myLoad = ++loadMoreGen
  loadingMore.value = true
  loadMoreError.value = null
  try {
    const list = await readCustomers(offset, PAGE_LIMIT + 1, criteria)
    if (stale(gen) || myLoad !== loadMoreGen) return
    applied.value = criteria
    showPage(list, offset)
  } catch (err) {
    if (stale(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    term.value = applied.value.search
    filter.value = applied.value.filter
    if (err instanceof ApiError) loadMoreError.value = err.message
    else loadMoreError.value = 'Terjadi kesalahan. Coba lagi.'
  } finally {
    // Hanya pemilik flag saat ini yang boleh mematikannya; finally basi
    // tidak boleh mematikan busy milik muat-lebih baru.
    if (myLoad === loadMoreGen) loadingMore.value = false
  }
}

async function refreshListAfterSave(offset = 0) {
  const s = session
  if (!s) return
  const gen = ++listGen
  // Reset daftar yang koheren: muat-lebih lama dibatalkan kepemilikannya
  // dan flag-nya dibersihkan supaya paginasi baru tetap bisa dipakai.
  loadMoreGen++
  loadingMore.value = true
  reloadOffset.value = offset
  loadMoreError.value = null
  reloadError.value = null
  try {
    const list = await readCustomers(offset, PAGE_LIMIT + 1)
    if (stale(gen)) return
    showPage(list, offset)
  } catch (err) {
    if (stale(gen)) return
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    reloadError.value = 'Data tersimpan, tetapi daftar gagal dimuat ulang. Coba muat ulang daftar.'
  } finally {
    if (!stale(gen)) loadingMore.value = false
  }
}

async function downloadCustomers() {
  if (exporting.value || !session) return
  exporting.value = true
  exportError.value = ''
  const gen = postGen
  const token = session.token.value
  try {
    const rows: string[][] = []
    const seen = new Set<string>()
    const batch = 5000
    const criteria = applied.value
    const includeBills = canViewBills.value
    for (let offset = 0; ; offset += batch) {
      const list = await readCustomers(offset, 'export', criteria)
      if (includeBills && !list.can_view_bills) throw new Error()
      if (stalePost(gen) || session.token.value !== token) return
      for (const customer of list.items) {
        if (seen.has(customer.id)) continue
        seen.add(customer.id)
        rows.push([customer.display_name, customer.deposit_minor ?? 'Belum tersedia',
          ...(includeBills ? [customer.due_minor!, customer.overdue_minor!, customer.pending ? 'Ya' : 'Tidak'] : [])])
      }
      if (list.items.length < batch) break
    }
    await exportExcel('pelanggan', includeBills ? [...exportHeaders, 'Piutang (Rp)', 'Jatuh tempo (Rp)', 'Menunggu persetujuan'] : exportHeaders, rows)
  } catch (e) {
    if (stalePost(gen) || session.token.value !== token) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.fullPath)
    else exportError.value = e instanceof ApiError ? e.message : 'Ekspor pelanggan gagal. Coba lagi.'
  } finally { if (!stalePost(gen)) exporting.value = false }
}

function openEditor(row: CustomerRow) {
  if (!canAdjust.value || selected.value) return
  historyCustomer.value = null
  selected.value = row
  direction.value = 'credit'
  amount.value = reason.value = adjustmentError.value = adjustmentNotice.value = ''
  review.value = null
  uncertain.value = false
  nextTick(() => editorHeading.value?.focus())
}

function reviewAdjustment() {
  if (!selected.value || adjustmentBusy.value || uncertain.value) return
  const raw = amount.value.trim()
  const value = raw.replaceAll('.', '')
  if (!/^(?:[1-9]\d*|[1-9]\d{0,2}(?:\.\d{3})+)$/.test(raw) || BigInt(value) > 9223372036854775807n) {
    adjustmentError.value = 'Isi jumlah rupiah positif tanpa pecahan.'
    return
  }
  if (!reason.value.trim() || runeLen(reason.value.trim()) > 300) {
    adjustmentError.value = 'Isi alasan koreksi hingga 300 karakter.'
    return
  }
  if (direction.value === 'debit' && selected.value.deposit_minor != null && BigInt(value) > BigInt(selected.value.deposit_minor)) {
    adjustmentError.value = 'Jumlah pengurangan melebihi saldo deposit pelanggan.'
    return
  }
  adjustmentError.value = ''
  retryKey.value = crypto.randomUUID()
  review.value = { direction: direction.value, amount_minor: value, reason: reason.value.trim() }
  nextTick(() => reviewHeading.value?.focus())
}

async function saveAdjustment() {
  if (!review.value || !selected.value || !session || !canAdjust.value || adjustmentBusy.value) return
  const customer = selected.value
  const gen = postGen
  adjustmentBusy.value = true
  adjustmentError.value = ''
  try {
    const { data, status } = await apiFetch<{ id: string, customer_id: string, balance_minor: string }>(session,
      `/api/workspaces/${wsId.value}/customers/${customer.id}/deposit-adjustments`, {
        method: 'POST', body: review.value, idempotencyKey: retryKey.value
      })
    if (stalePost(gen)) return
    if (![200, 201].includes(status) || !data?.id || data.customer_id !== customer.id || !/^\d+$/.test(data.balance_minor)) throw new Error('Invalid receipt')
    const row = items.value.find(item => item.id === customer.id)
    if (row) row.deposit_minor = undefined
    adjustmentNotice.value = `Koreksi deposit ${customer.display_name} tersimpan. Saldo setelah koreksi ${formatDeposit(data.balance_minor)}.`
    historyCustomer.value = null
    selected.value = review.value = null
    uncertain.value = false
    await refreshListAfterSave(pageOffset.value)
  } catch (e) {
    if (stalePost(gen)) return
    if (e instanceof ApiError && e.status === 401) { redirectToLogin(session, route.fullPath); return }
    if (e instanceof ApiError && [400, 403, 404, 409, 422].includes(e.status)) {
      adjustmentError.value = e.message
      review.value = null
      uncertain.value = false
      if (e.status === 403) canAdjust.value = false
    } else {
      uncertain.value = true
      adjustmentError.value = 'Hasil koreksi belum diketahui. Periksa kembali dengan permintaan yang sama agar saldo tidak dikoreksi dua kali.'
    }
  } finally { if (!stalePost(gen)) adjustmentBusy.value = false }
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
  const name = trimGoSpace(displayName.value)
  if (!resend && submitLocked.value && name === lockedPayload.value) return
  nameError.value = null
  formError.value = null
  formDenied.value = null
  if (name === '' || runeLen(name) > NAME_MAX_RUNES) {
    nameError.value = NAME_ERROR
    await nextTick()
    nameInput.value?.focus()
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
    const { status, data } = await apiFetch<CustomerRow>(s, `/api/workspaces/${wsId.value}/customers`, {
      method: 'POST',
      body: { display_name: name, ...(canManage.value && Object.values(contact.value).some(v => v.trim()) ? { contact: contact.value } : {}) }
    })
    if (stalePost(gen)) return
    // Hanya 201 dengan baris yang valid yang mengonfirmasi simpan.
    if (status !== 201 || !isValidCustomerRow(data, wsId.value, name)) {
      setUnknownOutcome(name, gen)
      return
    }
    saved.value = data
    clearContact()
    clearSearch()
    displayName.value = ''
    unknownOutcome.value = false
    submitLocked.value = false
    lockedPayload.value = ''
    items.value = []
    pageOffset.value = 0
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
      // Hanya pesan field yang dikenal yang diasosiasikan ke field;
      // 400 gabungan/tak terstruktur memakai alert level formulir.
      // Kegagalan yang diketahui mengembalikan formulir ke keadaan
      // koreksi normal: kunci kirim ulang dibuka.
      submitLocked.value = false
      lockedPayload.value = ''
      if (err.message === NAME_ERROR) {
        nameError.value = err.message
        await nextTick()
        if (!stalePost(gen)) nameInput.value?.focus()
      } else {
        formError.value = err.message
        await nextTick()
        if (!stalePost(gen)) formAlert.value?.focus()
      }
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
    // 500/502/jaringan: hasil tidak diketahui, mungkin sudah tersimpan.
    setUnknownOutcome(name, gen)
  } finally {
    inFlight = false
    busy.value = false
  }
}

async function resendCreate() {
  await submitCreate(true)
}
</script>

<template>
  <main id="konten" class="page">
    <h1>Pelanggan</h1>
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
        

        <MasterImport v-if="canManage" :key="[wsId, session?.subjectId.value, importKey].join(':')" :workspace="wsId" @saved="imported" />
        <section class="card" aria-labelledby="list-heading">
          <div class="directory-heading">
            <h2 id="list-heading">Daftar pelanggan</h2>
            <a class="btn btn-secondary" href="#add-heading">Tambah pelanggan</a>
          </div>
          <p v-if="changeNotice" ref="changeStatus" tabindex="-1" role="status">{{ changeNotice }}</p>
          <p v-if="reloadError" class="alert" role="alert">
            {{ reloadError }}
            <button type="button" class="btn btn-secondary" @click="refreshListAfterSave(reloadOffset)">Muat ulang daftar</button>
          </p>
          <form class="filters" role="search" aria-label="Pencarian pelanggan" @submit.prevent="changePage(0, { search: term.trim(), filter })">
            <label>Cari pelanggan
              <input v-model="term" type="search" maxlength="200" autocomplete="off" :placeholder="canManage ? 'Nama, WhatsApp, email, atau alamat' : 'Nama'">
            </label>
            <label>Tampilkan
              <select v-model="filter">
                <option value="all">Semua pelanggan</option>
                <option v-if="canManage" value="contact">Punya kontak</option>
                <option v-if="canManage" value="no_contact">Belum ada kontak</option>
                <option v-if="canViewBills" value="outstanding">Punya sisa tagihan</option>
                <option v-if="canViewBills" value="overdue">Sudah jatuh tempo</option>
                <option v-if="canViewBills" value="pending">Menunggu persetujuan</option>
              </select>
            </label>
            <button class="btn" :disabled="loadingMore || !!selected || exporting">Cari</button>
            <button type="button" class="btn btn-secondary" :disabled="loadingMore || !!selected || exporting" @click="term = ''; filter = 'all'; changePage(0, {search: '', filter: 'all'})">Atur ulang</button>
          </form>
          <p v-if="canViewBills" class="muted">Piutang rupiah dihitung sejak serah terima. Periksa pembayaran yang menunggu persetujuan sebelum menagih.</p>
          <p v-if="filtered" role="status">Filter aktif. Excel mengikuti hasil pencarian tanpa data kontak.</p>
          <WorkspaceDataTable directory caption="Daftar pelanggan dan saldo deposit rupiah" :headers="[...exportHeaders, ...(canViewBills ? ['Piutang sewa'] : []), ...(canManage ? ['Tindakan'] : [])]">
            <template #tools>
              <button type="button" class="btn btn-secondary" :disabled="exporting || loadingMore || !items.length" @click="downloadCustomers">{{ exporting ? 'Menyiapkan Excel…' : 'Ekspor Excel' }}</button>
            </template>
            <tr v-for="c in items" :key="c.id">
              <td data-label="Nama pelanggan" class="record-name"><NuxtLink :to="`/workspaces/${wsId}/customer-profile/${c.id}`">{{ c.display_name }}</NuxtLink>
                <small v-if="c.whatsapp">WhatsApp {{ c.whatsapp }}</small>
                <small v-if="c.email">{{ c.email }}</small>
              </td>
              <td data-label="Saldo deposit" class="deposit-value">
                <div class="deposit-cell">
                  <strong>{{ formatDeposit(c.deposit_minor) }}</strong>
                  <button class="btn btn-secondary" type="button" :aria-label="`Riwayat deposit ${c.display_name}`" :disabled="!!selected || loadingMore" :aria-expanded="historyCustomer === c" @click="historyCustomer = historyCustomer === c ? null : c">{{ historyCustomer === c ? 'Tutup riwayat' : 'Riwayat deposit' }}</button>
                  <button v-if="canAdjust" class="btn btn-secondary" type="button" :aria-label="`Koreksi saldo ${c.display_name}`" :disabled="!!selected || loadingMore || c.deposit_minor == null" @click="openEditor(c)">Koreksi saldo</button>
                </div>
              </td>
              <td v-if="canViewBills" data-label="Piutang sewa">
                <div>
                  <strong>{{ formatDeposit(c.due_minor) }}</strong>
                  <small v-if="c.overdue_minor && c.overdue_minor !== '0'" class="overdue">Jatuh tempo {{ formatDeposit(c.overdue_minor) }}</small>
                  <small v-if="c.pending">Periksa usulan pembayaran</small>
                </div>
              </td>
              <td data-label="Tindakan" v-if="canManage"><MasterRecordActions :row="c" :disabled="!!selected || loadingMore || busy" @saved="changed" /></td>
            </tr>
          </WorkspaceDataTable>
          <p v-if="!items.length && !reloadError" class="muted">{{ filtered ? 'Tidak ada pelanggan yang cocok.' : 'Belum ada pelanggan.' }}</p>
          <p v-if="exportError || loadMoreError" class="alert" role="alert">{{ exportError || loadMoreError }}</p>
          <nav v-if="items.length || pageOffset" class="customer-paging" aria-label="Halaman daftar pelanggan">
            <button type="button" class="btn btn-secondary" :disabled="!pageOffset || loadingMore || !!selected" @click="changePage(pageOffset - PAGE_LIMIT)">Sebelumnya</button>
            <span aria-live="polite">Halaman {{ Math.floor(pageOffset / PAGE_LIMIT) + 1 }}</span>
            <button type="button" class="btn btn-secondary" :disabled="!hasMore || loadingMore || !!selected" @click="changePage(pageOffset + PAGE_LIMIT)">{{ loadingMore ? 'Memuat…' : 'Berikutnya' }}</button>
          </nav>
          <p v-if="adjustmentNotice" class="alert alert-ok" role="status">{{ adjustmentNotice }}</p>
          <CustomerDepositHistory v-if="historyCustomer && items.includes(historyCustomer) && !selected" :key="historyCustomer.id" :workspace="wsId" :customer="historyCustomer.id" :name="historyCustomer.display_name" @close="historyCustomer = null" />
          <section v-if="selected" class="card deposit-editor" aria-labelledby="edit-saldo">
            <h3 id="edit-saldo" ref="editorHeading" tabindex="-1">Koreksi saldo · {{ selected.display_name }}</h3>
            <p>Saldo deposit saat ini <strong>{{ formatDeposit(selected.deposit_minor) }}</strong></p>
            <p v-if="adjustmentError" class="alert" role="alert">{{ adjustmentError }}</p>
            <form v-if="!review && canAdjust" @submit.prevent="reviewAdjustment">
              <div class="field"><label for="deposit-direction">Jenis koreksi</label><select id="deposit-direction" v-model="direction"><option value="credit">Tambah saldo</option><option value="debit">Kurangi saldo</option></select></div>
              <div class="field"><label for="deposit-amount">Jumlah koreksi (Rp)</label><input id="deposit-amount" v-model="amount" required maxlength="25" inputmode="numeric" placeholder="Contoh: 20.000"></div>
              <div class="field"><label for="deposit-reason">Alasan koreksi</label><textarea id="deposit-reason" v-model="reason" required maxlength="300" rows="2"></textarea></div>
              <button class="btn">Periksa koreksi</button>
            </form>
            <div v-if="review">
              <h4 ref="reviewHeading" tabindex="-1">Konfirmasi koreksi deposit</h4>
              <p>{{ review.direction === 'credit' ? 'Tambah' : 'Kurangi' }} saldo sebesar <strong>{{ formatDeposit(review.amount_minor) }}</strong>. Alasan: {{ review.reason }}</p>
              <p>Koreksi ini akan dicatat dalam riwayat saldo pelanggan.</p>
              <button type="button" class="btn" :disabled="adjustmentBusy" @click="saveAdjustment">{{ adjustmentBusy ? 'Menyimpan…' : uncertain ? 'Periksa kembali koreksi yang sama' : 'Simpan koreksi' }}</button>
              <button v-if="!uncertain" class="btn btn-secondary" type="button" :disabled="adjustmentBusy" @click="review = null">Ubah isian</button>
            </div>
            <button v-if="!uncertain" class="btn btn-secondary" type="button" :disabled="adjustmentBusy" @click="selected = null">Tutup koreksi</button>
          </section>
        </section>

        <section class="card" aria-labelledby="add-heading">
          <h2 id="add-heading" tabindex="-1">Tambah pelanggan</h2>
          <p class="small muted">
            Masukkan nama yang biasa digunakan pelanggan saat menyewa.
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
              <label for="customer-name">Nama pelanggan</label>
              <input
                id="customer-name"
                ref="nameInput"
                v-model="displayName"
                type="text"
                autocomplete="off"
                :aria-invalid="nameError !== null"
                :aria-describedby="nameError ? 'customer-name-error' : undefined"
              >
              <p v-if="nameError" id="customer-name-error" class="field-error">{{ nameError }}</p>
              <p v-else class="hint">Maksimal 200 karakter. Nama yang sama boleh dipakai lebih dari sekali.</p>
            </div>
            <CustomerContactFields v-if="canManage" v-model="contact" :disabled="busy || submitBlocked" />
            <button type="submit" class="btn" :disabled="busy || submitBlocked">
              {{ busy ? 'Menyimpan…' : 'Simpan pelanggan' }}
            </button>
          </form>

          <div v-if="saved" class="card alert-ok" aria-labelledby="saved-heading">
            <h3 id="saved-heading" ref="savedHeading" tabindex="-1">Pelanggan tersimpan</h3>
            <p>
              <strong>{{ saved.display_name }}</strong> sudah tersimpan.
            </p>
          </div>
        </section>
      </template>
    </template>
  </main>
</template>

<style scoped>
.filters { display:flex; flex-wrap:wrap; gap:.75rem; align-items:end; margin-block:1rem }
.filters label { display:grid; gap:.35rem; flex:1 1 13rem; min-width:0 }
.filters label:first-child { flex-basis:19rem }
.filters :is(input,select) { width:100%; min-width:0 }
td small { display:block; font-weight:400; color:var(--muted); overflow-wrap:anywhere }
td .overdue { color:var(--link); font-weight:700 }
@container directory (max-width: 44rem) { td.record-name > * { grid-column:2 } }
.deposit-cell { display: flex; flex-direction: column; align-items: flex-start; gap: .35rem; }
.deposit-value { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.customer-paging { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: .75rem; margin-top: 1rem; }
.customer-paging .btn, td .btn { margin: 0; }
.deposit-editor button + button { margin-inline-start: .5rem; }
.sr-only { position: absolute; width: 1px; height: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
