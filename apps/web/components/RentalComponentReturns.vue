<script setup lang="ts">
import { continuesReceipts, outcomes, validReceipts, type Outcome, type Receipts } from '~/lib/rentalComponents'

const props = defineProps<{ workspace: string, draft: string, custody: { status: string } | null }>()
const emit = defineEmits<{ resolved: [], recovering: [boolean] }>()
const selected = ref<string[]>([])
const outcome = ref<Outcome>('returned')
const method = ref<'pickup' | 'shipping'>('pickup')
const dispatchDate = ref('')
const notice = ref('')
const receiptDate = new Intl.DateTimeFormat('id-ID', { dateStyle: 'long', timeZone: 'Asia/Jakarta' })
const unknown = ref(false)
const refreshRequested = ref(false)
type Batch = { item_codes: string[], outcome: Outcome, method?: 'pickup' | 'shipping', courier_handover_date?: string }
const attempt = shallowRef<{ key: string, body: Batch } | null>(null)
const { record, pending, error, request } = useComponentRecord<Receipts>(
  () => `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/component-returns`,
  (data, previous): data is Receipts => validReceipts(data, props.workspace, props.draft) &&
    (!previous || continuesReceipts(previous, data)),
  clear
)
function clear() {
  selected.value = []
  outcome.value = 'returned'
  method.value = 'pickup'
  dispatchDate.value = ''
  notice.value = ''
  attempt.value = null
  unknown.value = false
  emit('recovering', false)
}
const openItems = computed(() => record.value?.items.filter(item => !item.outcome) ?? [])
const doneItems = computed(() => record.value?.items.filter(item => item.outcome !== null) ?? [])
const allSelected = computed(() => openItems.value.length > 0 && selected.value.length === openItems.value.length)
const needsDate = computed(() => outcome.value !== 'lost' && method.value === 'shipping' && record.value?.courier_date_basis === 'dispatched')
const canReview = computed(() => !pending.value && !!selected.value.length && (!needsDate.value || !!dispatchDate.value))
const confirmedNames = computed(() => record.value?.items.filter(item => attempt.value?.body.item_codes.includes(item.code)).map(item => item.name).join(', '))

function review() {
  if (!canReview.value || attempt.value || props.custody?.status !== 'out') return
  error.value = ''
  notice.value = ''
  const body: Batch = { item_codes: [...selected.value], outcome: outcome.value }
  if (outcome.value !== 'lost') body.method = method.value
  if (needsDate.value) body.courier_handover_date = dispatchDate.value
  if (!globalThis.crypto?.randomUUID) {
    error.value = 'Browser ini belum dapat membuat kunci pencatatan. Buka aplikasi melalui koneksi aman.'
    return
  }
  attempt.value = { key: crypto.randomUUID(), body }
}

async function submit() {
  const batch = attempt.value
  if (!batch || !record.value || pending.value) return
  emit('recovering', true)
  const status = await request({ body: batch.body, idempotencyKey: batch.key, accept: row => {
    return batch.body.item_codes.every(code => row.items.some(item => item.code === code && item.outcome === batch.body.outcome &&
      (!batch.body.courier_handover_date || item.effective_date === batch.body.courier_handover_date)))
  } })
  if (attempt.value !== batch) return
  if (status === 200) {
    clear()
    notice.value = 'Hasil pemeriksaan barang tersimpan.'
    if (!openItems.value.length) emit('resolved')
  } else if (status >= 500) {
    unknown.value = true
  } else if (status && !unknown.value) {
    attempt.value = null
    emit('recovering', false)
  }
}

async function reload() {
  if (pending.value) return
  const status = await request()
  if (status === 200) {
    const remaining = new Set(openItems.value.map(item => item.code))
    selected.value = selected.value.filter(code => remaining.has(code))
    // A GET proves current item state, but only a replay can confirm the original request.
    if (!unknown.value && attempt.value?.body.item_codes.some(code => !remaining.has(code))) attempt.value = null
    notice.value = 'Daftar hasil pemeriksaan sudah dimuat ulang.'
    if (record.value?.items.length && !openItems.value.length && props.custody?.status === 'out') emit('resolved')
  }
}

// Every successful custody reread supplies a new object, even when the set is still out.
watch(() => props.custody, row => { if (row) refreshRequested.value = true })
watch([refreshRequested, pending], ([refresh, busy]) => {
  if (refresh && !busy) {
    refreshRequested.value = false
    void reload()
  }
})
</script>

