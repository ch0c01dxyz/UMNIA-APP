<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'
import type { DocumentProfile } from '~/lib/documentProfile'

definePageMeta({ key: route => route.path })
useHead({ title: 'Profil dokumen sewa — UMNIA' })

type Profile = DocumentProfile & { revision: string }
const route = useRoute()
const session = useNuxtApp().$session
const page = route.path
const root = `/workspaces/${route.params.id}`
const profile = ref<Profile>()
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const images = { logo: 'Logo Usaha', signature: 'Tanda tangan' }
let generation = 0

async function request(save = false) {
  const id = ++generation
  saved.value = false
  error.value = ''
  busy.value = true
  if (!save) profile.value = undefined
  if (!session?.token.value || !session.subjectId.value) {
    redirectToLogin(session, page)
    return
  }
  try {
    const { data } = await apiFetch<Profile>(session, `/api${root}/rental/document-profile`,
      save ? { method: 'POST', body: profile.value } : {})
    if (id !== generation) return
    profile.value = data
    saved.value = save
  } catch (e) {
    if (id !== generation) return
    if (e instanceof ApiError && e.status === 401) return redirectToLogin(session, page)
    error.value = e instanceof ApiError ? e.message : 'Profil belum dapat diproses. Periksa koneksi dan coba lagi.'
  } finally {
    if (id === generation) busy.value = false
  }
}
onMounted(() => request())
watch([() => session?.token.value, () => session?.subjectId.value], () => request(), { flush: 'sync' })
onBeforeUnmount(() => { generation++ })

async function upload(event: Event, key: keyof typeof images) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !profile.value) return
  const id = generation
  saved.value = false
  error.value = ''
  if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 4194304) {
    error.value = 'Pilih gambar PNG atau JPG maksimal 4 MB.'
    return
  }
  busy.value = true
  const url = URL.createObjectURL(file)
  try {
    const img = new Image()
    img.src = url
    await img.decode()
    if (generation !== id) return
    const scale = Math.min(1, 320 / img.width, 132 / img.height)
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.width * scale))
    canvas.height = Math.max(1, Math.round(img.height * scale))
    canvas.getContext('2d')!.drawImage(img, 0, 0, canvas.width, canvas.height)
    const png = canvas.toDataURL('image/png').split(',')[1]
    if (!png || png.length > 174764) throw new Error()
    profile.value[key] = png
  } catch {
    if (id === generation) error.value = 'Gambar belum dapat dipakai. Coba gambar yang lebih kecil.'
  } finally {
    URL.revokeObjectURL(url)
    if (id === generation) busy.value = false
  }
}
</script>

<template>
  <main id="konten" class="page profile grid gap-5">
    <NuxtLink :to="root + '/rentals'">← Kembali ke Persewaan</NuxtLink>
    <h1>Profil dokumen sewa</h1>
    <p>Nama Usaha mengikuti data utama. Semua isian di sini opsional. Invoice dan kuitansi yang dicetak ulang memakai profil terbaru.</p>
    <form v-if="profile" @submit.prevent="request(true)" @input="saved = false">
      <fieldset class="grid gap-5" :disabled="busy">
        <section class="card grid content-start gap-4">
          <h2>Kontak Usaha</h2>
          <label class="field">Alamat<textarea v-model="profile.address" rows="3" maxlength="300" /></label>
          <label class="field">Nomor WhatsApp<input v-model="profile.whatsapp" type="tel" maxlength="32" placeholder="Contoh 0812 3456 7890"></label>
          <h2>Rekening pembayaran</h2>
          <p>Hanya tampil di invoice yang belum lunas. Isi ketiga kolom atau kosongkan semuanya.</p>
          <label class="field">Nama bank<input v-model="profile.bank" maxlength="80"></label>
          <label class="field">Nomor rekening<input v-model="profile.account" inputmode="numeric" pattern="[0-9]{4,34}" maxlength="34" placeholder="Tanpa spasi atau tanda hubung"></label>
          <label class="field">Atas nama<input v-model="profile.holder" maxlength="120"></label>
        </section>
        <section class="card grid content-start gap-4">
          <h2>Pesan dan identitas</h2>
          <label class="field">Catatan untuk pelanggan<textarea v-model="profile.note" maxlength="500" rows="3" placeholder="Contoh Terima kasih sudah menyewa di tempat kami." /></label>
          <label class="field">Nama penanda tangan<input v-model="profile.signer" maxlength="100" :required="!!profile.signature"></label>
          <p>Petugas yang mencetak dan pelanggan dapat melihat gambar ini. Gunakan hanya gambar yang boleh dibagikan. Tanda tangan berupa gambar tanpa verifikasi digital.</p>
          <div v-for="(label, key) in images" :key="key" class="grid gap-2">
            <label class="field">{{ label }} (PNG atau JPG, maksimal 4 MB)<input type="file" accept="image/png,image/jpeg" @change="upload($event,key)"></label>
            <div v-if="profile[key]" class="flex flex-wrap items-center gap-3">
              <img :src="'data:image/png;base64,' + profile[key]" :alt="label">
              <button type="button" class="btn btn-secondary" @click="profile[key] = ''; saved = false">Hapus {{ label.toLowerCase() }}</button>
            </div>
          </div>
        </section>
      </fieldset>
      <button class="btn mt-4" :disabled="busy">Simpan profil</button>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="busy || saved" role="status">{{ busy ? 'Memproses profil…' : 'Profil dokumen tersimpan.' }}</p>
  </main>
</template>

<style scoped>
.profile { width:min(100%, 66rem); margin-inline:auto }
.profile :is(fieldset,section,div,label,input,textarea) { min-width:0; max-width:100% }
.profile fieldset { grid-template-columns: minmax(0, 1fr) }
@media (min-width: 64rem) { .profile fieldset { grid-template-columns: repeat(2, minmax(0, 1fr)) } }
.profile .field { margin:0; font-weight:600 }
.profile :is(input,textarea) { width:100%; margin-top:.35rem; font-weight:400 }
.profile input::file-selector-button { padding:.65rem; border:1px solid var(--line); background:var(--wash); color:var(--link); border-radius:.55rem; cursor:pointer }
.profile img { max-width:min(100%, 10rem); max-height:5rem; background:white; border-radius:.5rem }
</style>
