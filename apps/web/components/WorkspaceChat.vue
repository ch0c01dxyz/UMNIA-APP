<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

import { exportExcel } from '~/lib/exportExcel'
import { formatRateAmount } from '~/lib/billingPeriod'
type Rental = { id: string, customer: string, item: string, start: string, end: string, status: string, amount: string | null, currency: string | null }
const rentalDate = new Intl.DateTimeFormat('id-ID', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Jakarta' })
type Scope = { route?: string, configured: boolean, can_manage_data: boolean, sources: string[] }
type Proposal = { kind: string, fields: Record<string, string> }
type Turn = { receivables?: boolean, saved?: string, proposal?: Proposal | null, question: string, answer: string, sources: string[], rentals?: Rental[] | null }
const rentalHeaders = ['No.', 'Penyewa', 'Barang', 'Status', 'Mulai (WIB)', 'Selesai (WIB)', 'Harga disepakati']
function rentalCells(r: Rental, n: number) {
  return [String(n + 1), r.customer, r.item, r.status, rentalDate.format(new Date(r.start)),
    rentalDate.format(new Date(r.end)), r.amount !== null && r.currency ? formatRateAmount(r.amount, r.currency) : 'Belum disepakati']
}
async function exportRentals(rows: Rental[]) {
  try { await exportExcel('rincian-sewa', rentalHeaders, rows.map(rentalCells)) }
  catch { error.value = 'Berkas Excel belum dapat diunduh. Silakan coba lagi.' }
}
const route = useRoute()
const session = useNuxtApp().$session ?? null
const workspace = computed(() => String(route.params.id))
const workspacePath = computed(() => '/workspaces/' + workspace.value)
const base = computed(() => '/api' + workspacePath.value)
const scope = ref<Scope | null>(null)
const name = ref('')
const draft = ref('')
const turns = ref<Turn[]>([])
const showBills = ref(false)
const billMoney = (value: string) => formatRateAmount(value, 'IDR')
const billDate = (value: string) => rentalDate.format(new Date(value)) + ' WIB'
const pending = ref('')
const loading = ref(true)
const error = ref('')
let generation = 0

async function load() {
  const current = ++generation
  scope.value = null
  name.value = draft.value = pending.value = error.value = ''
  turns.value = []
  showBills.value = false
  loading.value = true
  if (!session?.token.value) return
  try {
    const [access, detail] = await Promise.all([
      apiFetch<Scope>(session, base.value + '/ai-chat'),
      apiFetch<{ id: string, name: string }>(session, base.value)
    ])
    if (current !== generation) return
    if (detail.data.id !== workspace.value || !Array.isArray(access.data.sources)) throw new Error('scope')
    scope.value = access.data
    name.value = detail.data.name
  } catch (e) {
    if (current !== generation) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.path)
    else error.value = e instanceof ApiError ? e.message : 'Akses asisten belum dapat dimuat.'
  } finally {
    if (current === generation) loading.value = false
  }
}
onMounted(() => watch([workspace, () => session?.token.value], load, { immediate: true, flush: 'sync' }))
onBeforeUnmount(() => { generation++ })

