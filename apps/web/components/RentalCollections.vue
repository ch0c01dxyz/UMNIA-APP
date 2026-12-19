<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { collectionDate, scheduleLabel } from '~/lib/collectionSchedule'
import { formatRateAmount } from '~/lib/billingPeriod'

type Schedule = { follow_up: string | null, promised_on: string | null }
type Entry = Schedule & { revision: number, note: string, recorded_at: string, mine: boolean }
type History = Schedule & {
  has_more: boolean, today: string, revision: number, pending: boolean, outstanding_minor: string, rows: Entry[]
}
const props = defineProps<{ workspace: string, draft: string }>()
const session = useNuxtApp().$session
const path = `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/collections`
const history = ref<History>()
const note = ref('')
const follow = ref('')
const promise = ref('')
const busy = ref(false)
const page = ref(1)
const error = ref('')
const saved = ref(false)
const paid = computed(() => history.value?.outstanding_minor === '0')
let active = true
onBeforeUnmount(() => { active = false })
const time = (v: string) => new Date(v).toLocaleString('id-ID', {
  timeZone: 'Asia/Jakarta', dateStyle: 'medium', timeStyle: 'short'
}) + ' WIB'

async function load(n = 1, save = false) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  saved.value = false
  const previous = history.value
  try {
    const { data } = await apiFetch<History>(session, save ? path : path + '?page=' + n, save ? {
      method: 'POST', body: {
        revision: previous?.revision, outstanding_minor: previous?.outstanding_minor,
        note: note.value, follow_up: follow.value, promised_on: promise.value
      }
    } : {})
    if (!active) return
    history.value = data
    page.value = n
    if (save || previous?.revision !== data.revision) {
      follow.value = data.follow_up ?? ''
      promise.value = data.promised_on ?? ''
    }
    if (save) {
      note.value = ''
      saved.value = true
    }
  } catch (e) {
    if (e instanceof ApiError && [401, 403].includes(e.status)) history.value = undefined
    error.value = e instanceof ApiError ? e.message : 'Periksa koneksi dan muat ulang riwayat sebelum mencoba lagi.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="card collections" aria-labelledby="collection-heading" :aria-busy="busy">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="collection-heading">Riwayat penagihan</h2>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load()">{{ history ? 'Muat ulang riwayat' : 'Buka riwayat penagihan' }}</button>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="history">
      <div class="schedule">
        <strong>{{ paid ? 'Lunas' : 'Sisa tagihan ' + formatRateAmount(history.outstanding_minor, 'IDR') }}</strong>
        <p v-if="paid">Penagihan selesai. Riwayat tetap tersedia.</p>
        <p v-else-if="history.pending">Pembayaran menunggu persetujuan Pemilik. Periksa usulan terlebih dahulu.</p>
        <template v-else>
          <p v-if="history.follow_up" :class="{ due: history.follow_up <= history.today }">{{ scheduleLabel(history.follow_up, history.today) }}</p>
          <p v-if="history.promised_on" :class="{ due: history.promised_on <= history.today }">{{ scheduleLabel(history.promised_on, history.today, true) }}</p>
          <p v-if="!history.follow_up && !history.promised_on">Belum ada jadwal tindak lanjut atau janji bayar.</p>
        </template>
      </div>
      <form v-if="!paid && !history.pending" @submit.prevent="load(1,true)" @input="saved = false">
        <fieldset :disabled="busy">
          <label class="field">Hasil penagihan
            <textarea v-model="note" rows="3" maxlength="500" required placeholder="Contoh Pelanggan meminta dihubungi lagi hari Jumat." />
          </label>
          <p class="muted">Catatan hanya untuk tim Usaha. Menyimpan catatan tidak mengirim pesan atau mencatat pembayaran.</p>
          <div class="dates">
            <label class="field">Hubungi lagi pada (opsional)<input v-model="follow" type="date" :min="follow && follow === history.follow_up ? undefined : history.today"></label>
            <label class="field">Janji pelunasan (opsional)<input v-model="promise" type="date" :min="promise && promise === history.promised_on ? undefined : history.today"></label>
          </div>
          <p class="muted">Tanggal mengikuti WIB. Kosongkan tanggal untuk membatalkan jadwal tersebut. Jatuh tempo sewa tetap sama.</p>
          <button class="btn" :disabled="!note.trim()">Simpan catatan penagihan</button>
        </fieldset>
      </form>
      <p v-if="saved" role="status">Catatan penagihan tersimpan.</p>
      <WorkspaceDataTable v-if="history.rows.length" directory caption="Catatan penagihan sewa" :headers="['Waktu', 'Hasil penagihan', 'Hubungi lagi', 'Janji pelunasan']">
        <tr v-for="row in history.rows" :key="row.revision">
          <td data-label="Waktu">{{ time(row.recorded_at) }}<br>{{ row.mine ? 'Anda' : 'Petugas lain' }}</td>
          <td data-label="Hasil penagihan" class="collection-note">{{ row.note }}</td>
          <td data-label="Hubungi lagi">{{ row.follow_up ? collectionDate(row.follow_up) : '—' }}</td>
          <td data-label="Janji pelunasan">{{ row.promised_on ? collectionDate(row.promised_on) : '—' }}</td>
        </tr>
      </WorkspaceDataTable>
      <p v-else>Belum ada catatan untuk sewa ini.</p>
      <nav v-if="page > 1 || history.has_more" class="flex flex-wrap items-center gap-3" aria-label="Halaman penagihan">
        <button class="btn btn-secondary" :disabled="busy || page === 1" @click="load(page-1)">Sebelumnya</button>
        <span>Halaman {{ page }}</span>
        <button class="btn btn-secondary" :disabled="busy || !history.has_more" @click="load(page+1)">Berikutnya</button>
      </nav>
    </template>
  </section>
</template>

<style scoped>
.collections, fieldset, .dates { display:grid; gap:1rem; grid-template-columns:minmax(0,1fr); min-width:0 }
fieldset { border:0; padding:0; margin:0 }
.field { display:grid; gap:.4rem; font-weight:600; margin:0; max-width:none; min-width:0 }
.field :is(input,textarea) { min-width:0; font-weight:400 }
.schedule { display:grid; gap:.3rem; padding:1rem; background:var(--wash); border:1px solid var(--line); border-radius:.8rem }
.due { color:var(--link); font-weight:700 }
.collection-note { white-space:pre-wrap; overflow-wrap:anywhere }
fieldset button { justify-self:start }
@media (min-width:48rem) { .dates { grid-template-columns:repeat(2,minmax(0,1fr)) } }
</style>
