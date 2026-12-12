<script setup lang="ts">
import tokens from '~/assets/payment-summary/tokens.json'
import { ApiError, apiFetch, loginUrl, redirectToLogin, resolveLoginTarget } from '~/lib/api'
import {
  broochExample, decemberReturnsExample, formatDailyRate, isLateFeeSettings, readDailyRate, standaloneRentExamples,
  type LateFeePolicy, type LateFeeSettings
} from '~/lib/rentalLateFees'

definePageMeta({ key: route => route.path })
useHead({ title: 'Pengaturan denda — UMNIA' })

const pageStyle = Object.fromEntries(Object.entries(tokens).map(([key, { $value }]) => [
  `--fee-${key}`, 'components' in $value
    ? `color(srgb ${$value.components.join(' ')})`
    : `${$value.value}${$value.unit}`
]))
const route = useRoute()
const router = useRouter()
const session = useNuxtApp().$session
const pagePath = route.path
const workspaceId = resolveLoginTarget(pagePath) === pagePath ? String(route.params.id).toLowerCase() : ''
const apiPath = `/api/workspaces/${workspaceId}/rental/late-fee-settings`
const mounted = ref(false)
const active = computed(() => mounted.value && router.currentRoute.value.path === pagePath)
const saved = shallowRef<LateFeeSettings | null>(null)
const method = ref<LateFeePolicy['method']>('fixed')
const rates = reactive({ fixed: '', asset_percent: '', rent_percent: '' })
const courierBasis = ref<LateFeePolicy['courier_date_basis']>('received')
const setRule = ref<LateFeePolicy['set_rule']>('cost_share')
const rounded = ref(false)
const saving = ref(false)
const needsReload = ref(false)
const reloadButton = ref<HTMLButtonElement | null>(null)
const methodField = ref<HTMLSelectElement | null>(null)
const problem = ref('')
const success = ref('')
const policy = computed<LateFeePolicy | null>(() => {
  const rate = readDailyRate(method.value, rates[method.value])
  return rate === null ? null : {
    method: method.value, rate_value: rate, set_rule: setRule.value, rounding_enabled: rounded.value,
    courier_date_basis: courierBasis.value
  }
})
const example = computed(() => policy.value && broochExample(policy.value))
const otherExamples = computed(() => {
  if (!policy.value) return []
  const rent = standaloneRentExamples(policy.value)
  if (rent) return [
    { label: 'Barang satuan terlambat satu hari', fee: rent.oneDay },
    { label: 'Jika terlambat tiga hari', fee: rent.threeDays }
  ]
  const returns = decemberReturnsExample(policy.value)
  return returns ? [{ label: 'Dua barang kembali pada tanggal berbeda', fee: returns }] : []
})
const canSave = computed(() => saved.value && policy.value && !saving.value && !needsReload.value &&
  (saved.value.revision === 0 || !samePolicy(saved.value, policy.value)))

function samePolicy(a: LateFeePolicy, b: LateFeePolicy) {
  return a.method === b.method && a.rate_value === b.rate_value &&
    a.set_rule === b.set_rule && a.rounding_enabled === b.rounding_enabled &&
    a.courier_date_basis === b.courier_date_basis
}

function showSettings(row: LateFeeSettings) {
  saved.value = row
  method.value = row.method
  Object.assign(rates, { fixed: '10000', asset_percent: '2', rent_percent: '5' })
  rates[row.method] = formatDailyRate(row.method, row.rate_value)
  setRule.value = row.set_rule
  rounded.value = row.rounding_enabled
  courierBasis.value = row.courier_date_basis
}

let generation = 0
let redirecting = false
function denyAccess() {
  saved.value = null
  problem.value = 'Pengaturan hanya tersedia untuk pemilik usaha dengan fitur Rental aktif.'
}

