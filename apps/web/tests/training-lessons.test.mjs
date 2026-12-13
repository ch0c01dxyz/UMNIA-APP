import assert from 'node:assert/strict'
import test from 'node:test'
import { trainingLessons } from '../lib/trainingLessons.ts'

test('each guided lesson has its own topic, visible actions and a completion screen', () => {
  const ids = trainingLessons.map(lesson => lesson.id)
  assert.deepEqual([...new Set(ids)].sort(), ['catalog','catalog-removal','customer','member','member-access','member-deactivate','rate','rental-approval','rental-draft','rental-handover','rental-payment','rental-penalty','rental-return','stock','stock-out','unit'])
  assert.equal(new Set(ids).size, ids.length)
  for (const lesson of trainingLessons) {
    assert.ok(lesson.steps.length >= 3)
    assert.equal(lesson.steps.at(-1).action, 'Selesaikan latihan')
    assert.ok(lesson.steps.every(step => step.title && step.hint && step.action))
  }
})

test('entry guidance tells the learner how to supply values, while approval only reviews them', () => {
  const lesson = id => trainingLessons.find(item => item.id === id)
  const payment = lesson('rental-payment').steps.find(step => step.fields)
  assert.deepEqual(payment.fields.map(field => field[2].split(' ')[0]), ['Ketik','Pilih','Pilih'])
  assert.ok(lesson('rental-approval').steps.every(step => !step.fields || step.fields.every(field => !field[2])))
  for (const id of ['rental-draft','rental-handover','rental-return','rental-penalty','customer','catalog','rate','unit','stock','stock-out','member','member-access','member-deactivate']) {
    assert.ok(lesson(id).steps.some(step => step.fields?.some(field => field[2])), id)
  }
})

test('every guided topic opens a workspace menu and has Indonesian audio for every screen', async () => {
  const { guidedLessons } = await import('../lib/guidedLessons.ts')
  const { statSync } = await import('node:fs')
  const topics = [
    ...guidedLessons.map(lesson => {
      assert.equal(lesson.steps[0].action, 'Menu navigasi')
      assert.ok(lesson.steps[1].menu.includes(lesson.location[1]))
      if (lesson.id === 'rental-payment' || lesson.id === 'rental-approval') {
        assert.deepEqual(lesson.location.slice(1), ['Draf sewa', 'Riwayat draf', 'Pembayaran'])
      }
      assert.ok(lesson.steps.every(step => step.path.length && step.path.every(Boolean)))
      if (lesson.id === 'rental-approval') {
        assert.deepEqual(lesson.steps.find(step => step.title === 'Usulan pembayaran').path,
          ['Draf sewa', 'Riwayat draf', 'Pembayaran', 'Usulan pembayaran menunggu persetujuan'])
      }
      return [lesson.id, lesson.steps.length]
    }),
    ...['rental.basic', 'finance.basic', 'inventory.basic'].map(id => [id, 3])
  ]
  for (const [id, length] of topics) {
    for (let step = 0; step < length; step++) {
      const file = new URL('../public/training-audio/' + id + '/' + step + '.mp3', import.meta.url)
      assert.ok(statSync(file).size > 0, file.pathname)
    }
  }
})

test('staff lessons teach the workspace controls used to change roles and suspend or restore access', () => {
  const statusSteps = trainingLessons.find(item => item.id === 'member-deactivate').steps
  assert.deepEqual(statusSteps.filter(step => step.action === 'Simpan perubahan').map(step => step.fields.find(([label]) => label === 'Status pegawai')[1]), ['Nonaktif', 'Aktif'])
  const roleStep = trainingLessons.find(item => item.id === 'member-access').steps.find(step => step.action === 'Simpan perubahan')
  assert.deepEqual(roleStep.fields[0].slice(0, 2), ['Hak akses', 'Staf operasional'])
})
