import { randomUUID } from 'node:crypto'
import { test, expect } from '@playwright/test'

test('Owner subscription reviews a quote before submitting proof and respects access changes', async ({ page }) => {
  const ws = randomUUID()
  const base = '/api/workspaces/' + ws
  const normal = randomUUID(), id = randomUUID(), channel = randomUUID(), discount = randomUUID()
  const module = 'rental.basic'
  const valid_from = '2026-01-01T00:00:00Z', valid_until = '2026-02-01T00:00:00Z'
  const quote = { module, amount: 9000, valid_from, valid_until, code: 'BULAN', destination: 'Bank uji 123', revision: 'abc' }
  const writes: Record<string,string>[] = []
  const quotes: Record<string,string>[] = []
  let allowed = true
  await page.route('**/api/**', route => {
    const request = route.request()
    const { pathname, search } = new URL(request.url())
    if (pathname === '/api/auth/login') return route.fulfill({ json: { token: 'qa-session', subject_id: 'owner' } })
    if (pathname === base) return route.fulfill({ json: { id: ws, name: 'Usaha uji', owner_subject_id: 'owner' } })
    if (!allowed) return route.fulfill({ status: 403, json: {} })
    if (pathname === base + '/subscriptions' && search === '?page=1') return route.fulfill({ json: {
      vip: 'GOLD', more: false,
      plans: [{ id:normal, module, label:'Normal', tier:'', price:12000, duration:1, unit:'month' }, { id, module, label: 'Bulanan', tier: 'GOLD', price: 10000, duration: 1, unit: 'month' }],
      channels: [{ id: channel, kind: 'bank', label: 'Bank uji' }],
      discounts: [{ id: discount, label: 'Promo', percent: 10, module }],
      pending: writes.map(w => ({ ...w, status: 'pending', module, created_at: valid_from })),
      receipts: [{ ...quote, paid_at: valid_from, reference: 'LAMA' }],
      expiries: [{ module, valid_until }]
    } })
    if (pathname === base + '/subscriptions/quote') {
      quotes.push(request.postDataJSON())
      return route.fulfill({ json: { ...quote, amount: request.postDataJSON().id === normal ? 12000 : request.postDataJSON().discount || request.postDataJSON().voucher ? 9000 : 10000 } })
    }
    if (pathname === base + '/subscriptions/checkout') {
      writes.push(request.postDataJSON())
      return route.fulfill({ json: { id: randomUUID(), status: 'pending' } })
    }
    return route.fulfill({ status: 404, json: {} })
  })
  await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/subscriptions'))
  await page.getByLabel('Email', { exact: true }).fill('qa@example.test')
  await page.getByLabel('Kata sandi', { exact: true }).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  const preview = page.getByRole('button', { name: 'Periksa tagihan' })
  await page.locator('#plan').selectOption(normal)
  await page.locator('#method').selectOption(channel)
  await preview.click()
  await expect(page.getByText('Total tagihan Rp 12.000,00')).toBeVisible()
  await page.locator('#promo').selectOption('voucher')
  await preview.click()
  await expect(page.getByText('Total tagihan Rp 12.000,00')).toBeVisible()
  await page.getByLabel(/Gunakan harga VIP/).check()
  await expect(page.locator('#proof')).toHaveCount(0)
  await page.locator('#plan').selectOption(id)
  await preview.click()
  await expect(page.getByText('Total tagihan Rp 10.000,00')).toBeVisible()
  await page.locator('#promo').selectOption(discount)
  await preview.click()
  await expect(page.getByText('Total tagihan Rp 9.000,00')).toBeVisible()
  await page.locator('#promo').selectOption('voucher')
  await expect(page.locator('#proof')).toHaveCount(0)
  await page.locator('#voucher').fill('hemat')
  await preview.click()
  await expect(page.getByText('Bank uji 123', { exact:true })).toBeVisible()
  expect(quotes).toEqual([{ id:normal, channel }, { id:normal, channel }, { id, channel }, { id, channel, discount }, { id, channel, voucher: 'HEMAT' }])
  expect(writes).toEqual([])
  await page.locator('#proof').fill('qa/001-1')
  await page.getByRole('button', { name: 'Kirim bukti ke Admin' }).click()
  await expect(page.getByText('Bukti diterima.', { exact: false })).toBeVisible()
  expect(writes).toEqual([{ id, channel, voucher: 'HEMAT', reference: 'QA/001-1', revision: 'abc', amount: '9000' }])
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(page.getByText('QA/001-1')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Cetak bukti' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  allowed = false
  await page.locator('.subscriptions').getByRole('button', { name: 'Muat ulang' }).click()
  await expect(page.getByText('Hanya Pemilik Usaha yang dapat melihat langganan.')).toBeVisible()
  await expect(page.getByText('QA/001-1')).toHaveCount(0)
})

test('Owner confirms an immediate Finance downgrade with credit, then cancels the pending request', async ({ page }) => {
  const ws = randomUUID(), id = randomUUID(), channel = randomUUID(), order = randomUUID()
  const base = '/api/workspaces/' + ws
  const module = 'finance.basic', previous = 'finance.advanced'
  const valid_from = '2026-01-01T00:00:00Z', valid_until = '2026-02-01T00:00:00Z', quote_until = '2026-01-01T00:15:00Z'
  let pending = false
  await page.route('**/api/**', route => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === '/api/auth/login') return route.fulfill({ json: { token: 'qa-session', subject_id: 'owner' } })
    if (pathname === base) return route.fulfill({ json: { id: ws, name: 'Usaha uji', owner_subject_id: 'owner' } })
    if (pathname === base + '/subscriptions') return route.fulfill({ json: {
      plans: [{ id, module, label:'Bulanan', tier:'', price:20000, duration:1, unit:'month' }],
      channels: [{ id:channel, kind:'bank', label:'Bank uji' }], discounts:[], receipts:[],
      expiries:[{ module:previous, valid_until }],
      pending:pending ? [{ id:order, module, amount:0, reference:'KREDIT-QA', status:'pending', created_at:valid_from, quote_until }] : []
    } })
    if (pathname === base + '/subscriptions/quote') return route.fulfill({ json: {
      module, previous, valid_from, valid_until, quote_until, code:'BULAN', revision:'v1',
      amount:0, credit:100000, carried:0, applied:20000, remaining:80000
    } })
    if (pathname === base + '/subscriptions/checkout') {
      expect(request.postDataJSON()).toEqual({ id, channel, reference:expect.stringMatching(/^KREDIT-/), revision:'v1', amount:'0' })
      pending = true
      return route.fulfill({ json:{ id:order, status:'pending' } })
    }
    if (pathname === base + '/subscriptions/cancel') {
      expect(request.postDataJSON()).toEqual({ id:order })
      pending = false
      return route.fulfill({ json:{ status:'cancelled' } })
    }
    return route.fulfill({ status:404, json:{} })
  })
  await page.goto('/login?next=' + encodeURIComponent('/workspaces/' + ws + '/subscriptions'))
  await page.getByLabel('Email', { exact: true }).fill('qa@example.test')
  await page.getByLabel('Kata sandi', { exact: true }).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  await page.locator('#plan').selectOption(id)
  await page.locator('#method').selectOption(channel)
  await page.getByRole('button', { name:'Periksa tagihan' }).click()
  const send = page.getByRole('button', { name:'Ajukan perubahan edisi' })
  await expect(send).toBeDisabled()
  await expect(page.locator('#proof')).toHaveCount(0)
  await expect(page.getByText(/Rincian jurnal disembunyikan/)).toBeVisible()
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height:900 })
    await expect(page.getByText('Rp 80.000,00', { exact:true })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await page.getByLabel(/Saya setuju mengakhiri/).check()
  await send.click()
  await expect(page.getByText('KREDIT-QA')).toBeVisible()
  page.once('dialog', dialog => dialog.accept())
  await page.getByRole('button', { name:'Batalkan pengajuan' }).click()
  await expect(page.getByText(/Pengajuan dibatalkan/)).toBeVisible()
  expect(pending).toBe(false)
})

