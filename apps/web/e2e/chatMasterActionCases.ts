import { expect, test } from '@playwright/test'
import { randomUUID } from 'node:crypto'

test('chat master proposals require confirmation and preserve safe retry behavior', async ({ page }) => {
  const ws = randomUUID()
  const item = randomUUID()
  const source = 'Katalog barang'
  const savedBodies: Array<Record<string,string>> = []
  const keys: string[] = []
  const proposals = [
    { kind: 'customer', fields: { name: 'Pelanggan contoh' } },
    { kind: 'item', fields: { name: 'Tripod', sku: 'TRI', unit: 'unit' } },
    { kind: 'price', fields: { item: 'TRI', period: 'day', amount: '10000' } }
  ]
  let turn = 0
  await page.route('**/api/**', route => {
    const request = route.request()
    const u = new URL(request.url())
    const path = u.pathname, base = '/api/workspaces/' + ws
    if (path === '/api/auth/login') return route.fulfill({ json: { token: 'qa-session', subject_id: 'staff' } })
    if (path === base) return route.fulfill({ json: { id: ws, name: 'Usaha pelatihan' } })
    if (path === base + '/ai-chat') {
      if (request.method() === 'GET') return route.fulfill({ json: { configured: true, can_manage_data: true, sources: [source] } })
      return route.fulfill({ json: { answer: 'Periksa usulan.', sources: [source], proposal: proposals[turn++] } })
    }
    if (request.method() === 'GET' && path === base + '/catalog/items') {
      const items = u.searchParams.get('offset') === '50'
        ? [{ id: item, workspace_id: ws, name: 'Tripod', sku: 'TRI', status: 'active' }]
        : Array.from({ length: 50 }, (_, i) => ({ id: randomUUID(), workspace_id: ws, name: 'Barang ' + i, sku: String(i), status: 'active' }))
      return route.fulfill({ json: { items } })
    }
    if (request.method() === 'POST' && (path === base + '/customers' || path.startsWith(base + '/catalog/items'))) {
      const body = request.postDataJSON()
      savedBodies.push(body)
      if (path === base + '/customers') return route.abort('failed')
      if (path.endsWith('/prices')) {
        const key = request.headers()['idempotency-key']
        keys.push(key)
        if (keys.length === 1) return route.abort('failed')
        return route.fulfill({ status: 200, json: { ...body, id: randomUUID(), workspace_id: ws, catalog_item_id: item, client_request_id: key } })
      }
      return route.fulfill({ status: 201, json: { ...body, id: item, workspace_id: ws } })
    }
    return route.fulfill({ status: 404, json: { error: 'Tidak ditemukan.' } })
  })
  await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/ai-sandbox'))
  await page.getByLabel('Email', { exact: true }).fill('master@example.test')
  await page.getByLabel('Kata sandi', { exact: true }).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  const chat = page.getByRole('region', { name: 'Percakapan usaha' })
  async function ask(question: string) {
    await chat.getByLabel('Pertanyaan Anda').fill(question)
    await chat.getByRole('button', { name: 'Kirim pertanyaan' }).click()
  }
  await ask('Tambahkan pelanggan')
  await expect(chat.getByLabel('Nama pelanggan')).toHaveValue('Pelanggan contoh')
  expect(savedBodies).toHaveLength(0)
  await chat.getByRole('button', { name: 'Simpan pelanggan' }).click()
  await expect(chat.getByRole('link', { name: 'Periksa daftar pelanggan' })).toBeVisible()
  await expect(chat.getByRole('button', { name: 'Simpan pelanggan' })).toHaveCount(0)
  await ask('Tambahkan barang')
  await chat.getByLabel('Nama barang').fill('Tripod besar')
  await chat.getByRole('button', { name: 'Simpan barang' }).click()
  await expect(chat.getByText('Barang berhasil disimpan.')).toBeVisible()
  expect(savedBodies[1]).toEqual({ name: 'Tripod besar', sku: 'TRI', unit: 'unit' })
  await ask('Tambahkan tarif')
  await chat.getByRole('button', { name: 'Berikutnya' }).click()
  await expect(chat.getByLabel('Barang yang akan diberi tarif')).toHaveValue(item)
  await chat.getByLabel('Tarif per periode').fill('20.000,00')
  await chat.getByRole('button', { name: 'Simpan tarif' }).click()
  await chat.getByRole('button', { name: 'Kirim ulang tarif yang sama' }).click()
  await expect(chat.getByText('Tarif berhasil disimpan.')).toBeVisible()
  expect(keys).toHaveLength(2)
  expect(keys[0]).toMatch(/^[0-9a-f-]{36}$/)
  expect(keys[1]).toBe(keys[0])
  expect(savedBodies[2]).toEqual({ amount_minor: '20000', billing_period: 'day', currency: 'IDR' })
  expect(savedBodies[3]).toEqual(savedBodies[2])
})

