<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

const props = defineProps<{ workspace: string, draft: string }>()
const session = useNuxtApp().$session
type Option = { deposit_minor: string, replacement_draft: string, replacement_hold: string, serial: string, item_name: string, old_price: string, new_price: string, currency: string }
const options = ref<Option[]>([])
const loaded = ref(false)
const selected = ref('')
const busy = ref(false)
const deficit = ref('')
const approveDeficit = ref(false)
watch(selected, () => { deficit.value = ''; approveDeficit.value = false })
const error = ref('')
const saved = ref('')
const current = computed(() => options.value.find(o => o.replacement_hold === selected.value))
const difference = computed(() => current.value ? BigInt(current.value.new_price) - BigInt(current.value.old_price) : 0n)
const path = `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/exchange`
async function load() {
  if (!session || busy.value) return
  busy.value = true
  selected.value = ''
  error.value = ''
  try {
    options.value = (await apiFetch<Option[]>(session, path)).data
    loaded.value = true
  } catch { error.value = 'Pilihan pengganti belum dapat dimuat.' }
  finally { busy.value = false }
}
async function confirm() {
  const pick = current.value
  if (!session || !pick || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await apiFetch(session, path, { method: 'POST', approvedBalance: approveDeficit.value ? deficit.value : undefined, body: { replacement_draft: pick.replacement_draft, replacement_hold: pick.replacement_hold, deposit_minor: pick.deposit_minor } })
    saved.value = pick.replacement_draft
  } catch (err) {
    approveDeficit.value = false
    deficit.value = err instanceof ApiError ? err.projectedBalance ?? '' : ''
    if (deficit.value) { error.value = ''; busy.value = false; return }
    error.value = 'Penukaran belum terkonfirmasi. Periksa kembali status unit sebelum mencoba lagi.'
  }
  finally { busy.value = false }
}
</script>
<template>
  <section class="card" aria-label="Tukar barang sewa">
    <h3>Tukar barang sewa</h3>
    <template v-if="saved">
      <p role="status">Barang lama sudah kembali dan unit pengganti sudah diserahkan.</p>
      <NuxtLink :to="`/workspaces/${workspace}/rental-custody/${saved}`">Buka serah terima pengganti</NuxtLink>
    </template>
    <template v-else>
      <p>Siapkan draf pengganti untuk pelanggan dan periode yang sama. Sepakati harga, lalu tahan unit pengganti.</p>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ loaded ? 'Muat ulang pilihan' : 'Cari unit pengganti' }}</button>
      <p v-if="loaded && !options.length" role="status">Belum ada unit pengganti yang siap ditukar.</p>
      <div v-if="options.length" class="field">
        <label for="exchange-unit">Unit pengganti</label>
        <select id="exchange-unit" v-model="selected" :disabled="busy"><option value="">Pilih unit</option><option v-for="o in options" :key="o.replacement_hold" :value="o.replacement_hold">{{ o.item_name }} · {{ o.serial }}</option></select>
      </div>
      <template v-if="current">
        <p>Harga lama {{ formatRateAmount(current.old_price,current.currency) }}. Harga pengganti {{ formatRateAmount(current.new_price,current.currency) }}.</p>
        <p v-if="difference > 0n">Tambahan tagihan {{ formatRateAmount(difference.toString(),current.currency) }}.</p>
        <template v-else-if="difference < 0n">
          <p>Pengurangan sisa tagihan {{ formatRateAmount((-difference - BigInt(current.deposit_minor)).toString(), current.currency) }}.</p>
          <p>Tambahan deposit pelanggan {{ formatRateAmount(current.deposit_minor, current.currency) }}.</p>
        </template>
        <p v-else>Harga sama. Tagihan dan deposit tetap.</p>
        <p>Pastikan seluruh barang lama sudah kembali utuh dan pelanggan menerima unit pengganti.</p>
        <label v-if="deficit"><input v-model="approveDeficit" type="checkbox" :disabled="busy"> Saya menyetujui defisit kas sebesar Rp{{ BigInt(deficit.slice(1)).toLocaleString('id-ID') }},00 setelah pengalihan pembayaran ke deposit.</label>
        <button type="button" class="btn" :disabled="(!!deficit && !approveDeficit) || busy" @click="confirm">Konfirmasi penukaran</button>
      </template>
      <p v-if="error" role="alert">{{ error }}</p>
    </template>
  </section>
</template>
