<script setup lang="ts">
import { apiFetch } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

const props = defineProps<{ workspace: string, customer: string, name: string }>()
defineEmits<{ close: [] }>()
const session = useNuxtApp().$session
const kinds = {
  payment: 'Pembayaran sewa', payment_reversed: 'Pembayaran sewa dibatalkan',
  excess: 'Kelebihan pembayaran', excess_reversed: 'Kelebihan pembayaran dibatalkan',
  exchange: 'Tukar barang', found: 'Barang ditemukan', adjustment: 'Koreksi saldo'
}
type Movement = { position: number, kind: keyof typeof kinds, at_time: string, delta_minor: string, rental_contract_id: string | null, reason: string | null }
type Report = { balance_minor: string, items: Movement[], has_more: boolean }
const heading = ref<HTMLElement>()
const report = ref<Report>()
const busy = ref(false)
const error = ref(false)
const offset = ref(0)
const limit = 20
const date = new Intl.DateTimeFormat('id-ID', { dateStyle: 'long', timeStyle: 'short', timeZone: 'Asia/Jakarta' })
async function load(start: number) {
  if (busy.value || !session) return
  busy.value = true
  error.value = false
  try {
    const path = `/api/workspaces/${props.workspace}/customers/${props.customer}/deposit-history?limit=${limit}&offset=${start}`
    report.value = (await apiFetch<Report>(session, path)).data
    offset.value = start
  } catch { error.value = true }
  finally { busy.value = false }
}
onMounted(() => {
  heading.value?.focus()
  heading.value?.scrollIntoView({ block: 'center' })
  load(0)
})
</script>

<template>
  <section class="card" aria-labelledby="deposit-heading" :aria-busy="busy">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 id="deposit-heading" ref="heading" tabindex="-1" class="break-words">Riwayat deposit · {{ name }}</h3>
      <button class="btn btn-secondary" type="button" @click="$emit('close')">Tutup riwayat</button>
    </div>
    <p v-if="error" role="alert">Riwayat gagal dimuat. Coba muat ulang.</p>
    <p v-if="busy" role="status">Memuat riwayat deposit…</p>
    <template v-else-if="report && !error">
      <p>Saldo saat ini <strong>{{ formatRateAmount(report.balance_minor, 'IDR') }}</strong></p>
      <WorkspaceDataTable v-if="report.items.length" directory caption="Mutasi deposit terbaru" :headers="['Waktu (WIB)', 'Keterangan', 'Perubahan saldo']">
        <tr v-for="row in report.items" :key="row.position">
          <td data-label="Waktu (WIB)">{{ date.format(new Date(row.at_time)) }}</td>
          <td data-label="Keterangan">
            <NuxtLink v-if="row.rental_contract_id" :to="`/workspaces/${workspace}/rental-payments/${row.rental_contract_id}`">{{ kinds[row.kind] }}</NuxtLink>
            <span v-else>{{ kinds[row.kind] }} · {{ row.reason }}</span>
          </td>
          <td data-label="Perubahan saldo" class="tabular-nums">{{ row.delta_minor.startsWith('-') ? '−' : '+' }}{{ formatRateAmount(row.delta_minor.replace(/^-/, ''), 'IDR') }}</td>
        </tr>
      </WorkspaceDataTable>
      <p v-else>Belum ada perubahan saldo deposit.</p>
      <nav v-if="offset || report.has_more" class="flex flex-wrap items-center gap-3" aria-label="Halaman riwayat deposit">
        <button class="btn btn-secondary" type="button" :disabled="!offset" @click="load(offset-limit)">Sebelumnya</button>
        <span>Halaman {{ offset / limit + 1 }}</span>
        <button class="btn btn-secondary" type="button" :disabled="!report.has_more" @click="load(offset+limit)">Berikutnya</button>
      </nav>
    </template>
    <button type="button" class="btn btn-secondary" :disabled="busy" @click="load(0)">Muat ulang riwayat</button>
  </section>
</template>
