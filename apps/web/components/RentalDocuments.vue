<script setup lang="ts">
import { apiFetch, ApiError } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

import type { DocumentProfile } from '~/lib/documentProfile'

type Receipt = {
  number: string, approved_at: string, amount_minor: string, method: 'cash' | 'transfer' | 'deposit',
  tendered_minor: string, excess_action: 'deposit' | 'change' | null
}
type Documents = {
  profile: Partial<DocumentProfile> | null, payment_pending: boolean,
  business: string, customer: string, item: string, sku: string, serial: string | null,
  starts_at: string, ends_at: string, handed_out_at: string | null, invoice: string | null,
  units: number, rate_minor: string, currency: string, rental_minor: string, late_minor: string,
  damage_minor: string, loss_minor: string, exchange_minor: string, reduction_minor: string,
  credited_minor: string, total_minor: string, paid_minor: string, outstanding_minor: string, receipts: Receipt[]
}
const props = defineProps<{ workspace: string, draft: string, period: string }>()
const path = `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/documents`
const session = useNuxtApp().$session
const report = ref<Documents>()
const profile = computed(() => report.value?.profile)
const number = ref('')
const busy = ref(false)
const printing = ref(false)
const error = ref('')
const receipt = computed(() => report.value?.receipts.find(p => p.number === number.value))
const methods = { cash: 'Tunai', transfer: 'Transfer', deposit: 'Saldo deposit' }
const date = (v: string) => new Date(v).toLocaleString('id-ID', { timeZone: 'Asia/Jakarta', dateStyle: 'long', timeStyle: 'short' }) + ' WIB'
const money = (v: string) => formatRateAmount(v, report.value!.currency)
const withBank = ref(false)
const copyStatus = ref('')
const preview = ref<HTMLTextAreaElement>()
const reminder = computed(() => {
  const d = report.value
  if (!d?.invoice || number.value !== d.invoice || d.payment_pending !== false || BigInt(d.outstanding_minor) <= 0n) return ''
  const bank = d.profile
  const line = (s: string) => s.replace(/[\s\u202a-\u202e\u2066-\u2069]+/gu, ' ').trim()
  return [
    `Halo ${line(d.customer)}, kami dari ${line(d.business)} mengingatkan pembayaran sewa ${line(d.item)}.`,
    `Invoice ${d.invoice}`,
    `Total tagihan ${money(d.total_minor)}`,
    `Sudah dibayar ${money(d.paid_minor)}`,
    `Sisa pembayaran ${money(d.outstanding_minor)}`,
    `Jatuh tempo ${date(d.ends_at)}`,
    ...(withBank.value && bank?.bank && bank.account && bank.holder
      ? [`Transfer ke ${line(bank.bank)} ${bank.account} atas nama ${line(bank.holder)}.`] : []),
    'Jika sudah membayar, mohon abaikan pesan ini. Terima kasih.'
  ].join('\n')
})
watch(number, () => { withBank.value = false; copyStatus.value = '' })
const adjustments = computed(() => {
  const d = report.value
  if (!d) return []
  return [
    ['Denda keterlambatan', d.late_minor], ['Denda kerusakan', d.damage_minor],
    ['Biaya kehilangan', d.loss_minor], ['Nilai tukar barang', d.exchange_minor, '−'],
    ['Pengurangan tagihan', d.reduction_minor, '−']
  ].filter(line => line[1] !== '0')
})
let active = true
onBeforeUnmount(() => { active = false })

async function load(action: 'view' | 'print' | 'copy' = 'view') {
  if (busy.value) return
  busy.value = true
  error.value = ''
  copyStatus.value = ''
  try {
    const { data } = await apiFetch<Documents>(session, path)
    if (!active) return
    const changed = JSON.stringify(data) !== JSON.stringify(report.value)
    report.value = data
    if (!number.value || (number.value !== data.invoice && !receipt.value))
      number.value = data.invoice ?? data.receipts[0]?.number ?? ''
    if (changed) withBank.value = false
    if (action === 'view') return
    if (changed || !number.value) {
      error.value = action === 'copy'
        ? 'Data berubah. Pesan tidak disalin. Periksa kembali tagihan dan rekening.'
        : 'Data berubah. Periksa kembali dokumen sebelum mencetak.'
      return
    }
    if (action === 'copy') {
      if (!reminder.value) return
      try {
        await navigator.clipboard.writeText(reminder.value)
        copyStatus.value = 'Pesan disalin. Periksa penerima sebelum menempelkan pesan di WhatsApp.'
      } catch {
        preview.value?.focus()
        preview.value?.select()
        copyStatus.value = 'Penyalinan otomatis gagal. Salin teks yang dipilih secara manual.'
      }
      return
    }
    printing.value = true
    await nextTick()
    await Promise.all(Array.from(document.querySelectorAll<HTMLImageElement>('.printing-rental img'), img => img.decode()))
    if (active) window.print()
  } catch (e) {
    report.value = undefined
    number.value = ''
    error.value = e instanceof ApiError ? e.message : 'Dokumen belum dapat dimuat. Coba lagi.'
  } finally {
    printing.value = false
    busy.value = false
  }
}
</script>

