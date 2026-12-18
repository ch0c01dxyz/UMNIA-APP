<script setup lang="ts">
import { apiFetch } from '~/lib/api'
import { formatRateAmount } from '~/lib/billingPeriod'

const props = defineProps<{ workspace: string, draft: string }>()
const session = useNuxtApp().$session
const path = `/api/workspaces/${props.workspace}/rental/contracts/${props.draft}/loss-assessment`
type Loss = {
  status: 'none' | 'pending' | 'rejected' | 'approved' | 'found'
  proposal_id: string, amount_minor: number, reason: string, can_decide: boolean, can_propose: boolean
}
const state = ref<Loss>()
const amount = ref('')
const reason = ref('')
const busy = ref(false)
const problem = ref('')
const valid = computed(() => /^[1-9][0-9]{0,9}$/.test(amount.value) && Number(amount.value) <= 2147483647 && !!reason.value.trim())
async function request(body?: object) {
  if (!session || busy.value) return
  busy.value = true
  problem.value = ''
  try {
    state.value = (await apiFetch<Loss>(session, path, body ? { method: 'POST', body } : {})).data
    if (body) amount.value = reason.value = ''
  } catch {
    state.value = undefined
    problem.value = 'Biaya kehilangan belum dapat dipastikan. Muat ulang untuk melihat status terbaru.'
  } finally { busy.value = false }
}
onMounted(() => request())
</script>

<template>
  <section class="card" aria-label="Biaya kehilangan" :aria-busy="busy">
    <h3>Biaya kehilangan</h3>
    <p v-if="problem" role="alert">{{ problem }}</p>
    <template v-if="state">
      <p v-if="state.status === 'found'" role="status">Barang ditemukan. Tidak ada lagi tagihan kehilangan.</p>
      <template v-else>
        <p v-if="state.proposal_id" class="break-words"><strong>{{ formatRateAmount(String(state.amount_minor), 'IDR') }}</strong> · {{ state.reason }}</p>
        <p v-if="state.status === 'approved'" role="status">Pemilik menyetujui biaya ini. Tagihan sewa sudah diperbarui.</p>
        <template v-else-if="state.status === 'pending'">
          <p role="status">Menunggu persetujuan Pemilik. Tagihan pelanggan belum berubah.</p>
          <div v-if="state.can_decide" class="flex flex-wrap gap-2">
            <button v-for="approve in [true, false]" :key="String(approve)" type="button" :disabled="busy" :class="approve ? 'btn' : 'btn btn-secondary'" @click="request({ proposal_id: state.proposal_id, approved: approve })">{{ approve ? 'Setujui dan tagihkan' : 'Tolak usulan' }}</button>
          </div>
          <p v-else>Keputusan memerlukan akses Pemilik serta fitur Persewaan dan Keuangan aktif.</p>
        </template>
        <template v-else>
          <p v-if="state.status === 'rejected'" role="status">Usulan ditolak. Periksa kembali nominal dan alasannya.</p>
          <form v-if="state.can_propose" class="grid gap-3" @submit.prevent="valid && request({ amount_minor: Number(amount), reason: reason.trim() })">
            <p>Ajukan biaya untuk seluruh barang yang hilang pada sewa ini. Biaya baru ditagihkan setelah Pemilik menyetujuinya.</p>
            <div class="field">
              <label for="loss-amount">Biaya kehilangan (Rp)</label>
              <input id="loss-amount" v-model="amount" inputmode="numeric" maxlength="10" required :disabled="busy" placeholder="Contoh 50000">
              <small>Ketik tanpa titik. Maksimal Rp2.147.483.647,00.</small>
            </div>
            <div class="field">
              <label for="loss-reason">Alasan dan barang yang hilang</label>
              <textarea id="loss-reason" v-model="reason" rows="3" maxlength="500" required :disabled="busy" />
            </div>
            <button class="btn" :disabled="busy || !valid">Ajukan biaya kehilangan</button>
          </form>
          <p v-else>Belum ada biaya yang ditagihkan.</p>
        </template>
      </template>
    </template>
    <button type="button" class="btn btn-secondary mt-3" :disabled="busy" @click="request()">Muat ulang biaya kehilangan</button>
  </section>
</template>
