<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

const props = defineProps<{ workspace: string, draft: string }>()
const session = useNuxtApp().$session
const path = `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/damage-assessment`
type Assessment = { amount_minor: number, reason: string }
const saved = ref<Assessment | null>(null)
const eligible = ref(false)
const amount = ref('')
const reason = ref('')
const review = ref<Assessment | null>(null)
const busy = ref(false)
const problem = ref('')
const valid = computed(() => /^[1-9]\d{0,9}$/.test(amount.value) && Number(amount.value) <= 2147483647 && !!reason.value.trim() && [...reason.value].length <= 500)
function isAssessment(data: unknown): data is Assessment {
  if (!data || typeof data !== 'object' || !('amount_minor' in data) || !('reason' in data)) return false
  return typeof data.amount_minor === 'number' && Number.isInteger(data.amount_minor) && data.amount_minor >= 1 && data.amount_minor <= 2147483647
    && typeof data.reason === 'string' && !!data.reason.trim() && [...data.reason].length <= 500
}
async function load() {
  if (!session || busy.value) return
  busy.value = true
  problem.value = ''
  eligible.value = false
  try {
    const { status, data } = await apiFetch<unknown>(session, path)
    if (status !== 200) throw new Error('Unexpected status')
    if (isAssessment(data)) saved.value = data
    else if (data && typeof data === 'object' && 'eligible' in data && typeof data.eligible === 'boolean') eligible.value = data.eligible
    else throw new Error('Invalid assessment')
  } catch { problem.value = 'Penilaian kerusakan belum dapat dimuat.' }
  finally { busy.value = false }
}
async function save() {
  if (!session || !review.value || busy.value) return
  busy.value = true
  try {
    const { status, data } = await apiFetch<unknown>(session, path, { method: 'POST', body: review.value })
    if (status !== 200 || !isAssessment(data) || data.amount_minor !== review.value.amount_minor || data.reason !== review.value.reason) {
      throw new Error('Assessment not confirmed')
    }
    saved.value = data
    review.value = null
  } catch (e) {
    eligible.value = false
    review.value = null
    problem.value = e instanceof ApiError && e.status === 403 ? 'Penilaian memerlukan akses petugas dan barang yang tercatat rusak.' : 'Muat ulang untuk memeriksa apakah denda sudah tersimpan.'
  } finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <section v-if="eligible || saved || problem" class="card" aria-label="Denda kerusakan">
    <h3>Denda kerusakan</h3>
    <p v-if="saved">Denda tercatat <strong>{{ formatRateAmount(String(saved.amount_minor), 'IDR') }}</strong>. {{ saved.reason }}</p>
    <div v-else-if="problem" role="alert"><p>{{ problem }}</p><button type="button" class="btn btn-secondary" :disabled="busy" @click="load">Muat ulang penilaian</button></div>
    <template v-else-if="review">
      <p>Tambahkan {{ formatRateAmount(String(review.amount_minor), 'IDR') }} ke tagihan pelanggan untuk kerusakan berikut?</p>
      <p>{{ review.reason }}</p>
      <button type="button" class="btn" :disabled="busy" @click="save">Catat denda</button>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="review = null">Ubah penilaian</button>
    </template>
    <form v-else @submit.prevent="valid && (review = { amount_minor: Number(amount), reason: reason.trim() })">
      <p>Nilai seluruh kerusakan pada pengembalian ini. Simpan satu penilaian setelah semua barang diperiksa.</p>
      <div class="field"><label for="damage-amount">Biaya kerusakan (Rp)</label><input id="damage-amount" v-model="amount" inputmode="numeric" required></div>
      <div class="field"><label for="damage-reason">Kerusakan yang ditemukan</label><textarea id="damage-reason" v-model="reason" required maxlength="500" /></div>
      <button class="btn" :disabled="!valid">Periksa denda</button>
    </form>
  </section>
</template>
