<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'

type Condition = 'ready' | 'damaged' | 'lost'
interface Incident { status: 'damaged' | 'lost', resolved_at: string, recorded_at: string | null, note: string | null }
interface Report { condition: Condition, can_recover: boolean, rental_contract_id: string, history: Incident[] }
const props = defineProps<{ workspace: string, asset: string, serial: string }>()
const emit = defineEmits<{ condition: [value: Condition], close: [] }>()
const session = useNuxtApp().$session
const path = `/api/workspaces/${props.workspace}/assets/${props.asset}/recoveries`
const panel = ref<HTMLElement>()
const report = ref<Report | null>(null)
const busy = ref(false)
const deficit = ref('')
const approveDeficit = ref(false)

const note = ref('')
const checked = ref(false)
const error = ref('')
const success = ref(false)
const date = (v: string) => new Date(v).toLocaleString('id-ID', { dateStyle: 'long', timeStyle: 'short', timeZone: 'Asia/Jakarta' }) + ' WIB'
let active = true
onBeforeUnmount(() => { active = false })
onMounted(() => {
  panel.value?.focus()
  panel.value?.scrollIntoView({ block: 'center' })
  load()
})
async function load() {
  busy.value = true
  checked.value = false
  deficit.value = ''
  approveDeficit.value = false
  error.value = ''
  try {
    const { data } = await apiFetch<Report>(session, path)
    if (!active) return
    if (!data || !Array.isArray(data.history)) throw new Error()
    report.value = data
    emit('condition', data.condition)
  } catch { error.value = 'Riwayat belum dapat dimuat.' }
  finally { busy.value = false }
}
async function save() {
  if ((deficit.value && !approveDeficit.value) || !report.value?.can_recover || !checked.value || !note.value.trim() || busy.value) return
  busy.value = true
  try {
    const { status, data } = await apiFetch<{ condition: string }>(session, path, {
      method: 'POST', approvedBalance: approveDeficit.value ? deficit.value : undefined, body: { rental_contract_id: report.value.rental_contract_id, note: note.value.trim() }
    })
    if (!active) return
    if (status !== 200 || data?.condition !== 'ready') throw new Error()
    success.value = true
    emit('condition', 'ready')
    report.value = null
    await load()
  } catch (err) {
    approveDeficit.value = false
    deficit.value = err instanceof ApiError ? err.projectedBalance ?? '' : ''
    if (deficit.value) { error.value = ''; busy.value = false; return }
    error.value = 'Perubahan belum dapat dipastikan. Muat ulang dan periksa kondisi unit.'
    busy.value = false
  }
}
</script>

<template>
  <section ref="panel" tabindex="-1" class="inspection card" aria-labelledby="inspection-title">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 id="inspection-title">Riwayat kondisi · {{ serial }}</h3>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">Tutup riwayat</button>
    </div>
    <p v-if="busy" role="status">Memproses riwayat…</p>
    <p v-if="success" role="status">Pemeriksaan tersimpan. Periksa jadwal sebelum menyewakan unit kembali.</p>
    <div v-if="error" role="alert">{{ error }} <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">Muat ulang riwayat</button></div>
    <template v-else-if="report">
      <form v-if="report.can_recover" @submit.prevent="save">
        <h4>{{ report.condition === 'lost' ? 'Unit ditemukan' : 'Perbaikan selesai' }}</h4>
        <p>Setelah disimpan, unit bisa disewakan kembali. <span v-if="report.condition === 'lost'">Biaya kehilangan dibatalkan. Kelebihan pembayaran masuk ke deposit pelanggan.</span></p>
        <div class="field">
          <label for="inspection-note">Catatan pemeriksaan</label>
          <textarea id="inspection-note" v-model="note" required maxlength="500" rows="3" :disabled="busy" placeholder="Contoh: Lensa sudah diganti dan kamera berhasil diuji." />
        </div>
        <label class="confirm"><input v-model="checked" type="checkbox" required :disabled="busy"> Saya sudah memeriksa unit dan memastikan unit layak disewakan kembali.</label>
        <label v-if="deficit"><input v-model="approveDeficit" type="checkbox" :disabled="busy"> Saya menyetujui defisit kas sebesar Rp{{ BigInt(deficit.slice(1)).toLocaleString('id-ID') }},00 setelah pengalihan pembayaran ke deposit.</label>
        <button class="btn" type="submit" :disabled="(!!deficit && !approveDeficit) || busy || !checked || !note.trim()">Simpan pemeriksaan</button>
      </form>
      <p v-else-if="report.condition !== 'ready'">Unit belum dapat disewakan. Pemilik dapat mencatat pemeriksaan dengan fitur Persewaan aktif.</p>
      <p v-if="!report.history.length">Belum ada laporan kerusakan atau kehilangan.</p>
      <template v-else>
        <h4>Riwayat terakhir</h4>
        <p v-if="report.history.length === 20">Menampilkan 20 kejadian terbaru.</p>
        <ol>
          <li v-for="entry in report.history" :key="entry.resolved_at">
            <strong>{{ entry.status === 'lost' ? 'Hilang' : 'Rusak' }}</strong> · {{ date(entry.resolved_at) }}
            <p v-if="entry.recorded_at">{{ entry.status === 'lost' ? 'Ditemukan dan diperiksa' : 'Diperbaiki dan diperiksa' }} · {{ date(entry.recorded_at) }}</p>
            <p v-if="entry.note">{{ entry.note }}</p>
          </li>
        </ol>
      </template>
    </template>
  </section>
</template>

<style scoped>
.inspection { margin-block: 1rem; background: var(--canvas); overflow-wrap: anywhere; scroll-margin: 6rem }
.inspection form { max-width: 42rem; margin-block: 1rem }
.inspection li { border-top: 1px solid var(--line); padding-block: .8rem }
.inspection p { margin-block: .5rem }
.confirm { display: flex; align-items: flex-start; gap: .65rem; margin-block: 1rem }
.confirm input { accent-color: var(--accent); width: 1.2rem; height: 1.2rem; flex-shrink: 0 }
</style>