async function send() {
  const message = draft.value.trim()
  if (!session || !scope.value?.configured || pending.value || !message) return
  const current = generation
  const history = turns.value.slice(-4).map(turn => turn.question)
  const body = { message, history, route: scope.value.route }
  while (history.length && new TextEncoder().encode(JSON.stringify(body)).length > 16384) history.shift()
  pending.value = message
  draft.value = error.value = ''
  try {
    const { data } = await apiFetch<Turn>(session, base.value + '/ai-chat', { method: 'POST', body })
    if (current !== generation) return
    if (!data?.answer || !Array.isArray(data.sources)) throw new Error('answer')
    if (scope.value.sources.some(source => !data.sources.includes(source))) turns.value = []
    scope.value.sources = data.sources
    showBills.value = false
    turns.value.push({ receivables: data.receivables === true, question: message, answer: data.answer, sources: data.sources, rentals: data.rentals, proposal: data.proposal })
  } catch (e) {
    if (current !== generation) return
    if (e instanceof ApiError && e.status === 401) { redirectToLogin(session, route.path); return }
    if (e instanceof ApiError && e.status === 403) {
      turns.value = []
      scope.value = null
    } else draft.value = message
    error.value = e instanceof ApiError ? e.message : 'Jawaban belum dapat ditampilkan. Kirim kembali pertanyaan Anda.'
  } finally {
    if (current === generation) pending.value = ''
  }
}
</script>
<template>
  <section class="chat" aria-labelledby="chat-heading">
    <header>
      <p v-if="name" class="business">{{ name }}</p>
      <h2 id="chat-heading">Percakapan usaha</h2>
      <p v-if="loading" role="status">Memuat akses Anda…</p>
      <template v-if="scope">
        <p v-if="scope.configured">Pertanyaan dan ringkasan Usaha Anda dikirim ke {{ scope.route ? (scope.route.startsWith('deepseek:') ? 'DeepSeek' : 'OpenAI') + ' dengan kunci Usaha' : 'AI UMNIA' }}.</p>
        <p v-if="scope.sources.length">Anda dapat bertanya tentang {{ scope.sources.join(', ') }}.</p>
        <p v-else>Belum ada ringkasan usaha yang dapat Anda akses. Anda tetap bisa bertanya tentang cara menggunakan UMNIA.</p>
      </template>
    </header>
    <div role="log" aria-label="Riwayat percakapan" aria-relevant="additions">
      <article v-for="(turn, index) in turns" :key="index" class="turn">
        <div class="question"><strong>Anda</strong><p>{{ turn.question }}</p></div>
        <div class="answer"><strong>Asisten AI</strong><p>{{ turn.answer }}</p>
          <details v-if="turn.rentals?.length" :open="/sewa|kontrak|penyewa|rental/i.test(turn.question)">
            <summary>Rincian kontrak sewa ({{ turn.rentals.length }} terbaru)</summary>
            <WorkspaceDataTable caption="Rincian kontrak sewa dalam jawaban ini" :headers="[...rentalHeaders, 'Pengelolaan']">
              <template #tools><button type="button" class="btn btn-secondary" @click="exportRentals(turn.rentals)">Ekspor rincian ini ke Excel</button></template>
              <tr v-for="(r, n) in turn.rentals" :key="n"><td v-for="(cell, col) in rentalCells(r, n)" :key="col">{{ cell }}</td>
                <td><NuxtLink :to="workspacePath + '/rental-custody/' + r.id">Serah terima</NuxtLink>
                  <NuxtLink v-if="scope?.sources.includes('Ringkasan pembayaran')" :to="workspacePath + '/rental-payments/' + r.id">Pembayaran</NuxtLink></td>
              </tr>
            </WorkspaceDataTable>
            <NuxtLink :to="workspacePath + '/rentals'">Lihat semua kontrak sewa</NuxtLink>
          </details>
          <div v-if="turn.receivables && index === turns.length - 1 && scope?.sources.includes('Piutang sewa')">
            <p>Periksa tagihan terbaru sebelum menghubungi pelanggan. Rincian diambil dari laporan Usaha saat Anda membukanya.</p>
            <button class="btn btn-secondary" type="button" :aria-expanded="showBills" @click="showBills = !showBills">
              {{ showBills ? 'Tutup laporan piutang' : 'Lihat piutang dan unduh Excel' }}
            </button>
            <RentalReceivables v-if="showBills" :key="workspace" :workspace="workspace" :money="billMoney" :date="billDate" />
          </div>
          <p v-if="turn.saved" role="status">{{ turn.saved }}</p>
          <template v-else-if="turn.proposal && scope?.can_manage_data">
            <ChatMasterAction v-if="['customer','item','price'].includes(turn.proposal.kind)" :workspace="workspace" :proposal="turn.proposal" @saved="turn.saved = $event" />
            <ChatRentalAction v-else :workspace="workspace" :proposal="turn.proposal" @saved="turn.saved = $event" />
          </template>
          <div v-else-if="scope?.can_manage_data" class="chat-links">
            <NuxtLink v-if="/pelanggan|penyewa/i.test(turn.question)" :to="workspacePath + '/customers'">Kelola pelanggan</NuxtLink>
            <NuxtLink v-if="/barang|katalog/i.test(turn.question)" :to="workspacePath + '/catalog'">Kelola barang</NuxtLink>
            <NuxtLink v-if="/tarif|harga/i.test(turn.question) && scope.sources.includes('Kontrak sewa')" :to="workspacePath + '/prices'">Kelola tarif</NuxtLink>
            <NuxtLink v-if="/sewa|kontrak|pengembalian|penerimaan|pembayaran/i.test(turn.question) && scope.sources.includes('Kontrak sewa')" :to="workspacePath + '/rentals'">Kelola penyewaan</NuxtLink>
          </div>
          <small v-if="turn.sources.length">Sumber tersedia · {{ turn.sources.join(' · ') }}</small>
        </div>
      </article>
      <div v-if="pending" class="question"><strong>Anda</strong><p>{{ pending }}</p></div>
    </div>
    <p v-if="pending" role="status">Asisten sedang menyiapkan jawaban…</p>
    <p v-if="error" role="alert" class="alert">{{ error }}</p>
    <button v-if="error && !scope" class="btn" type="button" @click="load">Muat ulang akses</button>
    <form v-if="scope?.configured" @submit.prevent="send">
      <button v-if="scope.sources.includes('Piutang sewa')" type="button" class="btn btn-secondary" :disabled="!!pending || !!draft" @click="draft = 'Berapa piutang sewa yang sudah jatuh tempo? Apa yang perlu saya periksa sebelum menagih?'">Periksa piutang sewa</button>
      <button v-if="scope.sources.includes('Laba rugi bulan ini')" type="button" class="btn btn-secondary" :disabled="!!pending || !!draft" @click="draft = 'Tinjau kesehatan keuangan bulan ini. Jelaskan laba atau rugi, kas, utang, piutang, kategori pengeluaran dan sisa anggaran. Apa yang perlu saya periksa?'">Tinjau kesehatan keuangan</button>
      <label for="chat-question">Pertanyaan Anda</label>
      <textarea id="chat-question" v-model="draft" rows="3" maxlength="1600" :readonly="!!pending"
        placeholder="Misalnya, apa yang perlu saya periksa hari ini?" aria-describedby="chat-hint" />
      <div class="actions">
        <small id="chat-hint">Pertanyaan dikirim ke layanan AI. Hindari memasukkan data pribadi atau rahasia.</small>
        <button class="btn" type="submit" :disabled="!!pending || !draft.trim()">Kirim pertanyaan</button>
      </div>
    </form>
    <p v-else-if="scope">Layanan AI belum terhubung. Hubungi pengelola layanan untuk mengaktifkan chat.</p>
  </section>