test('AI settings require permission and clear credentials when switching services', async ({ page }) => {
  const ws = randomUUID()
  const base = '/api/workspaces/' + ws
  const writes: Record<string,string>[] = []
  let allowed = true
  let settings = { mode: 'managed', provider: '', model: '', byok_available: true }
  await page.route('**/api/**', route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/auth/login') return route.fulfill({ json: { token: 'qa-session', subject_id: 'manager' } })
    if (path === base) return route.fulfill({ json: { id: ws, name: 'Usaha uji' } })
    if (path === base + '/ai-chat') return route.fulfill({ json: { configured: true, sources: [] } })
    if (path === base + '/ai-sandbox') return route.fulfill({ json: {
      configured: true, owner: false, can_manage_ai: allowed, cases: [{ id: 'demo', title: 'Latihan uji' }]
    } })
    if (path === base + '/ai-settings') {
      if (request.method() === 'PUT') {
        const body = request.postDataJSON()
        writes.push(body)
        settings = { mode: body.mode, provider: body.provider || '', model: body.model || '', byok_available: true }
      }
      return route.fulfill({ json: { ...settings, usage: { start: '2026-12-01', models: [
        { service: 'managed', model: 'model-utama', requests: 3, reported: 2, input_tokens: 1250, output_tokens: 300 },
        { service: 'deepseek', model: 'model-pribadi', requests: 1, reported: 0, input_tokens: null, output_tokens: null }
      ] } } })
    }
    return route.fulfill({ status: 404, json: {} })
  })
  await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/ai-sandbox'))
  await page.getByLabel('Email', { exact: true }).fill('qa@example.test')
  await page.getByLabel('Kata sandi', { exact: true }).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  const panel = page.getByRole('button', { name: 'Pengaturan AI', exact: true })
  await panel.click()
  const usage = page.getByRole('region', { name: /Pemakaian AI · Desember 2026/ })
  await expect(usage).toContainText('AI UMNIA · model-utama')
  await expect(usage).toContainText('1.250 token masukan · 300 token keluaran')
  await expect(usage).toContainText('Data token tersedia untuk 2 dari 3 permintaan.')
  await expect(usage).toContainText('Kunci sendiri (DeepSeek) · model-pribadi')
  await expect(usage.locator('article').last()).not.toContainText('token masukan')
  await page.getByRole('radio', { name: /Kunci sendiri/ }).check()
  await page.getByLabel('Penyedia AI').selectOption('deepseek')
  await page.getByLabel('ID model').fill('example-model')
  const input = page.getByLabel('Kunci API', { exact: true })
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(input).toBeVisible()
    expect(await page.locator('.ai-settings').evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
  }
  await input.fill('qa-only-fake-key-1234')
  await page.getByRole('button', { name: 'Simpan pengaturan AI' }).click()
  await expect(page.getByText('Pengaturan AI tersimpan untuk Usaha ini.')).toBeVisible()
  expect(writes).toEqual([{ mode: 'byok', provider: 'deepseek', model: 'example-model', api_key: 'qa-only-fake-key-1234' }])
  await panel.click()
  await expect(input).toHaveValue('')
  await page.getByRole('radio', { name: 'AI UMNIA' }).check()
  allowed = false
  await page.getByRole('button', { name: 'Hapus kunci dan gunakan AI UMNIA' }).click()
  await expect.poll(() => writes.length).toBe(2)
  expect(writes[1]).toEqual({ mode: 'managed' })
  await expect(page.getByRole('option', { name: 'Latihan uji' })).toHaveCount(1)
  await expect(panel).toHaveCount(0)
})

test('owner opens live receivables explicitly and loses the report when export access changes', async ({ page }) => {
  const ws = randomUUID()
  const base = '/api/workspaces/' + ws
  const sources = ['Piutang sewa']
  let reads = 0
  await page.route('**/api/**', route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path === '/api/auth/login') return route.fulfill({ json: { token: 'qa-session', subject_id: 'owner' } })
    if (path === base) return route.fulfill({ json: { id: ws, name: 'Usaha QA' } })
    if (path === base + '/ai-sandbox') return route.fulfill({ json: { cases: [{ id: 'demo', title: 'Latihan', description: 'Contoh' }] } })
    if (path === base + '/ai-chat') return route.fulfill({ json: { configured: true, sources, answer: 'Periksa tagihan.', receivables: true } })
    if (path === base + '/finance/receivables') {
      reads++
      const time = '2026-12-20T07:00:00Z'
      return route.fulfill({ json: { count: 1, reported_at: time, outstanding_minor: '30000', matured_minor: '30000',
        matured_count: 1, upcoming_count: 0, partial_count: 1, rows: [{ rental_contract_id: randomUUID(), display_name: 'Pelanggan QA',
          item: 'Tripod', age_days: 1, matured: true, days_past: 0, ends_at: time, total_minor: '150000', paid_minor: '120000', outstanding_minor: '30000' }] } })
    }
    return route.fulfill({ status: 403, json: { error: 'Izin laporan berubah.' } })
  })
  await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/ai-sandbox'))
  await page.getByLabel('Email', { exact: true }).fill('report@example.test')
  await page.getByLabel('Kata sandi', { exact: true }).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await button('Periksa piutang sewa').click()
  await button('Kirim pertanyaan').click()
  const open = button('Lihat piutang dan unduh Excel')
  await expect(open).toBeVisible()
  expect(reads).toBe(0)
  await open.click()
  await expect(page.getByText('Pelanggan QA')).toBeVisible()
  await button('Unduh Excel piutang').click()
  await expect(page.getByText('Izin laporan berubah.')).toBeVisible()
  await expect(page.getByText('Pelanggan QA')).toHaveCount(0)
})
