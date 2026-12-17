<script setup lang="ts">
import { guides } from '~/lib/businessGuide'

useHead({ title: 'Panduan & API — UMNIA' })
const groups = [...new Set(guides.map(g => g.group))]
const group = ref('')
const query = ref('')
const technical = ref(false)
function address(endpoint: string) {
  const [method, path] = endpoint.split(' ')
  return method + ' /api' + (path.startsWith('/') ? '' : '/workspaces/{id}/') + path
}
const terms = computed(() => query.value.trim().toLowerCase().split(/\s+/))
const matches = computed(() => guides.filter(g => {
  if (group.value && g.group !== group.value) return false
  const text = [g.group, g.title, g.menu, ...g.steps, g.check, ...g.endpoints.flatMap(([path, note]) => [address(path), note]), ...g.sample].join(' ').toLowerCase()
  return terms.value.every(term => text.includes(term))
}))
function clear() {
  query.value = ''
  group.value = ''
}
</script>

<template>
  <main id="konten" class="page manual">
    <h1>Panduan &amp; API</h1>
    <p class="tagline">Cari tugas yang ingin Anda lakukan, lalu buka petunjuknya. Menu di Usaha Anda mengikuti modul aktif dan izin akun.</p>
    <div class="modes">
      <button type="button" class="btn btn-secondary" :aria-pressed="!technical" @click="technical = false">Cara menggunakan</button>
      <button type="button" class="btn btn-secondary" :aria-pressed="technical" @click="technical = true">Referensi API</button>
    </div>
    <div class="filters">
      <label class="field">Cari panduan atau alamat API
        <input v-model="query" type="search" placeholder="Misalnya, denda atau deposit" maxlength="120" />
      </label>
      <label class="field">Modul atau bagian
        <select v-model="group">
          <option value="">Semua bagian</option>
          <option v-for="name in groups" :key="name">{{ name }}</option>
        </select>
      </label>
    </div>
    <details v-if="technical" class="intro" open>
      <summary>Sebelum menghubungkan aplikasi</summary>
      <p>Gunakan HTTPS pada domain UMNIA Anda. Ketika mengirim JSON, gunakan <code>Content-Type: application/json</code>. Untuk masuk, kirim email dan password ke <code>POST /api/auth/login</code>. Gunakan <code>Authorization: Bearer &lt;token&gt;</code> untuk permintaan berikutnya. Jangan bagikan token atau mencatatnya di log.</p>
      <p>Ganti <code>{id}</code> dengan UUID dari <code>GET /api/workspaces</code>. Ambil ID lain dari data Usaha yang sama. Gunakan kode modul seperti <code>rental.basic</code>, <code>inventory.basic</code> atau <code>finance.basic</code>. Panggilan API tetap mengikuti hak akses pengguna.</p>
      <p>Untuk daftar pelanggan, barang, unit, tarif, anggota, stok atau draf, tambahkan <code>?limit=20&amp;offset=0</code>. Batas halaman 1–100. Tambah offset sesuai jumlah baris yang dibaca. Gunakan waktu ISO 8601, misalnya <code>2027-01-05T02:00:00Z</code> untuk pukul 09.00 WIB. Nominal IDR dalam rupiah penuh tanpa tanda baca.</p>
      <p>Gunakan header <code>Idempotency-Key</code> dengan UUID baru untuk pembuatan tarif, draf, kesepakatan, pemesanan unit, serah terima, pembayaran, penyesuaian deposit dan mutasi stok. Bila koneksi putus, periksa riwayat. Untuk mengulang tindakan yang sama, pertahankan kunci dan isi permintaannya.</p>
      <p>Jika gagal, periksa format data (400), masuk kembali (401), periksa izin atau modul (403), pastikan ID dan alamat sesuai (404), atau baca ulang data terbaru (409). Untuk gangguan layanan (5xx), hindari pengiriman transaksi berulang. Contoh respons di bawah hanya menampilkan sebagian kolom.</p>
    </details>
    <p class="muted" role="status">{{ matches.length }} topik ditemukan</p>
    <div v-if="!matches.length">
      <p>Coba kata yang lebih singkat, misalnya “sewa”, atau pilih semua bagian.</p>
      <button class="btn btn-secondary" type="button" @click="clear">Tampilkan semua topik</button>
    </div>
    <details v-for="g in matches" :key="g.title" class="topic" :open="!!group || matches.length === 1">
      <summary>
        <span>{{ g.group }}</span>
        <strong>{{ g.title }}</strong>
      </summary>
      <template v-if="!technical">
        <p class="path">{{ g.menu }}</p>
        <ol><li v-for="step in g.steps" :key="step">{{ step }}</li></ol>
        <p class="note">{{ g.check }}</p>
      </template>
      <template v-else>
        <dl>
          <template v-for="[endpoint, note] in g.endpoints" :key="endpoint">
            <dt><code>{{ address(endpoint) }}</code></dt>
            <dd>{{ note }}</dd>
          </template>
        </dl>
        <h2>Contoh permintaan</h2>
        <code class="example">{{ address(g.sample[0]) }}</code>
        <code class="example">{{ g.sample[1] }}</code>
        <h2>Cuplikan respons</h2>
        <code class="example">{{ g.sample[2] }}</code>
      </template>
    </details>
  </main>
</template>

<style scoped>
.manual { max-width: 60rem; }
.modes, .filters { display: flex; flex-wrap: wrap; gap: .75rem; margin-block: 1.2rem; }
.modes .btn { min-height: 44px; flex: 1 1 12rem; }
.modes [aria-pressed=true] { background: var(--action); border-color: var(--action); color: var(--on-action); }
.filters .field { flex: 1 1 14rem; min-width: 0; margin: 0; }
.filters .field:first-child { flex-grow: 2; }
details { margin-block: .75rem; border: 1px solid var(--line); border-radius: 1rem; }
details[open] { padding-bottom: 1rem; border-color: var(--accent); }
details > :not(summary) { margin-inline: 1rem; }
summary { display: flex; align-items: center; flex-wrap: wrap; gap: .4rem 1rem; cursor: pointer; padding: 1rem; border-radius: 1rem; }
summary:hover, .path { color: var(--link); }
summary:focus-visible { outline: 3px solid var(--accent); }
summary::after { content: '+'; margin-left: auto; font-size: 1.25rem; }
details[open] summary::after { content: '−'; }
summary span { min-width: 8rem; border-radius: .5rem; padding: .35rem .6rem; background: var(--warm); color: var(--link); font-size: .875rem; font-weight: 600; }
summary strong { flex: 1 1 15rem; }
.path { font-weight: 700; }
ol { padding-left: 1.5rem; }
li + li, dt { margin-top: .7rem; }
li::marker, dt { font-weight: 700; color: var(--link); }
dd { margin-left: 0; }
.example { display: block; background: var(--wash); padding: .6rem; white-space: pre-wrap; }
.note, .example { border-radius: .5rem; }
code { overflow-wrap: anywhere; }
@media (max-width: 38rem) {
  summary span { margin-right: auto; }
  summary strong { order: 1; flex-basis: 100%; }
}
</style>
