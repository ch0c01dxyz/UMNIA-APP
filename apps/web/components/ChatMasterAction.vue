<script setup lang="ts">
import { ApiError, apiFetch } from '~/lib/api'
import { isBillingPeriod } from '~/lib/billingPeriod'

interface CatalogItem { id: string, workspace_id: string, name: string, sku: string, status: string }
const props = defineProps<{ workspace: string, proposal: { kind: string, fields: Record<string, string> } }>()
const emit = defineEmits<{ saved: [message: string] }>()
const session = useNuxtApp().$session
const ws = props.workspace
const token = session?.token.value
const actor = session?.subjectId.value
const proposal = props.proposal
const kind = proposal.kind
const labels: Record<string, string> = { customer: 'pelanggan', item: 'barang', price: 'tarif' }
const pages: Record<string, string> = { customer: 'customers', item: 'catalog', price: 'prices' }
const title = labels[kind] || ''
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const fields = proposal.fields
const name = ref(fields.name || '')
const sku = ref(fields.sku || '')
const unit = ref(fields.unit || '')
const amount = ref(fields.amount || '')
const period = ref(isBillingPeriod(fields.period) ? fields.period : '')
const id = useId()
const item = ref('')
const options = ref<CatalogItem[]>([])
const offset = ref(0)
const more = ref(false)
const fetching = ref(false)
const listError = ref('')
const pageSize = 50
const saving = ref(false)
const uncertain = ref(false)
const saved = ref(false)
const errorMessage = ref('')
let mounted = false
let key = ''
const current = computed(() => !!token && !!actor && token === session?.token.value &&
  actor === session?.subjectId.value && props.workspace === ws && props.proposal === proposal && uuid.test(ws))
const frozen = computed(() => saving.value || uncertain.value)
onMounted(() => { mounted = true; if (current.value && kind === 'price') void loadPage(0) })
onUnmounted(() => { mounted = false })

async function loadPage(next: number) {
  if (!current.value || fetching.value || frozen.value) return
  fetching.value = true
  listError.value = ''
  try {
    const { data } = await apiFetch<{items: CatalogItem[]}>(session, `/api/workspaces/${ws}/catalog/items?limit=${pageSize}&offset=${next}`)
    if (!mounted || !current.value) return
    if (!Array.isArray(data?.items) || data.items.some(o => !o || o.workspace_id !== ws || !uuid.test(o.id))) throw new Error()
    more.value = data.items.length === pageSize
    if (!data.items.length && next > offset.value) return
    options.value = data.items.filter(o => o.status === 'active')
    offset.value = next
    item.value = options.value.find(o => o.id === fields.item || o.sku === fields.item)?.id ?? ''
  } catch (e) {
    if (mounted && current.value) listError.value = e instanceof ApiError ? e.message : 'Daftar barang gagal dimuat.'
  } finally {
    fetching.value = false
  }
}

