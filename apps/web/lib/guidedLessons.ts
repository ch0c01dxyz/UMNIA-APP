import { trainingLessons } from './trainingLessons.ts'
import { destinations } from './workspaceNavigation.ts'

const workspaceMenu = destinations.map(([, label]) => label)
const draftActions = ['Lihat harga', 'Serah terima', 'Pembayaran']

export const guidedLessons = trainingLessons.map(lesson => {
  const [entry, ...rest] = lesson.steps
  const fromDraft = draftActions.includes(entry.action)
  const menu = fromDraft ? 'Draf sewa' : entry.action
  const location = ['Menu navigasi', menu]
  const steps = [
    { title: 'Temukan menu usaha', hint: 'Mulailah dari workspace usaha Anda. Di komputer, lihat menu di sebelah kiri. Jika hanya ikon yang terlihat, atau Anda memakai ponsel, tekan tombol bergambar tiga garis di kiri atas untuk melihat nama menu.', action: 'Menu navigasi' },
    { title: 'Menu navigasi', hint: 'Pilih ' + menu + ' pada daftar menu workspace.', action: menu, menu: workspaceMenu }
  ]
  if (fromDraft) {
    location.push('Draf pelanggan', entry.action)
    steps.push({ title: 'Daftar draf sewa', hint: 'Temukan baris sewa Sanggar Mentari untuk Kamera saku. Di baris itu pilih ' + entry.action + '. ' + entry.hint, action: entry.action, menu: draftActions })
  } else {
    steps[1]!.hint += ' ' + entry.hint
  }
  return { ...lesson, location, steps: [...steps, ...rest] }
})
