import { test, expect } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'

test('only the workspace owner can preview and confirm a module restore', async ({ page }) => {
  const ws = randomUUID()
  const owner = randomUUID()
  const artifact = JSON.stringify({ format: 'test', workspace_id: ws, module: 'rental.basic', snapshot: 'test', signature: 'test' })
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
    if (path === base + '/backup') return route.fulfill({ json: { modules: [{ id: 'rental.basic', label: 'Persewaan' }] } })
    if (path === base + '/backup/rental.basic/export') return route.fulfill({ contentType:'application/json', body: artifact })
    if (path === base + '/backup/rental.basic/preview' || path === base + '/backup/rental.basic/restore') {
      expect(request.postData()).toBe(artifact)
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
  await expect(page.getByLabel('Data yang dicadangkan atau dipulihkan')).toHaveValue('rental.basic')
  const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', {name:'Unduh cadangan'}).click()])
  expect(await readFile((await dl.path())!, 'utf-8')).toBe(artifact)
  await page.getByLabel('Berkas cadangan UMNIA').setInputFiles({ name:'qa.json', mimeType:'application/json', buffer:Buffer.from(artifact) })
  await page.getByRole('button', {name:'Periksa isi cadangan'}).click()
  await expect(page.getByText('CONTOH-01')).toBeVisible()
  await expect(page.getByRole('button', {name:'Pulihkan data yang belum ada'})).toHaveCount(0)
  expect(restoreCount).toBe(0)
  conflict = false
  await page.getByRole('button', {name:'Periksa isi cadangan'}).click()
  const restore = page.getByRole('button', {name:'Pulihkan data yang belum ada'})
  await expect(restore).toBeDisabled()
  await page.getByRole('checkbox', {name:/Saya ingin menambahkan/}).check()
  await restore.click()
  await expect(page.getByText(/Pemulihan selesai/)).toBeVisible()
  expect(restoreCount).toBe(1)
})
