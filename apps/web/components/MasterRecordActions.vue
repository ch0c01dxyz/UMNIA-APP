<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

type MasterRow = { id: string, workspace_id: string } & (
  { display_name: string } | { name: string, sku: string, unit: string, revision: number }
)
const props = defineProps<{ row: MasterRow, disabled?: boolean }>()
const emit = defineEmits<{ saved: [notice: string] }>()
const session = useNuxtApp().$session
const route = useRoute()
const label = computed(() => 'display_name' in props.row ? 'pelanggan' : 'barang')
const title = computed(() => 'display_name' in props.row ? props.row.display_name : props.row.name)
const dialog = ref<HTMLDialogElement>()
const descriptionId = useId()
const mode = ref<'edit' | 'delete' | null>(null)
const name = ref('')
const sku = ref('')
const unit = ref('')
const busy = ref(false)
const error = ref('')
let snapshot: MasterRow | null = null

async function open(action: 'edit' | 'delete') {
  snapshot = { ...props.row }
  name.value = title.value
  if ('sku' in snapshot) {
    sku.value = snapshot.sku
    unit.value = snapshot.unit
  }
  error.value = ''
  mode.value = action
  await nextTick()
  dialog.value?.showModal()
}

function onClose(event: Event) {
  // The browser can deliver close after the user has reopened the dialog.
  const current = dialog.value
  if (current && current === event.target && !current.open) mode.value = null
}

async function save() {
  const row = snapshot
  if (!row || busy.value || !mode.value) return
  const customer = 'display_name' in row
  const action = mode.value
  const token = session.token.value
  const expected = customer ? { prior_name: row.display_name } : { prior_revision: row.revision }
  const values = action === 'delete' ? {} : customer ? { name: name.value } : { name: name.value, sku: sku.value, unit: unit.value }
  busy.value = true
  error.value = ''
  try {
    const path = customer ? 'customers' : 'catalog/items'
    await apiFetch(session, `/api/workspaces/${row.workspace_id}/${path}/${row.id}/${action}`, { method: 'POST', body: { ...expected, ...values } })
    if (!dialog.value || token !== session.token.value) return
    dialog.value.close()
    emit('saved', action === 'edit' ? 'Perubahan tersimpan.' : 'Data berhasil dihapus.')
  } catch (err) {
    if (!dialog.value || token !== session.token.value) return
    if (err instanceof ApiError && err.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = err instanceof ApiError ? err.message : 'Periksa kembali daftar dan coba lagi.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="row-actions">
    <button class="btn btn-secondary" type="button" :disabled="disabled" :aria-label="`Edit ${label} ${title}`" @click="open('edit')">Edit</button>
    <button class="btn btn-secondary" type="button" :disabled="disabled" :aria-label="`Hapus ${label} ${title}`" @click="open('delete')">Hapus</button>
  </div>
  <dialog v-if="mode" ref="dialog" class="master-dialog card" :aria-label="`${mode === 'edit' ? 'Ubah' : 'Hapus'} ${label}`" :aria-describedby="mode === 'delete' ? descriptionId : undefined" @cancel="busy && $event.preventDefault()" @close="onClose">
    <form @submit.prevent="save">
      <h3>{{ mode === 'edit' ? 'Ubah' : 'Hapus' }} {{ label }}</h3>
      <template v-if="mode === 'edit'">
        <label class="field">Nama {{ label }}<input v-model="name" required autofocus></label>
        <template v-if="'sku' in row">
          <label class="field">Kode barang<input v-model="sku" required></label>
          <label class="field">Satuan<input v-model="unit" required></label>
        </template>
      </template>
      <p v-else :id="descriptionId">Hapus <strong>{{ title }}</strong> dari daftar? Data yang sudah digunakan dalam transaksi tetap disimpan.</p>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <div class="master-buttons">
        <button class="btn btn-secondary" type="button" :disabled="busy" :autofocus="mode === 'delete'" @click="dialog?.close()">Batal</button>
        <button class="btn" type="submit" :disabled="busy">{{ busy ? 'Memproses…' : mode === 'edit' ? 'Simpan perubahan' : 'Ya, hapus' }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.row-actions { display: flex; flex-wrap: wrap; gap: .5rem; }
.master-dialog { margin: auto; width: min(28rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem); color: inherit; white-space: normal; }
.master-dialog::backdrop { background: rgb(0 0 0 / 48%); }
.master-buttons { display: flex; gap: .5rem; justify-content: flex-end; flex-wrap: wrap; margin-top: 1rem; }
</style>
