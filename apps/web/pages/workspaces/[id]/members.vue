<script setup lang="ts">
// Anggota + undang staf (GET workspace, GET members, POST invites).
// Undangan DIBUAT, bukan dikirim email: kode sekali tampil ke pengundang
// (input password, tersembunyi) dan tautan accept disalin terpisah.
import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

useHead({ title: 'Anggota usaha — UMNIA' })

interface Workspace { id: string, name: string, owner_subject_id: string }
interface MemberRow { subject_id: string, email: string, display_name: string, status: string, role: string, revision: number }
interface InviteCreated { id: string, token: string, email: string, role: string }

const ROLE_LABEL: Record<string, string> = { owner: 'Pemilik', manager: 'Pengelola', cashier: 'Kasir', operations: 'Staf operasional', auditor: 'Pemeriksa' }
const STAFF_ROLES = ['manager', 'operations', 'cashier', 'auditor']
const RIGHTS: Record<string, string> = {
  owner: 'Mengatur fitur dan akses staf, mengelola transaksi, serta memberi persetujuan pembayaran.',
  manager: 'Mengelola data usaha dan sewa, mengundang staf, melihat anggota dan riwayat aktivitas. Konfirmasi pembayaran memerlukan Pemilik.',
  operations: 'Mengelola pelanggan, barang, dan transaksi pada fitur yang aktif. Konfirmasi pembayaran memerlukan Pemilik.',
  cashier: 'Melihat data usaha pada fitur yang aktif. Pencatatan dan perubahan transaksi memerlukan peran operasional.',
  auditor: 'Melihat data usaha, daftar anggota, dan riwayat aktivitas usaha.'
}
const statusLabel = (status: string) => (({ active: 'Aktif', suspended: 'Nonaktif', pending: 'Menunggu' } as Record<string, string>)[status] ?? status)

const route = useRoute()
const session = useNuxtApp().$session ?? null
const wsId = computed(() => String(route.params.id ?? ''))

const checking = ref(true)
const loading = ref(false)
const pageError = ref<string | null>(null)
const noPermission = ref(false)
const workspace = ref<Workspace | null>(null)
const members = ref<MemberRow[]>([])
const myRole = ref<string | null>(null)
const memberHeaders = ['Email', 'Nama pegawai', 'Peran', 'Status']
const memberCells = (row: MemberRow) => [row.email, row.display_name || 'Belum diisi', ROLE_LABEL[row.role] ?? row.role, statusLabel(row.status)]
const pageSize = 50
const pageOffset = ref(0)
const more = ref(false)
const paging = ref(false)
const pagingError = ref('')
let generation = 0
const canInvite = computed(() => myRole.value === 'owner' || myRole.value === 'manager')

const canEdit = computed(() => !!session?.subjectId.value && workspace.value?.owner_subject_id === session.subjectId.value)
const editing = ref<MemberRow | null>(null)
const saving = ref(false)
const editorError = ref('')
const saved = ref('')
const nameInput = ref<HTMLInputElement | null>(null)
let editButton: HTMLButtonElement | null = null
async function editMember(m: MemberRow, event: Event) {
  editing.value = { ...m }
  editButton = event.currentTarget as HTMLButtonElement
  editorError.value = ''
  saved.value = ''
  await nextTick()
  nameInput.value?.focus()
}
async function closeEditor() {
  editing.value = null
  await nextTick()
  editButton?.focus()
}
async function saveMember() {
  const m = editing.value
  if (!m || !session || saving.value || !canEdit.value) return
  const gen = generation
  saving.value = true
  editorError.value = ''
  try {
    await apiFetch(session, `/api/workspaces/${wsId.value}/members/${m.subject_id}/update`, {
      method: 'POST', body: { display_name: m.display_name, role: m.role, status: m.status, revision: m.revision }
    })
    if (generation !== gen) return
    saved.value = `Perubahan untuk ${m.email} disimpan.`
    await loadMembers(pageOffset.value)
    await closeEditor()
  } catch (e) {
    if (generation !== gen) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(session, route.fullPath)
    else {
      editorError.value = e instanceof ApiError ? e.message : 'Data gagal disimpan. Coba lagi.'
      if (e instanceof ApiError && e.status === 409) await loadMembers(pageOffset.value)
    }
  } finally {
    if (generation === gen) saving.value = false
  }
}