</template>
<style scoped>
.chat { margin-block: 1rem 2rem; padding: clamp(1rem, 3vw, 2rem); background: var(--surface); border: 1px solid var(--line); border-radius: 1rem; box-shadow: var(--shadow); }
.chat h2, .chat p { margin-block: .25rem .65rem; }
.business { color: var(--link); font-weight: 650; }
.turn { display: grid; gap: .75rem; margin-block: 1.25rem; }
.question, .answer { max-width: min(68ch, 95%); padding: .7rem 1rem; border-radius: .75rem; }
.question { justify-self: end; margin-inline-start: auto; background: var(--warm); }
.answer { min-width: 0; background: var(--wash); }
.question p, .answer p { white-space: pre-wrap; overflow-wrap: anywhere; }
.answer td a { display: block; }
.chat-links { display: flex; flex-wrap: wrap; gap: .5rem 1rem; }
.chat small { color: var(--muted); }
.chat form { margin-block-start: 1.25rem; display: grid; gap: .55rem; }
.chat label { font-weight: 650; }
.chat textarea { width: 100%; }
.actions { display: flex; flex-wrap: wrap; gap: .75rem; align-items: center; justify-content: space-between; }
.actions small { flex: 1 1 23rem; }
@media (max-width: 35rem) { .actions .btn { width: 100%; } }
</style>