async function save() {
  if (!current.value || saving.value || saved.value || !title || (uncertain.value && kind !== 'price')) return
  errorMessage.value = ''
  const base = `/api/workspaces/${ws}`
  let path: string
  let body: Record<string,string>
  if (kind === 'price') {
    const input = amount.value.trim()
    const validAmount = /^(?:0|[1-9][0-9]*|[1-9][0-9]{0,2}(?:\.[0-9]{3})+)(?:,00)?$/.test(input)
    const digits = input.replace(/,00$/, '').replaceAll('.', '')
    if (!validAmount || digits.length > 19 || BigInt(digits) > 9223372036854775807n || !isBillingPeriod(period.value) ||
        !options.value.some(o => o.id === item.value)) {
      errorMessage.value = 'Pilih barang dan periode, lalu isi nominal rupiah bulat. Contoh 10.000.'
      return
    }
    path = `${base}/catalog/items/${item.value}/prices`
    body = { amount_minor: digits, currency: 'IDR', billing_period: period.value }
    if (!globalThis.crypto?.randomUUID) { errorMessage.value = 'Browser ini memerlukan koneksi aman untuk menyimpan tarif.'; return }
    key ||= crypto.randomUUID()
  } else {
    const n = name.value.trim()
    if (!n || [...n].length > 200 || (kind === 'item' && (!sku.value.trim() || [...sku.value.trim()].length > 64 || !unit.value.trim() || [...unit.value.trim()].length > 32))) {
      errorMessage.value = 'Lengkapi semua kolom yang tersedia sebelum menyimpan.'
      return
    }
    path = kind === 'customer' ? `${base}/customers` : `${base}/catalog/items`
    body = kind === 'customer' ? { display_name: n } : { name: n, sku: sku.value.trim(), unit: unit.value.trim() }
  }
  saving.value = true
  try {
    const { data, status } = await apiFetch<Record<string,string>>(session, path, { method: 'POST', body, idempotencyKey: key || undefined })
    if (!mounted || !current.value) return
    if (!data || !uuid.test(data.id) || data.workspace_id !== ws ||
      !(status === 201 || (kind === 'price' && status === 200)) ||
      (kind === 'price' && (data.catalog_item_id !== item.value || data.client_request_id !== key)) ||
      !Object.entries(body).every(([field, value]) => data[field] === value)) throw new Error()
    saved.value = true
    emit('saved', `${title.charAt(0).toUpperCase() + title.slice(1)} berhasil disimpan.`)
  } catch (e) {
    if (!mounted || !current.value) return
    if (e instanceof ApiError && e.status !== 408 && e.status < 500 && !uncertain.value) {
      key = ''
      errorMessage.value = e.message
    } else {
      uncertain.value = true
      errorMessage.value = kind === 'price'
        ? 'Hasil penyimpanan belum terkonfirmasi. Anda bisa memeriksa menu Tarif atau mengirim ulang tarif yang sama.'
        : 'Hasil penyimpanan belum terkonfirmasi. Periksa daftar sebelum menambahkan data yang sama.'
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <section v-if="title" class="card" :aria-labelledby="id + '-heading'">
    <h3 :id="id + '-heading'">Tambah {{ title }}</h3>
    <p v-if="!current" role="status">Sesi atau workspace berubah. Buka Asisten AI di workspace tujuan untuk membuat usulan baru.</p>
    <p v-else-if="saved" role="status">Data {{ title }} berhasil disimpan.</p>
    <form v-else @submit.prevent="save">
      <p>Periksa isian sebelum menyimpannya ke workspace ini.</p>
      <fieldset :disabled="frozen" class="action-fields">
        <div v-if="kind !== 'price'" class="field"><label :for="id+'-name'">Nama {{ title }}</label><input :id="id+'-name'" v-model="name" required maxlength="200"></div>
        <template v-if="kind === 'item'">
          <div class="field"><label :for="id+'-sku'">Kode barang (SKU)</label><input :id="id+'-sku'" v-model="sku" required maxlength="64"></div>
          <div class="field"><label :for="id+'-unit'">Satuan barang</label><input :id="id+'-unit'" v-model="unit" required maxlength="32" placeholder="Contoh: buah"></div>
        </template>
        <template v-if="kind === 'price'">
          <div class="field"><label :for="id+'-item'">Barang yang akan diberi tarif</label>
            <select :id="id+'-item'" v-model="item" required :disabled="fetching">
              <option value="">Pilih barang</option><option v-for="o in options" :key="o.id" :value="o.id">{{ o.name }} · {{ o.sku }}</option>
            </select>
            <p v-if="fields.item" class="hint">Barang dalam usulan: {{ fields.item }}</p>
            <p v-if="fetching" role="status">Memuat barang…</p>
            <p v-else-if="!options.length && !listError" class="hint">Belum ada barang aktif pada halaman ini.</p>
            <p v-if="listError" role="alert">{{ listError }} <button type="button" class="btn btn-secondary" @click="loadPage(offset)">Muat ulang barang</button></p>
            <TablePager :size="pageSize" :offset="offset" :more="more" :busy="fetching" next-label="Berikutnya" @previous="loadPage(offset-pageSize)" @next="loadPage(offset+pageSize)" />
          </div>
          <div class="field"><label :for="id+'-period'">Periode sewa</label><select :id="id+'-period'" v-model="period" required>
            <option value="">Pilih periode</option><option value="day">Harian</option><option value="week">Mingguan</option><option value="month">Bulanan</option>
          </select></div>
          <div class="field"><label :for="id+'-amount'">Tarif per periode (Rp)</label><input :id="id+'-amount'" v-model="amount" inputmode="decimal" maxlength="30" required placeholder="10.000"></div>
        </template>
      </fieldset>
      <p v-if="errorMessage" role="alert">{{ errorMessage }}</p>
      <NuxtLink v-if="uncertain" :to="`/workspaces/${ws}/${pages[kind]}`">Periksa daftar {{ title }}</NuxtLink>
      <button v-if="!uncertain || kind === 'price'" type="submit" class="btn" :disabled="saving || fetching">{{ saving ? 'Menyimpan…' : uncertain ? 'Kirim ulang tarif yang sama' : 'Simpan ' + title }}</button>
    </form>
  </section>
</template>

<style scoped>
.action-fields { border: 0; padding: 0; margin: 0; min-width: 0; }
</style>