const inviteEmail = ref('')
const inviteRole = ref('manager')
const inviteBusy = ref(false)
const inviteError = ref<string | null>(null)
const inviteEmailError = ref<string | null>(null)
const inviteResult = ref<InviteCreated | null>(null)
const copiedLink = ref(false)
const copiedCode = ref(false)
const resultHeading = ref<HTMLElement | null>(null)

onMounted(async () => {
  if (!session?.token.value) {
    navigateTo(loginUrl(route.fullPath))
    return
  }
  checking.value = false
  await load()
})

watch(wsId, () => {
  workspace.value = null
  members.value = []
  editing.value = null
  saved.value = ''
  saving.value = false
  paging.value = false
  pageOffset.value = 0
  myRole.value = null
  inviteBusy.value = false
  inviteEmail.value = ''
  inviteError.value = null
  closeInvite()
  if (session?.token.value) void load()
})
onUnmounted(() => {
  generation++
  inviteResult.value = null
})

async function load() {
  const s = session
  if (!s) return
  const gen = ++generation
  loading.value = true
  pageError.value = null
  noPermission.value = false
  try {
    const ws = await apiFetch<Workspace>(s, `/api/workspaces/${wsId.value}`)
    if (generation !== gen) return
    workspace.value = ws.data
    await loadMembers(0)
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    if (err instanceof ApiError && err.status === 403) {
      noPermission.value = true
      pageError.value = err.message
      return
    }
    if (err instanceof ApiError) pageError.value = err.message
    else pageError.value = 'Terjadi kesalahan. Coba lagi.'
  } finally {
    if (generation === gen) loading.value = false
  }
}

async function loadMembers(offset: number) {
  const s = session
  if (!s || paging.value) return
  const gen = generation
  const token = s.token.value
  const ws = wsId.value
  const current = () => gen === generation && ws === wsId.value && token === s.token.value
  paging.value = true
  pagingError.value = ''
  try {
    const { data } = await apiFetch<{ members: MemberRow[], current_role: string }>(s, `/api/workspaces/${ws}/members?limit=${pageSize}&offset=${offset}`)
    if (!current()) return
    myRole.value = data.current_role
    more.value = data.members.length === pageSize
    if (offset > pageOffset.value && !data.members.length) return
    members.value = data.members
    pageOffset.value = offset
  } catch (e) {
    if (!current()) return
    if (e instanceof ApiError && e.status === 401) redirectToLogin(s, route.fullPath)
    else if (e instanceof ApiError && e.status === 403) { noPermission.value = true; pageError.value = e.message; myRole.value = null; members.value = [] }
    else pagingError.value = e instanceof ApiError ? e.message : 'Daftar anggota belum dapat dimuat.'
  } finally {
    if (current()) paging.value = false
  }
}

async function submitInvite() {
  const s = session
  if (!s || inviteBusy.value) return
  inviteError.value = null
  inviteEmailError.value = null
  if (!inviteEmail.value.trim()) {
    inviteEmailError.value = 'Email wajib diisi.'
    return
  }
  const ws = wsId.value
  const gen = generation
  inviteBusy.value = true
  try {
    const { data } = await apiFetch<InviteCreated>(s, `/api/workspaces/${wsId.value}/invites`, {
      method: 'POST',
      body: { email: inviteEmail.value.trim(), role: inviteRole.value }
    })
    if (generation !== gen || wsId.value !== ws) return
    inviteResult.value = data
    inviteEmail.value = ''
    await nextTick()
    resultHeading.value?.focus()
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      redirectToLogin(s, route.fullPath)
      return
    }
    if (generation !== gen) return
    if (err instanceof ApiError) inviteError.value = err.message
    else inviteError.value = 'Terjadi kesalahan. Coba lagi.'
  } finally {
    if (generation === gen) inviteBusy.value = false
  }
}

