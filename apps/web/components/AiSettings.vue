<script setup lang="ts">
import { ApiError, apiFetch, redirectToLogin } from '~/lib/api'

type Settings = {
  mode: 'managed' | 'byok'
  provider: string
  model: string
  byok_available: boolean
  usage?: {
    start: string
    models: { service: 'managed' | 'openai' | 'deepseek' | 'unknown', model: string, requests: number, reported: number, input_tokens: number | null, output_tokens: number | null }[]
  }
}
const services = { managed: 'AI UMNIA', openai: 'Kunci sendiri (OpenAI)', deepseek: 'Kunci sendiri (DeepSeek)', unknown: 'Layanan belum tercatat' }
const month = new Intl.DateTimeFormat('id-ID', { month: 'long', year: 'numeric', timeZone: 'Asia/Jakarta' })
const count = new Intl.NumberFormat('id-ID')
const emit = defineEmits<{ saved: [] }>()
const route = useRoute()
const session = useNuxtApp().$session
const path = `/api/workspaces/${route.params.id}/ai-settings`
const settings = ref<Settings>()
const mode = ref<Settings['mode']>('managed')
const provider = ref('openai')
const model = ref('')
const opened = ref(false)
const busy = ref(false)
const error = ref('')
let active = true
onBeforeUnmount(() => { active = false })

async function request(form?: HTMLFormElement) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const key = form?.querySelector<HTMLInputElement>('input[type=password]')
    const body = mode.value === 'managed'
      ? { mode: 'managed' }
      : { mode: 'byok', provider: provider.value, model: model.value, api_key: key?.value }
    if (key) key.value = ''
    const { data } = await apiFetch<Settings>(session, path, form ? { method: 'PUT', body } : {})
    if (!active) return
    if (form) {
      emit('saved')
      return
    }
    settings.value = data
    mode.value = data.mode
    provider.value = data.mode === 'byok' ? data.provider : 'openai'
    model.value = data.mode === 'byok' ? data.model : ''
  } catch (e) {
    if (!active) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.path)
    else if (e instanceof ApiError && e.status === 403) {
      settings.value = undefined
      error.value = 'Hanya Pemilik dan Pengelola yang dapat mengatur AI.'
    } else error.value = form ? 'Belum tersimpan. Periksa pilihan Anda dan masukkan kembali kunci jika diperlukan.' : 'Pengaturan belum dapat dimuat. Tutup dan buka kembali panel ini.'
  } finally { busy.value = false }
}

function toggle() {
  opened.value = !opened.value
  settings.value = undefined
  if (opened.value) void request()
}
</script>