test('Free trial requires confirmation and a bundle bills only missing modules', async ({page}) => {
  const ws=randomUUID(), id=randomUUID(), combo=randomUUID(), channel=randomUUID()
  const base='/api/workspaces/'+ws
  const trials:unknown[]=[]
  const orders:unknown[]=[]
  const until='2027-01-10T00:00:00Z'
  const lines=[{module:'rental.basic',owned:true,price:10000,amount:0},{module:'inventory.basic',owned:false,price:30000,amount:30000}]
  await page.route('**/api/**', async route => {
    const request=route.request(), path=new URL(request.url()).pathname
    if(path==='/api/auth/login')return route.fulfill({json:{token:'qa-session',subject_id:'owner'}})
    if(path===base)return route.fulfill({json:{id:ws,name:'Toko QA',owner_subject_id:'owner'}})
    if(path===base+'/subscriptions')return route.fulfill({json:{
      plans:[{id,module:'rental.basic',label:'Sewa',price:15000,duration:1,unit:'month',tier:'',trial_days:trials.length?0:7},
        {id:combo,module:'bundle.basic',label:'Gabungan',price:40000,duration:1,unit:'month',tier:'',items:'{}'}],
      trials:trials.length?[{module:'rental.basic',valid_until:until}]:[],
      vip:'',channels:[{id:channel,label:'Bank QA',kind:'bank'}],discounts:[],pending:[],receipts:[],expiries:[],more:false
    }})
    if(path===base+'/subscriptions/trial'){
      trials.push(request.postDataJSON())
      return route.fulfill({json:{status:'started'}})
    }
    if(path===base+'/subscriptions/quote')return route.fulfill({json:{
      lines,amount:30000,module:'bundle.basic',code:'MIX',revision:'a'.repeat(32),destination:'Bank QA',
      valid_from:'2026-12-10T00:00:00Z',valid_until:until
    }})
    if(path===base+'/subscriptions/checkout'){
      orders.push(request.postDataJSON())
      return route.fulfill({json:{status:'pending'}})
    }
    return route.fulfill({status:404,json:{}})
  })
  await page.goto('/login?next='+encodeURIComponent('/workspaces/'+ws+'/subscriptions'))
  await page.getByLabel('Email',{exact:true}).fill('qa@example.test')
  await page.getByLabel('Kata sandi',{exact:true}).fill('dummy-password')
  await page.locator('form button[type="submit"]').click()
  const tryButton=page.getByRole('button',{name:'Coba 7 hari'})
  await tryButton.click()
  await page.getByRole('button',{name:'Batal',exact:true}).click()
  expect(trials).toEqual([])
  await tryButton.click()
  await page.getByRole('button',{name:'Mulai masa coba'}).click()
  await expect(page.getByText(/Gratis hingga/)).toBeVisible()
  await expect(tryButton).toHaveCount(0)
  expect(trials).toEqual([{id}])
  await page.locator('#plan').selectOption(combo)
  await page.locator('#method').selectOption(channel)
  await page.getByRole('button',{name:'Periksa tagihan'}).click()
  await expect(page.getByText('Persewaan sederhana · Sudah dimiliki')).toBeVisible()
  await expect(page.getByText('Total tagihan Rp 30.000,00')).toBeVisible()
  expect(orders).toEqual([])
  await page.locator('#proof').fill('QA-135')
  await page.getByRole('button',{name:'Kirim bukti ke Admin'}).click()
  await expect(page.getByText(/Bukti diterima/)).toBeVisible()
  expect(orders).toEqual([{id:combo,channel,revision:'a'.repeat(32),amount:'30000',reference:'QA-135'}])
})