async function copyText(text: string, which: 'link' | 'code') {
  try {
    await navigator.clipboard.writeText(text)
    if (which === 'link') {
      copiedLink.value = true
      setTimeout(() => { copiedLink.value = false }, 3000)
    } else {
      copiedCode.value = true
      setTimeout(() => { copiedCode.value = false }, 3000)
    }
  } catch {
    inviteError.value = 'Salin otomatis gagal — pilih teks pada kolom, lalu salin manual.'
  }
}

function acceptLink() {
  return `${window.location.origin}/invites/accept?workspace_id=${wsId.value}`
}

function closeInvite() {
  inviteResult.value = null
  copiedLink.value = false
  copiedCode.value = false
}
</script>

<template>
  <main id="konten" class="page">
    <h1>Anggota usaha</h1>
    <p v-if="checking">Memeriksa sesi masuk…</p>
    <template v-else>
      <p v-if="loading" role="status">Memuat…</p>
      <div v-else-if="noPermission" class="alert" role="alert">
        <h2>Tidak ada izin</h2>
        <p>{{ pageError }}</p>
        <p>
          <NuxtLink :to="`/workspaces/${wsId}/modules`">Lihat fitur usaha</NuxtLink>
        </p>
      </div>
      <div v-else-if="pageError" class="alert" role="alert">
        <h2>Ada masalah</h2>
        <p>{{ pageError }}</p>
        <p><button type="button" class="btn btn-secondary" @click="load">Coba lagi</button></p>
      </div>
      <template v-else-if="workspace">
        <p class="tagline">Usaha: <strong>{{ workspace.name }}</strong></p>
        

        <section class="card" aria-labelledby="members-heading">
          <h2 id="members-heading">Anggota</h2>
          <WorkspaceDataTable directory v-if="members.length" caption="Anggota usaha" :headers="canEdit ? [...memberHeaders, 'Tindakan'] : memberHeaders">
            <template #tools><TableExcelButton :path="`/api/workspaces/${wsId}/members`" filename="anggota" :headers="memberHeaders" :cells="memberCells" collection="members" /></template>
            <tr v-for="m in members" :key="m.subject_id">
              <td data-label="Email">{{ m.email }}</td>
              <td data-label="Nama pegawai" class="record-name">{{ m.display_name || 'Belum diisi' }}</td>
              <td data-label="Peran">{{ ROLE_LABEL[m.role] ?? m.role }}</td>
              <td data-label="Status">{{ statusLabel(m.status) }}</td>
              <td v-if="canEdit" data-label="Tindakan">
                <button v-if="m.subject_id !== workspace.owner_subject_id" class="btn btn-secondary" type="button" :disabled="saving || paging" :aria-label="`Edit pegawai ${m.email}`" @click="editMember(m, $event)">Edit</button>
                <span v-else>Pemilik usaha</span>
              </td>
            </tr>
          </WorkspaceDataTable>
          <p v-if="pagingError" role="alert">{{ pagingError }} <button type="button" class="btn btn-secondary" @click="loadMembers(pageOffset)">Coba lagi</button></p>
          <p v-if="saved" role="status">{{ saved }}</p>
          <form v-if="editing" aria-labelledby="edit-heading" class="card" @submit.prevent="saveMember">
            <h3 id="edit-heading">Edit pegawai</h3>
            <p>{{ editing.email }}</p>
            <div class="field"><label for="staff-name">Nama pegawai di usaha ini</label>
              <input id="staff-name" ref="nameInput" v-model="editing.display_name" maxlength="120" :disabled="saving">
            </div>
            <div class="field"><label for="staff-role">Hak akses</label>
              <select id="staff-role" v-model="editing.role" aria-describedby="staff-rights" :disabled="saving">
                <option v-for="r in STAFF_ROLES" :key="r" :value="r">{{ ROLE_LABEL[r] }}</option>
              </select><p id="staff-rights" class="hint">{{ RIGHTS[editing.role] }}</p>
            </div>
            <div class="field"><label for="staff-status">Status pegawai</label>
              <select id="staff-status" v-model="editing.status" aria-describedby="staff-status-impact" :disabled="saving">
                <option value="active">Aktif</option><option value="suspended">Nonaktif</option>
              </select><p id="staff-status-impact" class="hint">{{ editing.status === 'suspended' ? 'Setelah disimpan, pegawai ini kehilangan akses ke usaha ini. Riwayat transaksi tersimpan dan Pemilik dapat mengaktifkannya lagi.' : 'Pegawai dapat membuka data usaha sesuai hak akses yang dipilih.' }}</p>
            </div>
            <p v-if="editorError" role="alert">{{ editorError }}</p>
            <div class="member-actions">
              <button type="submit" class="btn" :disabled="saving">{{ saving ? 'Menyimpan…' : 'Simpan perubahan' }}</button>
              <button type="button" class="btn btn-secondary" :disabled="saving" @click="closeEditor">Batal</button>
            </div>
          </form>
          <details><summary>Pelajari hak akses tiap peran</summary>
            <dl><template v-for="(description, role) in RIGHTS" :key="role"><dt>{{ ROLE_LABEL[role] }}</dt><dd>{{ description }}</dd></template></dl>
          </details>
          <TablePager :offset="pageOffset" :size="pageSize" :more="more" :busy="paging" @previous="loadMembers(pageOffset - pageSize)" @next="loadMembers(pageOffset + pageSize)" />
        </section>

        <section v-if="canInvite" class="card" aria-labelledby="invite-heading">
          <h2 id="invite-heading">Undang staf</h2>
          <p class="small muted">
            Undangan hanya dibuat di sini — tidak ada email yang dikirim.
            Kirim tautan dan kode di bawah secara manual kepada staf.
          </p>
          <div v-if="inviteError" class="alert" role="alert">
            <p>{{ inviteError }}</p>
          </div>
          <form @submit.prevent="submitInvite" novalidate>
            <div class="field">
              <label for="invite-email">Email staf</label>
              <input
                id="invite-email"
                v-model="inviteEmail"
                type="email"
                autocomplete="email"
                :aria-invalid="inviteEmailError !== null"
                :aria-describedby="inviteEmailError ? 'invite-email-error' : undefined"
              >
              <p v-if="inviteEmailError" id="invite-email-error" class="field-error">{{ inviteEmailError }}</p>
            </div>
            <div class="field">
              <label for="invite-role">Peran</label>
              <select id="invite-role" v-model="inviteRole">
                <option v-for="r in STAFF_ROLES" :key="r" :value="r">{{ ROLE_LABEL[r] }}</option>
              </select>
              <p class="hint">{{ RIGHTS[inviteRole] }}</p>
            </div>
            <button type="submit" class="btn" :disabled="inviteBusy">
              {{ inviteBusy ? 'Memproses…' : 'Buat undangan' }}
            </button>
          </form>

          <div v-if="inviteResult" class="card" aria-labelledby="invite-result-heading">
            <h3 id="invite-result-heading" ref="resultHeading" tabindex="-1">Undangan dibuat</h3>
            <p>
              Undangan untuk <strong>{{ inviteResult.email }}</strong> sebagai
              {{ ROLE_LABEL[inviteResult.role] ?? inviteResult.role }} sudah dibuat.
              Kode di bawah hanya tampil sekali di sini.
            </p>
            <div class="field">
              <label for="invite-code">Kode undangan (tersembunyi)</label>
              <input id="invite-code" type="password" readonly :value="inviteResult.token" autocomplete="off">
            </div>
            <p class="member-actions">
              <button type="button" class="btn btn-secondary" @click="copyText(acceptLink(), 'link')">
                {{ copiedLink ? 'Tautan disalin' : 'Salin tautan' }}
              </button>
              <button type="button" class="btn btn-secondary" @click="copyText(inviteResult.token, 'code')">
                {{ copiedCode ? 'Kode disalin' : 'Salin kode' }}
              </button>
              <button type="button" class="btn btn-secondary" @click="closeInvite">Tutup</button>
            </p>
            <p class="small muted">
              Tautan membuka halaman untuk menerima undangan.
              Kode disalin terpisah. Menutup kartu ini menghapus kode dari layar.
            </p>
          </div>
        </section>
      </template>
    </template>
  </main>
</template>

<style scoped>
.member-actions { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
.member-actions .btn { margin: 0; }
</style>
