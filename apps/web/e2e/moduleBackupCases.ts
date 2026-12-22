import { test, expect } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'

test('only the workspace owner can preview and confirm a module restore', async ({ page }) => {
  const ws = randomUUID()
  const owner = randomUUID()
  const archive = (module: string) => JSON.stringify({ format: 'umnia.workspace.v1', workspace_id: ws, module,
    created_at: '2026-12-20T18:02:00Z', snapshot: 'test', signature: 'test' })
  const artifact = archive('rental.basic')
  const checkpoint = archive('all.data')
  let subject = randomUUID()
  let conflict = true
  let restoreCount = 0
  await page.route('**/api/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const base = '/api/workspaces/' + ws
    if (path === '/api/auth/login') return route.fulfill({ json: { token: 'sample', subject_id: subject } })
    if (path === base) return route.fulfill({ json: { id: ws, name: 'Workspace QA', owner_subject_id: owner } })
    if (path === base + '/modules') return route.fulfill({ json: { modules: [] } })
    if (path === base + '/backup') return route.fulfill({ json: { modules: [{ id: 'rental.basic', label: 'Persewaan' }, { id:'all.data', label:'Semua data usaha' }] } })
    if (path === base + '/backup/all.data/export') {
      expect(request.postData()).toBe('{}')
      return route.fulfill({ contentType: 'application/json', body: checkpoint })
    }
    if (path === base + '/backup/rental.basic/export') return route.fulfill({ contentType:'application/json', body: artifact })
    if (path === base + '/backup/all.data/preview' || path === base + '/backup/all.data/restore' ||
        path === base + '/backup/rental.basic/preview' || path === base + '/backup/rental.basic/restore') {
      expect(request.postData()).toBe(path.includes('/all.data/') ? checkpoint : artifact)
      if (path.endsWith('/restore')) { expect(route.request().headers()['x-restore-plan']).toBe('qa-plan'); restoreCount++ }
      const counts = { missing: 1, unchanged: 2, conflicts: conflict ? 1 : 0 }
      return route.fulfill({ json: { ...counts, plan: 'qa-plan', can_restore: !conflict, details: [{table:'rental_contracts', ...counts}],
        records: [{table:'rental_contracts', key:'CONTOH-01', status:conflict ? 'conflict' : 'missing', reason:''}] } })
    }
    return route.fulfill({ status: 404, json: { error: 'Rute tidak ditemukan' } })
  })
  const login = async () => {
    await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/modules'))
    await page.getByLabel('Email', {exact:true}).fill('backup@example.test')
    await page.getByLabel('Kata sandi', {exact:true}).fill('dummy-password')
    await page.locator('form button[type="submit"]').click()
    await expect(page.getByRole('heading', {name:'Ruang percobaan'})).toBeVisible()
  }
  await login()
  const toggle = page.getByText('Cadangkan atau pulihkan data', {exact:true})
  await expect(toggle).toHaveCount(0)
  subject = owner
  await login()
  await toggle.click()
  const scopes = page.getByLabel('Data yang dicadangkan atau dipulihkan')
  await expect(scopes).toHaveValue('all.data')
  await expect(page.getByText(/Ukuran berkas maksimal 21 MiB/)).toBeVisible()
  const file = page.getByLabel('Berkas cadangan UMNIA')
  const large = { name:'large.json', mimeType:'application/json', buffer:Buffer.alloc(8 * 1024 * 1024 + 1) }
  await file.setInputFiles(large)
  await expect(page.getByRole('button', {name:'Periksa isi cadangan'})).toBeEnabled()
  await scopes.selectOption('rental.basic')
  await file.setInputFiles(large)
  await expect(page.getByText(/Pilih berkas cadangan.*maksimal 8 MiB/)).toBeVisible()
  await expect(page.getByRole('button', {name:'Periksa isi cadangan'})).toBeDisabled()
  await scopes.selectOption('all.data')
  const save = page.getByRole('button', { name: 'Unduh Titik Aman' })
  await expect(save).toBeDisabled()
  await page.getByLabel('Nama Titik Aman').fill('Sebelum koreksi stok')
  const [snapshot] = await Promise.all([page.waitForEvent('download'), save.click()])
  expect(snapshot.suggestedFilename()).toContain('-titik-aman-Sebelum-koreksi-stok.json')
  const bytes = await readFile((await snapshot.path())!)
  expect(bytes.toString()).toBe(checkpoint)
  await page.getByLabel('Berkas cadangan UMNIA').setInputFiles({ name:'renamed.json', mimeType:'application/json', buffer:bytes })
  await page.getByRole('button', {name:'Periksa isi cadangan'}).click()
  await expect(page.getByText(/Dibuat pada 21 Desember 2026, pukul 01.02 WIB/)).toContainText('Semua data usaha')
  await expect(page.getByRole('button', { name: 'Pulihkan data yang belum ada' })).toHaveCount(0)
  expect(restoreCount).toBe(0)
  conflict = false
  await page.getByRole('button', { name: 'Periksa isi cadangan' }).click()
  const restore = page.getByRole('button', { name: 'Pulihkan data yang belum ada' })
  await expect(restore).toBeDisabled()
  await page.getByRole('checkbox', {name:/Saya ingin menambahkan/}).check()
  await restore.click()
  await expect(page.getByText(/Pemulihan selesai/)).toBeVisible()
  expect(restoreCount).toBe(1)
  conflict = true
  await scopes.selectOption('rental.basic')
  await expect(save).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Hasil pemeriksaan' })).toHaveCount(0)
  const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', {name:'Unduh cadangan'}).click()])
  expect(await readFile((await dl.path())!, 'utf-8')).toBe(artifact)
  await page.getByLabel('Berkas cadangan UMNIA').setInputFiles({ name:'qa.json', mimeType:'application/json', buffer:Buffer.from(artifact) })
  await page.getByRole('button', {name:'Periksa isi cadangan'}).click()
  await expect(page.getByText('CONTOH-01')).toBeVisible()
  await expect(page.getByRole('button', {name:'Pulihkan data yang belum ada'})).toHaveCount(0)
  expect(restoreCount).toBe(1)
  conflict = false
  await page.getByRole('button', {name:'Periksa isi cadangan'}).click()
  await expect(restore).toBeDisabled()
  await page.getByRole('checkbox', {name:/Saya ingin menambahkan/}).check()
  await restore.click()
  await expect(page.getByText(/Pemulihan selesai/)).toBeVisible()
  expect(restoreCount).toBe(2)
})
