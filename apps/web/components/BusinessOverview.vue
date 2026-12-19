<script setup lang="ts">
import { apiFetch } from '~/lib/api'

interface Overview {
  reported_at: string
  finance?: { income: string, expense: string, net: string, cash: string, available: string | null, overdue: number, upcoming: number }
  pending?: { rent_due: number, rent_soon: number, rent_id: string | null, losses: number, loss_id: string | null, reversals: number, reversal_id: string | null, count: number, next_id: string | null }
  rental?: { out: number, late: number, today: number, next_id: string | null }
  stock?: { tracked: number, empty: number }
}
const props = defineProps<{ workspace: string }>()
const session = useNuxtApp().$session
const base = computed(() => '/workspaces/' + props.workspace + '/')
const report = ref<Overview | null>(null)
const busy = ref(false)
const failed = ref(false)
let generation = 0
const money = (value: string) => (value.startsWith('-') ? '−Rp' : 'Rp') + BigInt(value.replace('-', '')).toLocaleString('id-ID') + ',00'
const updated = computed(() => report.value && new Date(report.value.reported_at).toLocaleString('id-ID', {
  dateStyle: 'medium', timeStyle: 'short', timeZone: 'Asia/Jakarta'
}))
const alerts = computed(() => {
  const { rental, finance, stock, pending } = report.value ?? {}
  const list: { text: string, path: string, action: string, urgent: boolean }[] = []
  function add(text: string, path: string, action: string, urgent = false) {
    list.push({ text, path, action, urgent })
  }
  if (rental?.late) add(rental.late + ' sewa melewati batas pengembalian', 'rental-custody/' + rental.next_id, 'Periksa yang paling lama', true)
  if (finance?.overdue) add(finance.overdue + ' pinjaman lewat jatuh tempo', 'finance', 'Periksa utang dan piutang', true)
  if (finance?.cash.startsWith('-')) add('Defisit kas ' + money(finance.cash.slice(1)), 'finance', 'Tinjau arus kas', true)
  if (finance?.available?.startsWith('-')) add('Pengeluaran melebihi anggaran ' + money(finance.available.slice(1)), 'finance', 'Tinjau anggaran', true)
  if (rental?.today) add(rental.today + ' sewa perlu kembali hari ini', rental.late ? 'rentals' : 'rental-custody/' + rental.next_id, rental.late ? 'Buka daftar sewa' : 'Periksa serah terima')
  if (pending?.rent_due) add(pending.rent_due + ' tagihan sewa jatuh tempo dan belum lunas', 'rental-payments/' + pending.rent_id, 'Periksa tagihan terlama', true)
  if (pending?.rent_soon) add(pending.rent_soon + ' tagihan sewa jatuh tempo hari ini atau dalam 7 hari', pending.rent_due ? 'finance' : 'rental-payments/' + pending.rent_id, 'Periksa piutang sewa')
  if (pending?.losses) add(pending.losses + ' usulan biaya kehilangan menunggu persetujuan', 'rental-custody/' + pending.loss_id, 'Periksa biaya kehilangan')
  if (pending?.count) add(pending.count + ' pembayaran menunggu persetujuan', 'rental-payments/' + pending.next_id, 'Periksa pembayaran terlama')
  if (pending?.reversals) add(pending.reversals + ' usulan pembatalan pembayaran menunggu persetujuan', 'rental-payments/' + pending.reversal_id, 'Periksa usulan terlama')
  if (stock?.empty) add(stock.empty + ' jenis barang kehabisan stok', 'inventory', 'Periksa persediaan')
  if (finance?.upcoming) add(finance.upcoming + ' pinjaman jatuh tempo hari ini atau dalam 7 hari', 'finance', 'Lihat jadwal')
  return list
})
async function refresh() {
  const seq = ++generation
  failed.value = false
  report.value = null
  busy.value = false
  if (!session?.token.value || !session.subjectId.value) return
  busy.value = true
  try {
    const { data } = await apiFetch<Overview>(session, '/api' + base.value + 'overview')
    if (seq === generation) {
      if (!data?.reported_at) throw new Error()
      report.value = data
    }
  } catch {
    if (seq === generation) failed.value = true
  } finally {
    if (seq === generation) busy.value = false
  }
}
onMounted(() => watch([base, session.token, session.subjectId], refresh, { immediate: true, flush: 'sync' }))
onBeforeUnmount(() => { generation++ })
</script>

