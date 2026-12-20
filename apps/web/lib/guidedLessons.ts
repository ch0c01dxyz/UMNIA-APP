import { trainingLessons, type TrainingStep } from './trainingLessons.ts'
import { destinations } from './workspaceNavigation.ts'

const workspaceMenu = destinations.map(([, label]) => label)
const draftActions = ['Lihat harga', 'Serah terima', 'Pembayaran']

// Use labels from the destination screen where a training step describes an action or outcome.
const screenSections: Record<string, string> = {
  'Daftar draf': 'Riwayat draf',
  'Pilih unit': '', 'Hold aktif': '', 'Unit diserahkan': '', 'Pengembalian tercatat': '',
  'Pengembalian rusak': 'Denda kerusakan', 'Periksa denda': 'Denda kerusakan', 'Rincian tagihan contoh': 'Denda kerusakan',
  'Usulan pembayaran': 'Usulkan pembayaran',
  'Usulan menunggu persetujuan': 'Usulan pembayaran menunggu persetujuan',
  'Pembayaran tercatat': 'Pembayaran yang sudah dicatat',
  'Jika jumlah fisik berkurang': 'Daftar barang',
  'Saldo stok dan riwayat mutasi': 'Riwayat mutasi',
  'Pilih pegawai': 'Anggota', 'Periksa hak akses': 'Anggota', 'Pegawai nonaktif': 'Anggota',
  'Nonaktifkan pegawai': 'Edit pegawai', 'Aktifkan kembali pegawai': 'Edit pegawai', 'Periksa status pegawai': 'Anggota',
  'Kode undangan': 'Undangan dibuat', 'Penerimaan undangan': 'Anggota'
}

export const guidedLessons = trainingLessons.map(lesson => {
  const [entry, ...rest] = lesson.steps
  const fromDraft = draftActions.includes(entry.action)
  const menu = fromDraft ? 'Draf sewa' : entry.action
  const location = ['Menu navigasi', menu]
  const steps = [
    { path: ['Menu navigasi'], title: 'Temukan menu usaha', hint: 'Mulailah dari usaha Anda. Di komputer, lihat menu di sebelah kiri. Jika hanya ikon yang terlihat, atau Anda memakai ponsel, tekan tombol bergambar tiga garis di kiri atas untuk melihat nama menu.', action: 'Menu navigasi' },
    { path: ['Menu navigasi', menu], title: 'Menu navigasi', hint: 'Pilih ' + menu + ' pada daftar menu usaha.', action: menu, menu: workspaceMenu }
  ]
  if (fromDraft) {
    location.push('Riwayat draf', entry.action)
    steps.push({ path: [menu, 'Riwayat draf'], title: 'Riwayat draf', hint: 'Temukan baris sewa Sanggar Mentari untuk Kamera saku. Di baris itu pilih ' + entry.action + '. ' + entry.hint, action: entry.action, menu: draftActions })
  } else {
    steps[1]!.hint += ' ' + entry.hint
  }
  const screens = rest.map((screen: TrainingStep) => {
    const path = fromDraft ? [menu, 'Riwayat draf', entry.action] : [menu]
    if (lesson.id === 'rental-draft' && ['Penawaran harga', 'Konfirmasi pencatatan harga', 'Harga tercatat'].includes(screen.title)) {
      path.push('Riwayat draf', 'Lihat harga')
    }
    if (lesson.id === 'finance-deposits' && screen.title !== 'Keuangan Sederhana') {
      path.push('Keuangan Sederhana', 'Laba rugi & pengeluaran')
    }
    if (screen.section) path.push(screen.section)
    const section = lesson.id === 'rental-approval' && screen.title === 'Usulan pembayaran'
      ? 'Usulan pembayaran menunggu persetujuan' : screenSections[screen.title] ?? screen.title
    if (section && section !== path[path.length - 1]) path.push(section)
    return { ...screen, path }
  })
  return { ...lesson, location, steps: [...steps, ...screens] }
})
