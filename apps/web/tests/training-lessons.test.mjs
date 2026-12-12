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