<template>
  <section class="overview card" aria-labelledby="health-title" :aria-busy="busy">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div><h2 id="health-title">Kesehatan usaha</h2>
        <small v-if="updated">Diperbarui {{ updated }} WIB</small>
      </div>
      <button class="btn btn-secondary" type="button" :disabled="busy" @click="refresh">Perbarui ringkasan</button>
    </div>
    <p v-if="failed" role="alert">Ringkasan belum dapat dimuat. Coba perbarui atau buka kembali Usaha.</p>
    <p v-else-if="busy" role="status">Memuat kondisi usaha…</p>
    <template v-else-if="report">
      <p v-if="!report.finance && !report.rental && !report.stock" class="muted">Belum ada indikator yang tersedia untuk akun Anda. Lihat fitur aktif di Pengaturan modul.</p>
      <template v-else>
        <div class="metrics">
          <NuxtLink v-if="report.finance" :to="base + 'finance'" class="metric featured">
            <span>{{ report.finance.net.startsWith('-') ? 'Rugi' : 'Hasil bersih' }} bulan ini</span>
            <strong :class="{ loss: report.finance.net.startsWith('-') }">{{ money(report.finance.net) }}</strong>
            <small>Kas saat ini {{ money(report.finance.cash) }}</small>
          </NuxtLink>
          <NuxtLink v-if="report.finance" :to="base + 'finance'" class="metric">
            <span>Penerimaan sewa bulan ini</span><strong>{{ money(report.finance.income) }}</strong>
            <small>Pengeluaran bersih {{ money(report.finance.expense) }}</small>
          </NuxtLink>
          <NuxtLink v-if="report.rental" :to="base + 'rentals'" class="metric">
            <span>Sedang disewa</span><strong>{{ report.rental.out }} sewa</strong>
            <small>{{ report.rental.late }} terlambat · {{ report.rental.today }} kembali hari ini</small>
          </NuxtLink>
          <NuxtLink v-if="report.stock" :to="base + 'inventory'" class="metric">
            <span>Persediaan aktif</span><strong>{{ report.stock.tracked }} jenis barang</strong>
            <small>{{ report.stock.empty }} kehabisan stok</small>
          </NuxtLink>
        </div>
        <section aria-labelledby="alerts-title">
          <h3 id="alerts-title">Pusat notifikasi <span class="badge">{{ alerts.length }}</span></h3>
          <p v-if="!alerts.length" class="muted">Tidak ada pemberitahuan dari fitur yang dapat Anda akses.</p>
          <NuxtLink v-for="item in alerts" :key="item.text" :to="base + item.path" class="task">
            <span><b v-if="item.urgent" class="loss">Perhatian · </b>{{ item.text }}</span>
            <span class="action">{{ item.action }} →</span>
          </NuxtLink>
        </section>
      </template>
    </template>
  </section>
</template>

<style scoped>
.overview { display:grid; gap:1.15rem; margin-bottom:1.5rem; overflow-wrap:anywhere }
.overview :is(h2,h3,p) { margin:0 }
.overview h2 { font-size:1.35rem }
.overview h3 { margin-bottom:.7rem }
.metrics { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,13rem),1fr)); gap:.8rem }
.metric,.task { color:var(--ink); text-decoration:none; min-width:0 }
.metric { display:grid; align-content:start; gap:.45rem; background:var(--canvas); border:1px solid var(--line); border-radius:1rem; padding:1rem }
.featured,.badge { background:var(--warm) }
.badge { color:var(--link); border-radius:1rem; padding:.15rem .6rem; font-size:.87rem }
.metric strong { font-size:clamp(1.1rem,1.7vw,1.5rem); line-height:1.25; font-variant-numeric:tabular-nums }
.overview small { color:var(--muted); line-height:1.5 }
.task { display:flex; align-items:center; justify-content:space-between; flex-wrap:wrap; gap:.4rem; padding:.85rem 0; border-top:1px solid var(--line) }
.action { font-weight:600; color:var(--link) }
.metric:hover { border-color:var(--accent) }
.task:hover .action { text-decoration:underline }
.loss { color:var(--danger) }
</style>