<template>
  <section class="card documents" aria-labelledby="rental-doc-heading" :aria-busy="busy">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="rental-doc-heading">Dokumen sewa</h2>
      <button class="btn btn-secondary" :disabled="busy" @click="load()">{{ report ? 'Muat ulang dokumen' : 'Lihat invoice dan kuitansi' }}</button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="report">
      <p v-if="!report.invoice">Invoice tersedia setelah barang diserahkan.</p>
      <p v-if="!report.receipts.length">Belum ada pembayaran aktif yang disetujui.</p>
      <template v-if="number">
        <div class="field">
          <label for="rental-document">Pilih dokumen</label>
          <select id="rental-document" v-model="number" :disabled="busy">
            <option v-if="report.invoice" :value="report.invoice">Invoice sewa · {{ report.outstanding_minor === '0' ? 'Lunas' : 'Sisa ' + money(report.outstanding_minor) }}</option>
            <option v-for="(p,i) in report.receipts" :key="p.number" :value="p.number">Kuitansi {{ i + 1 }} · {{ money(p.amount_minor) }} · {{ date(p.approved_at) }}</option>
          </select>
        </div>
        <Teleport to="body" :disabled="!printing">
          <article class="rental-paper" :class="{ 'printing-rental': printing }">
            <header>
              <img v-if="profile?.logo" :src="'data:image/png;base64,' + profile.logo" alt="Logo Usaha">
              <div><small>UMNIA · PERSEWAAN</small><h3>{{ report.business }}</h3></div>
              <strong>{{ receipt ? 'Kuitansi pembayaran' : 'Invoice sewa' }}</strong>
            </header>
            <p v-if="profile?.address" class="multiline">{{ profile.address }}</p>
            <p v-if="profile?.whatsapp">WhatsApp {{ profile.whatsapp }}</p>
            <p class="identifier">{{ number }}</p>
            <dl>
              <div><dt>Pelanggan</dt><dd>{{ report.customer }}</dd></div>
              <div><dt>Barang</dt><dd>{{ report.item }} · {{ report.sku }}<template v-if="report.serial"> · Unit {{ report.serial }}</template></dd></div>
              <div><dt>Mulai sewa</dt><dd>{{ date(report.starts_at) }}</dd></div>
              <div><dt>{{ receipt ? 'Akhir sewa' : 'Jatuh tempo' }}</dt><dd>{{ date(report.ends_at) }}</dd></div>
            </dl>
            <dl v-if="receipt">
              <div><dt>Disetujui pada</dt><dd>{{ date(receipt.approved_at) }}</dd></div>
              <div><dt>Metode</dt><dd>{{ methods[receipt.method] }}</dd></div>
              <div v-if="receipt.method !== 'deposit'"><dt>Uang diterima</dt><dd>{{ money(receipt.tendered_minor) }}</dd></div>
              <div v-if="receipt.excess_action"><dt>{{ receipt.excess_action === 'change' ? 'Kembalian tunai' : 'Masuk deposit' }}</dt><dd>{{ money(String(BigInt(receipt.tendered_minor) - BigInt(receipt.amount_minor))) }}</dd></div>
              <div class="total"><dt>Dibayarkan untuk sewa</dt><dd>{{ money(receipt.amount_minor) }}</dd></div>
            </dl>
            <template v-else>
              <dl>
                <div v-if="report.handed_out_at"><dt>Serah terima</dt><dd>{{ date(report.handed_out_at) }}</dd></div>
                <div><dt>Sewa · {{ report.units }} × {{ period }} @ {{ money(report.rate_minor) }}</dt><dd>{{ money(report.rental_minor) }}</dd></div>
                <div v-for="[label,value,sign] in adjustments" :key="label"><dt>{{ label }}</dt><dd>{{ sign }}{{ money(value) }}</dd></div>
                <div class="total"><dt>Total tagihan</dt><dd>{{ money(report.total_minor) }}</dd></div>
              </dl>
              <dl>
                <div v-for="p in report.receipts" :key="p.number"><dt>{{ methods[p.method] }} · {{ date(p.approved_at) }}</dt><dd>{{ money(p.amount_minor) }}</dd></div>
                <div v-if="report.credited_minor !== '0'"><dt>Dialihkan ke deposit</dt><dd>−{{ money(report.credited_minor) }}</dd></div>
                <div><dt>Pembayaran bersih</dt><dd>{{ money(report.paid_minor) }}</dd></div>
                <div class="total"><dt>{{ report.outstanding_minor === '0' ? 'Lunas' : 'Sisa tagihan' }}</dt><dd>{{ money(report.outstanding_minor) }}</dd></div>
              </dl>
            </template>
            <p v-if="receipt && report.invoice" class="identifier">Invoice terkait · {{ report.invoice }}</p>
            <p v-if="!receipt && profile?.bank && report.outstanding_minor !== '0'">Transfer ke {{ profile.bank }} · {{ profile.account }} atas nama {{ profile.holder }}</p>
            <p v-if="profile?.note" class="multiline">{{ profile.note }}</p>
            <div v-if="profile?.signer" class="signature">
              <img v-if="profile.signature" :src="'data:image/png;base64,' + profile.signature" alt="Tanda tangan">
              <strong>{{ profile.signer }}</strong>
            </div>
          </article>
        </Teleport>
        <p v-if="!receipt && report.outstanding_minor !== '0' && report.payment_pending" role="status">
          Ada pembayaran yang menunggu persetujuan Pemilik. Periksa usulan sebelum mengingatkan pelanggan.
        </p>
        <details v-if="reminder" class="reminder">
          <summary>Pengingat pembayaran</summary>
          <p>Periksa sisa tagihan, lalu salin pesan untuk pelanggan. UMNIA tidak mengirim pesan otomatis.</p>
          <label v-if="profile?.bank" class="flex items-center gap-2">
            <input v-model="withBank" type="checkbox" :disabled="busy" @change="copyStatus = ''">
            Sertakan rekening pembayaran
          </label>
          <label class="field">Pratinjau pesan
            <textarea ref="preview" readonly :rows="withBank ? 10 : 9" :value="reminder" />
          </label>
          <button class="btn" type="button" :disabled="busy" @click="load('copy')">Salin pengingat</button>
          <p role="status">{{ copyStatus }}</p>
        </details>
        <p class="muted">Untuk mengunduh PDF, pilih “Simpan sebagai PDF” di jendela cetak. Nonaktifkan header dan footer browser agar alamat halaman tidak ikut tercetak.</p>
        <div class="flex flex-wrap gap-2">
          <button class="btn" :disabled="busy" @click="load('print')">Cetak atau simpan PDF</button>
          <button class="btn btn-secondary" :disabled="busy" @click="report = undefined; number = ''">Tutup pratinjau</button>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.documents { display:grid; grid-template-columns:minmax(0,1fr); gap:1rem }
