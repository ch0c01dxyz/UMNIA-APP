import assert from 'node:assert/strict'
import test from 'node:test'
import { trainingLessons } from '../lib/trainingLessons.ts'

test('each guided lesson has its own topic, visible actions and a completion screen', () => {
  const ids = trainingLessons.map(lesson => lesson.id)
  assert.deepEqual([...new Set(ids)].sort(), ['catalog','catalog-removal','customer','member','rate','rental-approval','rental-draft','rental-handover','rental-payment','rental-penalty','rental-return','stock','stock-out','unit'])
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
  for (const id of ['rental-draft','rental-handover','rental-return','rental-penalty','customer','catalog','rate','unit','stock','stock-out','member']) {
    assert.ok(lesson(id).steps.some(step => step.fields?.some(field => field[2])), id)
  }
})