async function loadSettings(manual = false) {
  const request = ++generation
  saved.value = null
  saving.value = false
  needsReload.value = false
  problem.value = ''
  success.value = ''
  // Session.set changes token and subject separately. Read only the settled identity.
  await nextTick()
  if (request !== generation || !active.value || redirecting) return
  if (!session?.token.value || !session.subjectId.value) {
    redirecting = true
    await navigateTo(loginUrl(pagePath), { replace: true })
    return
  }
  if (!workspaceId) {
    problem.value = 'Tautan pengaturan tidak valid. Buka kembali dari halaman Draf sewa.'
    return
  }
  try {
    const { status, data } = await apiFetch<unknown>(session, apiPath)
    if (request !== generation) return
    if (status !== 200 || !isLateFeeSettings(data, workspaceId)) throw new Error('Invalid settings response')
    showSettings(data)
  } catch (error) {
    if (request !== generation) return
    if (error instanceof ApiError && error.status === 401) {
      redirecting = true
      redirectToLogin(session, pagePath)
    } else if (error instanceof ApiError && error.status === 403) {
      denyAccess()
    } else {
      problem.value = 'Pengaturan belum dapat dimuat.'
    }
  } finally {
    if (manual) {
      await nextTick()
      if (request === generation) (methodField.value ?? reloadButton.value)?.focus()
    }
  }
}

async function saveSettings() {
  if (!canSave.value || !active.value || !saved.value || !policy.value) return
  const request = generation
  const previous = saved.value
  const submitted = policy.value
  saving.value = true
  problem.value = ''
  success.value = ''
  try {
    const { status, data } = await apiFetch<unknown>(session, apiPath, {
      method: 'POST', body: { expected_revision: previous.revision, ...submitted }
    })
    if (request !== generation) return
    // An explicit first save or a changed policy advances exactly one revision.
    if (status !== 200 || !isLateFeeSettings(data, workspaceId) || !samePolicy(data, submitted) ||
        data.revision !== previous.revision + 1) {
      throw new Error('Invalid save response')
    }
    showSettings(data)
    success.value = 'Pengaturan denda tersimpan.'
  } catch (error) {
    if (request !== generation) return
    if (error instanceof ApiError && error.status === 401) {
      redirecting = true
      redirectToLogin(session, pagePath)
    } else if (error instanceof ApiError && error.status === 403) {
      denyAccess()
    } else {
      needsReload.value = true
      problem.value = error instanceof ApiError && error.status === 409
        ? 'Pengaturan sudah berubah. Muat ulang pilihan yang tersimpan sebelum mengedit lagi.'
        : 'Hasil penyimpanan belum dapat dipastikan. Muat ulang untuk memeriksa pilihan yang tersimpan.'
    }
  } finally {
    if (request === generation) {
      saving.value = false
      if (problem.value) {
        await nextTick()
        if (request === generation) reloadButton.value?.focus()
      }
    }
  }
}

watch([active, () => session?.token.value, () => session?.subjectId.value], () => loadSettings(), { flush: 'sync' })
onMounted(() => { mounted.value = true })
onBeforeUnmount(() => { mounted.value = false })
</script>

