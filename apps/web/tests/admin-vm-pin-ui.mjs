// The browser exercises the production page and scripts against synthetic approval and PIN responses.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { chromium } from 'playwright'

const origin = 'https://rootumnia.localhost:8443'
const assets = new URL('../../../services/admin-api/cmd/admin-recovery-server/', import.meta.url)
const read = file => readFileSync(new URL(file, assets), 'utf8')
const scripts = read('recovery.js') + '\n' + read('vm_recovery.js')
const browser = await chromium.launch({channel: 'chrome'})
try {
  const context = await browser.newContext()
  const tabs = []
  const submitted = []
  let approved = false
  let accepted = false
  await context.route('**/*', async route => {
    const request = route.request()
    const url = new URL(request.url())
    assert.equal(url.origin, origin)
    switch (url.pathname) {
      case '/': return route.fulfill({contentType: 'text/html', body: read('page.html')})
      case '/recovery.js': return route.fulfill({contentType: 'text/javascript', body: scripts})
      case '/key-ceremony.js': return route.fulfill({contentType: 'text/javascript', body: read('key-ceremony.js')})
      case '/vm-pin-request':
        tabs.push(await request.headerValue('x-umnia-recovery-tab'))
        return route.fulfill({status: approved ? 204 : 403})
      case '/redeem':
        submitted.push({
          code: new URLSearchParams(request.postData()).get('code'),
          tab: await request.headerValue('x-umnia-recovery-tab')
        })
        return route.fulfill({status: accepted ? 200 : 403, body: accepted ? 'fixture-session' : ''})
      case '/session':
        assert.equal(await request.headerValue('authorization'), 'Bearer fixture-session')
        return route.fulfill({status: 204, headers: {'X-UMNIA-Admin-Profile': 'dual-key'}})
      default: return route.fulfill({status: 404})
    }
  })
  const page = await context.newPage()
  await page.goto(origin)
  const retry = page.getByRole('button', {name: 'Coba siapkan permintaan lagi'})
  const code = page.getByLabel('Kode pemulihan')
  await retry.waitFor()
  assert.ok(await code.isDisabled())
  approved = true
  await retry.click()
  await page.getByRole('status').filter({hasText: 'Permintaan siap'}).waitFor()
  assert.match(tabs[0], /^[A-Za-z0-9_-]{43}$/)
  assert.equal(tabs[1], tabs[0])
  assert.equal(await code.getAttribute('inputmode'), 'numeric')

  await code.fill('012-3456')
  assert.equal(await code.evaluate(el => el.checkValidity()), false)
  for (const value of ['01234567', '0123 4567']) {
    await code.fill(value)
    assert.ok(await code.evaluate(el => el.checkValidity()))
  }
  await page.getByRole('button', {name: 'Tukar kode'}).click()
  await retry.waitFor()
  assert.equal(await code.inputValue(), '')
  assert.equal(await page.locator('#registration').isVisible(), false)
  assert.deepEqual(submitted, [{code: '0123 4567', tab: tabs[0]}])

  const second = await context.newPage()
  await second.goto(origin)
  await second.getByRole('status').filter({hasText: 'Permintaan siap'}).waitFor()
  assert.notEqual(tabs.at(-1), tabs[0])
  await second.close()

  await retry.click()
  await page.getByRole('status').filter({hasText: 'Permintaan siap'}).waitFor()
  accepted = true
  await code.fill('01234567')
  await page.getByRole('button', {name: 'Tukar kode'}).click()
  await page.locator('#registration').waitFor()
  assert.deepEqual(submitted.at(-1), {code: '01234567', tab: tabs[0]})
  assert.equal(await retry.isVisible(), false)
  console.log('PASS VM PIN page entry, retry, tab binding and redemption')
} finally {
  await browser.close()
}