.reminder { padding:.75rem 1rem; border:1px solid var(--line); border-radius:.9rem; background:var(--wash) }
.reminder summary { padding:.7rem 0; cursor:pointer; font-weight:700; color:var(--link) }
.reminder label { display:flex; margin:.75rem 0; min-height:44px }
.reminder label.field { flex-direction:column; gap:.4rem }
.reminder textarea { overflow-wrap:anywhere; field-sizing:content; min-height:14rem; max-height:28rem }
.reminder p:not(:empty) { margin:.5rem 0 }
.rental-paper { padding:clamp(1rem,3vw,2rem); border:1px solid var(--line); border-top:4px solid #ea580c; border-radius:1rem; font-variant-numeric:tabular-nums; overflow-wrap:anywhere }
.rental-paper header { display:flex; justify-content:space-between; flex-wrap:wrap; gap:.75rem; align-items:center }
.rental-paper header strong { font-size:1.25rem }
.rental-paper small { letter-spacing:.12em; color:var(--link); font-weight:700 }
.identifier { font-size:.82rem; margin:.75rem 0; font-family:monospace }
.rental-paper dl { padding:.8rem 0; border-top:1px solid var(--line) }
.rental-paper dl div { display:flex; gap:.5rem 1rem; flex-wrap:wrap; justify-content:space-between; margin:.45rem 0; break-inside:avoid }
.rental-paper dd { margin:0; font-weight:600 }
.rental-paper .total { font-size:1.1rem; font-weight:700; padding-top:.6rem; border-top:1px solid var(--line) }
.rental-paper img { display:block; max-width:min(100%, 9rem); max-height:4rem; object-fit:contain }
.multiline { white-space:pre-line; margin-top:.75rem }
.signature { margin-top:1rem; break-inside:avoid; text-align:right }
.signature img { margin-left:auto }
@media print {
  :global(body:has(.documents .rental-paper):not(:has(> .printing-rental)) > *) { display:none !important }
  :global(body:has(.documents .rental-paper):not(:has(> .printing-rental))::before) {
    content:"Gunakan tombol Cetak atau simpan PDF pada Dokumen sewa agar pembayaran diperiksa kembali.";
    display:block; color:black; background:white; padding:1rem;
  }
  :global(body:has(> .printing-rental) > :not(.printing-rental)) { display:none !important }
  :global(html:has(.printing-rental)), :global(body:has(.printing-rental)) { display:block !important; overflow:visible !important; height:auto !important; padding:0 !important; background:white !important }
  .printing-rental { color:black; background:white; font:11pt/1.45 sans-serif; padding:0; border:none; --line:#aaa }
  .printing-rental * { color:black !important }
}
</style>
