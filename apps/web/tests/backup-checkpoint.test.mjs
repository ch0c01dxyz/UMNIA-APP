import assert from 'node:assert/strict'
import { test } from 'node:test'
import { archiveTime, checkpointName } from '../lib/backupCheckpoint.ts'

test('a checkpoint label is bounded and cannot add path or extension segments', () => {
  assert.equal(checkpointName(' ../Koreksi / stok ..'), 'Koreksi-stok')
  assert.equal(checkpointName('....'), '')
  assert.equal(checkpointName('a'.repeat(100)).length, 48)
})

test('the preview reads only a matching archive with a usable creation time', async () => {
  const created_at = '2026-12-20T18:02:00.123456789Z'
  const artifact = (fields = {}) => new Blob([JSON.stringify({
    format: 'umnia.workspace.v1', module: 'all.data', workspace_id: 'business', created_at, ...fields
  })])
  assert.equal(await archiveTime(artifact(), 'business', 'all.data'), created_at)
  for (const fields of [{ created_at: '' }, { module:'core.data' }, { workspace_id:'other' }, { format:'other' }]) {
    await assert.rejects(archiveTime(artifact(fields), 'business', 'all.data'))
  }
})
