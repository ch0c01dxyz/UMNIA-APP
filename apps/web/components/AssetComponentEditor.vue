<script setup lang="ts">
import { codePattern, sameRoster, validRoster, type Item } from '~/lib/rentalComponents'

const props = defineProps<{ workspace: string, asset: string, serial: string }>()
const draft = ref<{ code: string, name: string, cost: string }[]>([])
const notice = ref('')
const reloadRequired = ref(false)
const { record, pending, error, request } = useComponentRecord(
  () => `/api/workspaces/${props.workspace}/assets/${props.asset}/components`,
  (data): data is import('~/lib/rentalComponents').Roster => validRoster(data, props.workspace, props.asset),
  () => { draft.value = []; notice.value = ''; reloadRequired.value = false }
)
watch(record, row => {
  if (row) draft.value = row.items.map(item => ({ code: item.code, name: item.name, cost: String(item.asset_cost_idr) }))
}, { flush: 'sync' })

const items = computed(() => draft.value.map(item => ({
  code: item.code.trim(), name: item.name.trim(), asset_cost_idr: Number(item.cost)
})))
const problem = computed(() => {
  if (items.value.some(item => !codePattern.test(item.code))) return 'Isi kode setiap barang dengan 1–64 huruf, angka, titik, garis bawah, atau tanda hubung.'
  if (new Set(items.value.map(item => item.code)).size !== items.value.length) return 'Setiap barang memerlukan kode yang berbeda.'
  if (items.value.some(item => !item.name || [...item.name].length > 120)) return 'Isi nama setiap barang, maksimal 120 karakter.'
  if (draft.value.some((item, i) => !/^\d+$/.test(item.cost) || !Number.isSafeInteger(items.value[i].asset_cost_idr))) return 'Isi modal dengan angka rupiah utuh.'
  if (record.value && new TextEncoder().encode(JSON.stringify({ expected_revision: record.value.revision, items: items.value })).length > 16384)
    return 'Daftar terlalu panjang untuk disimpan. Persingkat nama atau kode barang.'
  return ''
})
const canSave = computed(() => record.value && !pending.value && !reloadRequired.value && !problem.value &&
  !sameRoster(items.value, record.value.items))

async function save() {
  if (!canSave.value || !record.value) return
  notice.value = ''
  const revision = record.value.revision
  const submitted: Item[] = items.value
  const status = await request({
    body: { expected_revision: revision, items: submitted },
    accept: row => row.revision === revision + 1 && sameRoster(row.items, submitted)
  })
  if (status === 200) notice.value = 'Isi set tersimpan.'
  else if (status === 409 || status >= 500) reloadRequired.value = true
}

async function reload() {
  if (await request() === 200) {
    notice.value = 'Isi set sudah dimuat ulang.'
    reloadRequired.value = false
  }
}
</script>

<template>
  <section class="card roster" aria-label="Isi set">
    <h3>Isi set {{ serial }}</h3>
    <p class="small muted">Daftarkan setiap barang beserta modalnya sebelum unit diserahkan kepada penyewa.</p>
    <div v-if="error" class="alert" role="alert">
      <p>{{ error }}</p>
      <button type="button" class="btn btn-secondary" :disabled="pending" @click="reload">Muat ulang isi set</button>
    </div>
    <p v-if="pending && !record" role="status">Memuat isi set…</p>
    <form v-if="record" @submit.prevent="save" @input="notice = ''">
      <fieldset :disabled="pending || reloadRequired">
        <p v-if="!draft.length">Unit ini dicatat sebagai satu barang.</p>
        <div v-for="(item, i) in draft" :key="i" class="item">
          <div class="field"><label :for="`component-code-${i}`">Kode barang {{ i + 1 }}</label>
            <input :id="`component-code-${i}`" v-model="item.code" maxlength="64" required></div>
          <div class="field"><label :for="`component-name-${i}`">Nama barang {{ i + 1 }}</label>
            <input :id="`component-name-${i}`" v-model="item.name" required></div>
          <div class="field"><label :for="`component-cost-${i}`">Modal barang {{ i + 1 }} (Rp)</label>
            <input :id="`component-cost-${i}`" v-model="item.cost" inputmode="numeric" required></div>
          <button type="button" class="link-button" :aria-label="`Hapus barang ${i+1}`" @click="draft.splice(i,1); notice = ''">Hapus barang</button>
        </div>
        <button type="button" class="btn btn-secondary" :disabled="draft.length >= 100" @click="draft.push({ code: '', name: '', cost: '' }); notice = ''">Tambah barang ke set</button>
      </fieldset>
      <p v-if="problem" class="field-error">{{ problem }}</p>
      <button type="submit" class="btn" :disabled="!canSave">Simpan isi set</button>
      <p v-if="notice" role="status" class="ok">{{ notice }}</p>
    </form>
  </section>
</template>

<style scoped>
.roster { margin: .5rem 0 1rem; }
.roster h3 { margin: 0; }
fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
.item { padding: 0 0 .5rem; border-bottom: 1px solid #e5e5e5; }
</style>