<template>
  <section class="ai-settings">
    <button type="button" class="btn" :disabled="busy" :aria-expanded="opened" aria-controls="ai-options" @click="toggle">
      Pengaturan AI <span aria-hidden="true">{{ opened ? '−' : '+' }}</span>
    </button>
    <div v-show="opened" id="ai-options">
      <p v-if="busy && !settings" role="status">Memuat pengaturan…</p>
      <form v-if="settings" autocomplete="off" @submit.prevent="request($event.currentTarget as HTMLFormElement)">
        <p>Aktif untuk Usaha ini <strong>{{ settings.mode === 'managed' ? 'AI UMNIA' : 'Kunci sendiri' }} · {{ settings.model || 'Diatur oleh UMNIA' }}</strong></p>
        <fieldset :disabled="busy">
          <legend>Pilih layanan untuk Asisten AI, latihan dan simulasi</legend>
          <div class="choices">
            <label><input v-model="mode" type="radio" value="managed" name="service"> AI UMNIA</label>
            <label><input v-model="mode" type="radio" value="byok" name="service" :disabled="!settings.byok_available"> Kunci sendiri (BYOK)</label>
          </div>
          <p v-if="!settings.byok_available">Kunci sendiri belum tersedia. Hubungi pengelola layanan.</p>
          <template v-if="mode === 'byok' && settings.byok_available">
            <p>Penyedia pilihan Anda akan menerima pertanyaan dan data Usaha terkait secara langsung. Biaya penggunaan seluruh tim ditagihkan oleh penyedia kepada Anda.</p>
            <label>Penyedia AI
              <select v-model="provider" @change="model = ''">
                <option value="openai">OpenAI</option>
                <option value="deepseek">DeepSeek</option>
              </select>
            </label>
            <label>ID model
              <input v-model.trim="model" required maxlength="100" pattern="(?![sS][kK]\x2d)[A-Za-z0-9][A-Za-z0-9._:\x2d]{0,99}" title="Gunakan ID model dari penyedia, tanpa spasi atau kunci API.">
            </label>
            <label>Kunci API
              <input :key="provider" type="password" required autocomplete="new-password" minlength="16" maxlength="512" pattern="[A-Za-z0-9_\x2d]{16,512}" aria-describedby="key-help">
            </label>
            <small id="key-help">Salin kunci dari akun penyedia. Kunci tidak ditampilkan lagi. Saat mengubah pengaturan, masukkan kembali kunci.</small>
          </template>
          <p v-else-if="mode === 'managed' && settings.mode === 'byok'">Menyimpan pilihan ini akan menghapus kunci API Usaha dari UMNIA.</p>
          <p v-else-if="mode === 'managed'">UMNIA mengatur model dan kunci untuk Anda.</p>
          <button class="btn" type="submit" :disabled="mode === 'byok' && !settings.byok_available">
            {{ busy ? 'Menyimpan…' : mode === 'managed' && settings.mode === 'byok' ? 'Hapus kunci dan gunakan AI UMNIA' : 'Simpan pengaturan AI' }}
          </button>
        </fieldset>
      </form>
      <section v-if="settings?.usage" class="usage" aria-labelledby="usage-title">
        <h3 id="usage-title">Pemakaian AI · {{ month.format(new Date(settings.usage.start)) }} (WIB)</h3>
        <p v-if="!settings.usage.models.length">Belum ada permintaan AI di Usaha ini bulan ini.</p>
        <template v-else>
          <p>Termasuk percobaan yang gagal. Token adalah satuan teks yang dihitung penyedia untuk pertanyaan dan jawaban.</p>
          <article v-for="item in settings.usage.models" :key="item.service + ':' + item.model">
            <strong>{{ services[item.service] }} · {{ item.model }}</strong>
            <p>{{ count.format(item.requests) }} permintaan</p>
            <p v-if="item.input_tokens != null && item.output_tokens != null">
              {{ count.format(item.input_tokens) }} token masukan · {{ count.format(item.output_tokens) }} token keluaran
            </p>
            <small v-if="!item.reported">Data token belum tersedia.</small>
            <small v-else-if="item.reported !== item.requests">Data token tersedia untuk {{ item.reported }} dari {{ item.requests }} permintaan.</small>
          </article>
        </template>
      </section>
      <p v-if="error" role="alert" class="alert">{{ error }}</p>
    </div>
  </section>
</template>

<style scoped>
.usage article { padding: 1rem; background: var(--wash); border-radius: .75rem; margin-top: .75rem; font-variant-numeric: tabular-nums; }
.usage article p { margin: .35rem 0 0; }
.usage, form { max-width: 44rem; margin-block-start: 1rem; padding: clamp(1rem, 3vw, 2rem); background: var(--surface); border: 1px solid var(--line); border-radius: 1rem; box-shadow: var(--shadow); overflow-wrap: anywhere; }
fieldset { display: grid; gap: 1rem; min-width: 0; padding: 0; border: 0; margin: 0; }
legend { font-weight: 650; margin-bottom: .75rem; }
.choices { display: flex; flex-wrap: wrap; gap: .6rem; }
.choices label { display: flex; align-items: center; gap: .5rem; min-height: 44px; padding: .5rem .8rem; background: var(--wash); border-radius: .75rem; cursor: pointer; }
.choices label:has(:checked) { background: var(--warm); outline: 2px solid var(--accent); }
.choices input { width: 1.2rem; height: 1.2rem; min-height: 0; accent-color: var(--accent); }
label { display: grid; gap: .4rem; min-width: 0; }
input, select { min-width: 0; width: 100%; }
.btn { white-space: normal; }
</style>
