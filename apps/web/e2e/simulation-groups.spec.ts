import { expect, test } from '@playwright/test'

test('simulation topics follow active modules and workspace permissions', async ({ page }) => {
  const ws = '41b39534-f5d7-4b27-aebd-6189ae3fd87d'
  const path = '/workspaces/' + ws + '/simulation'
  let modules = ['rental.basic', 'inventory.basic', 'finance.basic']
  let owner = true
  let invite = true
  let manage = true
  await page.route('**/api/**', route => {
    const url = new URL(route.request().url())
    const body = url.pathname.endsWith('/auth/login') ? { token: 'fixture', subject_id: ws }
      : url.pathname.endsWith('/ai-sandbox') ? { workspace_id: ws, workspace_name: 'Usaha latihan', owner,
        configured: false, can_manage_data: manage, can_invite_members: invite, simulation_modules: modules }
      : {}
    return route.fulfill({ json: body })
  })
  await page.goto(path)
  await page.locator('#login-email').fill('simulation@example.invalid')
  await page.locator('input[type=password]').fill('simulation-fixture')
  await page.locator('button[type=submit]').click()
  const group = page.getByLabel('Kelompok simulasi')
  const topic = page.getByLabel('Materi tur')
  const options = () => topic.locator('option').evaluateAll(items => items.map(item => (item as HTMLOptionElement).value))
  const refresh = async () => {
    const response = page.waitForResponse(r => r.url().endsWith('/ai-sandbox'))
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await response
  }
  await expect(group).toHaveValue('rental.basic')
  expect(await options()).toEqual(expect.arrayContaining(['catalog','rate','unit','rental-return','rental-payment','rental-approval']))
  expect(await options()).not.toContain('stock')
  expect(await options()).toEqual(expect.arrayContaining(['customer-contact','rental-loss','rental-loss-approval','rental-exchange','rental-deposit','rental-invoice','rental-collection']))
  await topic.selectOption('rental-invoice')
  await page.getByRole('button', { name: 'Mulai tur otomatis' }).click()
  await page.getByRole('button', { name: 'Jeda', exact: true }).click()
  const frame = page.frameLocator('iframe')
  for (const action of ['Menu navigasi', 'Draf sewa', 'Pembayaran', 'Lihat invoice dan kuitansi', 'Pengingat pembayaran']) {
    await expect(frame.locator('#next')).toHaveText(action)
    await frame.locator('#next').click()
  }
  await expect(frame.locator('#trail li')).toHaveText(['Draf sewa', 'Riwayat draf', 'Pembayaran', 'Dokumen sewa', 'Pengingat pembayaran'])
  await expect(frame.locator('#next')).toHaveText('Salin pengingat')
  await page.getByRole('button', { name: 'Akhiri simulasi' }).click()
  await group.selectOption('finance.basic')
  expect(await options()).toEqual(['overview','finance-overdue','finance-deposits'])
  modules = ['finance.basic']
  await refresh()
  await expect(topic.locator('option')).toHaveCount(2)
  expect(await options()).toEqual(['overview','finance-deposits'])
  modules = ['rental.basic', 'inventory.basic', 'finance.basic']
  await refresh()
  await expect(topic.locator('option')).toHaveCount(3)
  await group.selectOption('inventory.basic')
  expect(await options()).toEqual(['overview','stock','stock-out'])
  await group.selectOption('core')
  expect(await options()).toEqual(expect.arrayContaining(['member','member-access','member-deactivate']))
  await topic.selectOption('member-access')
  await page.getByRole('button', { name: 'Mulai tur otomatis' }).click()
  await expect(page.locator('iframe')).toBeVisible()
  owner = false
  await refresh()
  await expect(page.locator('iframe')).toHaveCount(0)
  expect(await options()).toEqual(['member'])
  await group.selectOption('rental.basic')
  expect(await options()).not.toContain('rental-loss-approval')
  expect(await options()).not.toContain('rental-exchange')
  expect(await options()).toEqual(expect.arrayContaining(['rental-loss','rental-collection']))
  await group.selectOption('finance.basic')
  expect(await options()).toEqual(['overview','finance-overdue'])
  await topic.selectOption('finance-overdue')
  await page.getByRole('button', { name: 'Mulai tur otomatis' }).click()
  await expect(page.locator('iframe')).toBeVisible()
  manage = false
  await refresh()
  await expect(page.locator('iframe')).toHaveCount(0)
  await expect(topic).toHaveCount(0)
  manage = true
  await refresh()
  await expect(topic).toBeVisible()
  await group.selectOption('rental.basic')
  await topic.selectOption('rental-payment')
  modules = ['rental.basic']
  await refresh()
  await expect(topic).toHaveValue('overview')
  for (const id of ['rental-payment','rental-collection','rental-deposit','rental-invoice']) {
    expect(await options()).not.toContain(id)
  }
  await topic.selectOption('rate')
  await page.getByRole('button', { name: 'Mulai tur otomatis' }).click()
  await expect(page.locator('iframe')).toBeVisible()
  modules = []
  await refresh()
  await expect(group).toHaveValue('core')
  await expect(page.locator('iframe')).toHaveCount(0)
  expect(await options()).toEqual(['member'])
  invite = false
  await refresh()
  await expect(page.getByRole('heading', { name: 'Belum ada modul aktif untuk dicoba' })).toBeVisible()
})

test('Business guides are searchable and isolated from the Admin API', async ({ page }) => {
  await page.goto('/panduan')
  await expect(page.getByRole('heading', { name: 'Panduan & API' })).toBeVisible()
  await expect(page.locator('#business-menu a[href="/panduan"]')).toHaveCount(1)
  await page.getByLabel('Modul atau bagian').selectOption({ label: 'Keuangan' })
  await expect(page.getByText(/Cocokkan pelanggan, tagihan/)).toBeVisible()
  await page.getByRole('button', { name: 'Referensi API' }).click()
  await expect(page.getByText('POST /api/workspaces/{id}/rental/contracts/{draft_id}/payment-proposals', { exact: true }).first()).toBeVisible()
  await expect(page.getByText('POST /api/workspaces/{id}/finance/expenses', { exact: true }).first()).toBeVisible()
  await page.getByRole('searchbox').fill('tidak-ada-topik')
  await page.getByRole('button', { name: 'Tampilkan semua topik' }).click()
  await expect(page.locator('.topic')).toHaveCount(13)
  await expect(page.locator('main')).not.toContainText('/auth/console/')
  await page.getByRole('searchbox').fill('inventory/movements')
  await expect(page.locator('.topic')).toHaveCount(1)
  await expect(page.getByText('GET /api/workspaces/{id}/inventory/movements', { exact: true })).toBeVisible()
})