<template>
  <main id="konten" class="page settings" :style="pageStyle">
    <nav v-if="workspaceId" class="site-nav page-nav" aria-label="Navigasi sewa">
      <NuxtLink :to="`/workspaces/${workspaceId}/rentals`">Kembali ke Draf sewa</NuxtLink>
    </nav>
    <h1>Pengaturan denda</h1>
    <p class="tagline">Atur tarif keterlambatan harian untuk usaha ini.</p>
    <div v-if="problem" class="alert" role="alert">
      <p>{{ problem }}</p>
      <button v-if="workspaceId" ref="reloadButton" type="button" class="btn btn-secondary" @click="loadSettings(true)">Muat ulang</button>
    </div>
    <p v-if="!saved && !problem" role="status">Memuat pengaturan…</p>
    <form v-if="saved" @submit.prevent="saveSettings" @input="success = ''">
      <fieldset :disabled="saving || needsReload">
        <legend>Aturan per hari</legend>
        <p class="hint">Tarif tetap yang disimpan berlaku untuk serah terima berikutnya. Setiap barang yang kembali terlambat menambah tagihan sesuai jumlah hari kalender di WIB. Metode persentase tersedia untuk simulasi.</p>
        <div class="field">
          <label for="fee-method">Metode denda</label>
          <select id="fee-method" ref="methodField" v-model="method">
            <option value="fixed">Nominal tetap per barang</option>
            <option value="asset_percent">Persentase dari modal</option>
            <option value="rent_percent">Persentase dari harga sewa</option>
          </select>
        </div>
        <div class="field">
          <label for="fee-rate">{{ method === 'fixed' ? 'Tarif per barang per hari (Rp)' : 'Persentase per hari (%)' }}</label>
          <input id="fee-rate" v-model="rates[method]" type="text" :inputmode="method === 'fixed' ? 'numeric' : 'decimal'"
                 :aria-invalid="!policy" aria-describedby="rate-hint" autocomplete="off">
          <p id="rate-hint" :class="policy ? 'hint' : 'field-error'">
            <template v-if="method === 'fixed'">Isi nominal dalam rupiah utuh, misalnya 10.000.<span v-if="!policy"> Rentang 0 sampai 2.147.483.647.</span></template>
            <template v-else>Isi persentase hingga dua angka desimal, misalnya 2,5.<span v-if="!policy"> Rentang 0 sampai 21.474.836,47%.</span></template>
          </p>
        </div>
        <div v-if="method !== 'fixed'" class="field">
          <label for="set-rule">Jika sebagian set terlambat</label>
          <select id="set-rule" v-model="setRule">
            <option value="cost_share">Porsi modal barang terlambat</option>
            <option value="whole_set">Set tetap dihitung utuh</option>
          </select>
          <p v-if="setRule === 'whole_set'" class="hint">Satu set dihitung sekali per hari selama masih ada barang yang terlambat.</p>
        </div>
        <div class="field">
          <label for="courier-basis">Batas hitung denda untuk pengembalian lewat kurir</label>
          <select id="courier-basis" v-model="courierBasis" aria-describedby="courier-example">
            <option value="received">Saat usaha menerima barang</option>
            <option value="dispatched">Saat pelanggan mengirim barang</option>
          </select>
          <p id="courier-example" class="hint">Misalnya, barang jatuh tempo 1 Desember, dikirim 2 Desember, dan diterima 4 Desember.
            Dengan pilihan ini, keterlambatannya {{ courierBasis === 'received' ? '3 hari' : '1 hari' }}.</p>
        </div>
        <label class="rounding">
          <input v-model="rounded" type="checkbox"> Bulatkan denda
        </label>
      </fieldset>

      <section class="preview" aria-labelledby="example-heading">
        <h2 id="example-heading">Simulasi denda</h2>
        <p class="hint">Simulasi ini tidak membuat tagihan.</p>
        <p>Hanya bros dari set Ksatria Bulan yang terlambat satu hari. Modal bros Rp200.000, modal set Rp3.050.000, dan harga sewa yang disepakati Rp400.000.</p>
        <div v-if="example">
          <p class="formula">{{ example.formula }}</p>
          <p v-if="rounded">Contoh pembulatan ke Rp1.000 terdekat dari {{ example.subtotal }}.</p>
          <p class="result" aria-live="polite">Denda contoh <strong>{{ example.result }}</strong></p>
        </div>
        <p v-else class="note">Masukkan tarif yang valid untuk melihat hasilnya.</p>
        <article v-for="item in otherExamples" :key="item.label" :aria-label="item.label">
          <h3>{{ item.label }}</h3>
          <p class="formula">{{ item.fee.formula }}</p>
          <p>Subtotal sebelum pembulatan {{ item.fee.subtotal }}.</p>
          <dl class="result">
            <dt>Total denda contoh</dt>
            <dd><strong>{{ item.fee.result }}</strong></dd>
          </dl>
        </article>
      </section>

      <button type="submit" class="btn" :disabled="!canSave">
        {{ saving ? 'Menyimpan…' : 'Simpan pengaturan' }}
      </button>
      <p v-if="success" class="ok" role="status">{{ success }}</p>
    </form>
  </main>
</template>

<style scoped>
.settings { padding-top: var(--fee-step); overflow-wrap: anywhere; }
fieldset { min-width: 0; margin: var(--fee-section) 0 0; padding: 0; border: 0; }
legend, .preview h2 { font-weight: 700; font-size: 1.125rem; padding: 0; margin: 0; }
.rounding { display: flex; gap: var(--fee-step); align-items: center; min-height: var(--fee-control); margin-top: var(--fee-step); cursor: pointer; }
.rounding input { width: 1.125rem; height: 1.125rem; margin: 0; accent-color: var(--fee-ink); }
.preview { margin-top: var(--fee-inset); padding: var(--fee-inset); background: var(--fee-tint); border-inline-start: var(--fee-ring) solid var(--fee-accent); }
.preview article { margin-top: var(--fee-section); padding-top: var(--fee-inset); border-top: var(--fee-rule) solid var(--fee-muted); }
.preview h3 { margin: 0; }
.formula { color: var(--fee-muted); font-variant-numeric: tabular-nums; }
.result { margin-top: var(--fee-step); }
.result dd { margin: 0; }
.result strong { display: block; font-size: var(--fee-figure); font-variant-numeric: tabular-nums; }
</style>
