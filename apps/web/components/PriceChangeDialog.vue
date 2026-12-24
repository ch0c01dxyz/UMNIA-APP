<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import { formatRateAmount, type BillingPeriod } from '~/lib/billingPeriod'

const props = defineProps<{
  row: { id: string, workspace_id: string, catalog_item_id: string, amount_minor: string, billing_period: BillingPeriod, currency: string }
  itemLabel: string
  remove: boolean
}>()
const emit = defineEmits<{ close: [], saved: [] }>()
const session = useNuxtApp().$session
const route = useRoute()
const dialog = ref<HTMLDialogElement>()
const amount = ref(props.row.amount_minor)
const period = ref(props.row.billing_period)
const currency = ref(props.row.currency)
const busy = ref(false)
const error = ref('')
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())

async function save() {
  if (busy.value || !session) return
  if (!props.remove && (!/^(0|[1-9]\d{0,18})$/.test(amount.value) || BigInt(amount.value) > 9223372036854775807n)) {
    error.value = 'Masukkan harga dalam angka bulat, misalnya 10000.'
    return
  }
  busy.value = true
  error.value = ''
  const { workspace_id, catalog_item_id, id } = props.row
  try {
    await apiFetch(session, `/api/workspaces/${workspace_id}/catalog/items/${catalog_item_id}/prices/${id}/${props.remove ? 'remove' : 'edit'}`, {
      method: 'POST',
      body: props.remove ? {} : { amount_minor: amount.value, currency: currency.value, billing_period: period.value }
    })
    emit('saved')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) redirectToLogin(session, route.fullPath)
    else error.value = err instanceof ApiError ? err.message : 'Perubahan belum terkonfirmasi. Tutup lalu muat ulang halaman untuk melihat tarif terakhir.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <dialog ref="dialog" class="price-change" aria-labelledby="change-price-heading" aria-describedby="change-price-item change-price-impact" @cancel.prevent="!busy && emit('close')">
    <form @submit.prevent="save">
      <h2 id="change-price-heading">{{ remove ? 'Hapus tarif' : 'Edit tarif' }}</h2>
      <p id="change-price-item"><strong>{{ itemLabel }}</strong> · {{ formatRateAmount(row.amount_minor, row.currency) }}</p>
      <p id="change-price-impact">{{ remove ? 'Tarif ini akan dihapus dari daftar. Jika ada tarif lain yang berlaku, penawaran baru akan menggunakannya.' : 'Harga baru akan digunakan sesuai periode dan jadwal berlakunya.' }} Nilai sewa yang sudah disepakati tetap tersimpan.</p>
      <template v-if="!remove">
        <label for="edit-rate-amount">Harga per periode</label>
        <input id="edit-rate-amount" v-model="amount" type="text" inputmode="numeric" maxlength="19" required :disabled="busy">
        <label for="edit-rate-period">Periode tarif</label>
        <select id="edit-rate-period" v-model="period" :disabled="busy"><option value="day">Harian</option><option value="week">Mingguan</option><option value="month">Bulanan</option></select>
        <label for="edit-rate-currency">Mata uang</label>
        <input id="edit-rate-currency" v-model="currency" type="text" pattern="[A-Z]{3}" maxlength="3" required :disabled="busy">
      </template>
      <p v-if="error" role="alert">{{ error }}</p>
      <div class="actions">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">Batal</button>
        <button type="submit" class="btn btn-primary" :disabled="busy">{{ busy ? 'Memproses…' : remove ? 'Ya, hapus tarif' : 'Simpan perubahan' }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.price-change { width: min(30rem, calc(100% - 2rem)); max-height: 90dvh; overflow: auto; border-radius: 1rem; padding: 1.25rem; color: var(--ink); background: var(--surface); border: 1px solid var(--line); }
.price-change::backdrop { background: rgb(0 0 0 / 55%); }
.price-change form { display: grid; gap: .65rem; }
.actions { display: flex; flex-wrap: wrap; gap: .5rem; justify-content: end; margin-top: .75rem; }
</style>