<template>
  <div v-if="error" class="alert" role="alert">
    <p>{{ error }}</p>
    <button type="button" class="btn btn-secondary" :disabled="pending" @click="reload">Muat ulang daftar barang</button>
  </div>
  <p v-if="pending && !record" role="status">Memuat daftar barang…</p>
  <slot v-if="record && !record.items.length" />
  <section v-if="record?.items.length" class="checklist" aria-labelledby="item-returns-title">
    <h3 id="item-returns-title">Pengembalian barang dalam set</h3>
    <p role="status">{{ doneItems.length }} dari {{ record.items.length }} barang selesai diperiksa.</p>
    <form v-if="openItems.length && custody?.status === 'out' && !attempt" @submit.prevent="review">
      <fieldset :disabled="pending">
        <legend>Barang yang diperiksa sekarang</legend>
        <button type="button" class="link-button" @click="selected = allSelected ? [] : openItems.map(item => item.code)">{{ allSelected ? 'Batalkan pilihan semua' : 'Pilih semua barang tersisa' }}</button>
        <label v-for="item in openItems" :key="item.code" class="choice">
          <input v-model="selected" type="checkbox" :value="item.code">
          <span>{{ item.name }} <small>({{ item.code }})</small></span>
        </label>
        <div class="field">
          <label for="component-outcome">Kondisi barang pilihan</label>
          <select id="component-outcome" v-model="outcome">
            <option v-for="(label, value) in outcomes" :key="value" :value="value">{{ label }}</option>
          </select>
        </div>
        <div v-if="outcome !== 'lost'" class="field">
          <label for="component-method">Cara pengembalian</label>
          <select id="component-method" v-model="method">
            <option value="pickup">Langsung di tempat (COD)</option>
            <option value="shipping">Pengiriman dengan kurir</option>
          </select>
        </div>
        <div v-if="needsDate" class="field">
          <label for="dispatch-date">Tanggal diserahkan ke kurir (WIB)</label>
          <input id="dispatch-date" v-model="dispatchDate" type="date" required>
        </div>
        <p v-else-if="outcome !== 'lost'" class="small muted">Tanggal pengembalian mengikuti tanggal barang diterima di tempat usaha (WIB).</p>
        <button type="submit" class="btn" :disabled="!canReview">Periksa pilihan</button>
      </fieldset>
    </form>
    <div v-if="attempt" class="note">
      <h4>Konfirmasi hasil pemeriksaan</h4>
      <p>{{ confirmedNames }} · {{ outcomes[attempt.body.outcome] }}</p>
      <p v-if="attempt.body.method">{{ attempt.body.method === 'shipping' ? 'Pengiriman dengan kurir' : 'Langsung di tempat' }}
        <span v-if="attempt.body.courier_handover_date"> · Diserahkan ke kurir {{ attempt.body.courier_handover_date }} (WIB)</span>
      </p>
      <button type="button" class="btn" :disabled="pending" @click="submit">{{ unknown ? 'Kirim ulang catatan yang sama' : 'Simpan hasil pemeriksaan' }}</button>
      <button v-if="!unknown" type="button" class="btn btn-secondary" :disabled="pending" @click="attempt = null">Kembali memilih</button>
    </div>
    <p v-if="notice" class="ok" role="status">{{ notice }}</p>
    <h4 v-if="doneItems.length">Hasil per barang</h4>
    <ul v-if="doneItems.length" class="plain">
      <li v-for="item in doneItems" :key="item.code">
        <strong>{{ item.name }}</strong> ({{ item.code }}) · {{ outcomes[item.outcome!] }}
        <span v-if="item.received_at"> · Diterima {{ receiptDate.format(new Date(item.received_at)) }} (WIB)</span>
        <span v-if="item.effective_date"> · Tanggal untuk hitung denda {{ item.effective_date }} (WIB)</span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.checklist { margin-top: 1rem; border-top: 1px solid #e5e5e5; }
fieldset { margin: 1rem 0; border: 0; padding: 0; min-width: 0; }
legend, h4 { font-weight: 600; padding: 0; margin: 1rem 0 .25rem; }
.choice { display: flex; gap: .6rem; align-items: center; min-height: 44px; cursor: pointer; }
.choice input { width: 1.2rem; height: 1.2rem; accent-color: #171717; flex: none; }
.checklist .btn-secondary { margin-inline-end: .5rem; }
</style>
