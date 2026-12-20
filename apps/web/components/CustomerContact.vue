<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

type Details = { whatsapp: string, email: string, address: string, revision: string }
const props = defineProps<{ contact: Details | null, endpoint: string }>()
const emit = defineEmits<{ saved: [contact: Details] }>()
const session = useNuxtApp().$session
const route = useRoute()
const draft = ref<Details>()
const filled = computed(() => !!(props.contact?.whatsapp || props.contact?.email || props.contact?.address))
const busy = ref(false)
const error = ref('')
let active = true
onBeforeUnmount(() => { active = false })

function edit() {
  error.value = ''
  draft.value = props.contact ? { ...props.contact } : { whatsapp: '', email: '', address: '', revision: '' }
}

async function save() {
  if (busy.value || !draft.value) return
  busy.value = true
  error.value = ''
  try {
    const { data } = await apiFetch<Details>(session, props.endpoint, { method: 'POST', body: draft.value })
    if (!active) return
    draft.value = undefined
    emit('saved', data)
  } catch (e) {
    if (!active) return
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, route.fullPath)
    error.value = e instanceof ApiError ? e.message : 'Periksa koneksi dan muat ulang profil untuk memastikan hasil penyimpanan.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="card" aria-label="Kontak pelanggan">
    <form v-if="draft" @submit.prevent="save">
      <CustomerContactFields v-model="draft" :disabled="busy" />
      <p class="muted">Kosongkan isian yang ingin dihapus, lalu simpan.</p>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
      <div class="flex flex-wrap gap-2">
        <button class="btn" :disabled="busy">{{ busy ? 'Menyimpan…' : 'Simpan kontak' }}</button>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="draft = undefined">Batal</button>
      </div>
    </form>
    <div v-else class="flex flex-wrap items-center justify-between gap-3">
      <div class="min-w-0 [overflow-wrap:anywhere]">
        <h2>Kontak pelanggan</h2>
        <p v-if="!filled" class="muted">Belum ada kontak.</p>
        <p v-if="contact?.whatsapp">WhatsApp {{ contact.whatsapp }}</p>
        <p v-if="contact?.email">{{ contact.email }}</p>
        <p v-if="contact?.address" class="whitespace-pre-line">{{ contact.address }}</p>
      </div>
      <button type="button" class="btn btn-secondary" @click="edit">{{ filled ? 'Edit kontak' : 'Tambah kontak' }}</button>
    </div>
  </section>
</template>
