import { randomUUID } from 'node:crypto'
import { existsSync, readdirSync, writeFileSync } from 'node:fs'
import { isDeepStrictEqual } from 'node:util'
import { expect, test, type Locator, type Page, type Route } from '@playwright/test'
import type { SessionState } from '../plugins/session.client'
import { mountedReader } from './paymentSummaryFixtures'

interface Owner { ws: string, email: string, token: string }
interface Helpers {
  draftSetup(page: Page, tag: string): Promise<Owner>
  r1Setup(page: Page, tag: string): Promise<Owner>
  uiCreateWorkspace(page: Page, name: string, email: string): Promise<string>
  gotoAuthed(page: Page, path: string, email: string): Promise<void>
  fillLoginPassword(page: Page): Promise<void>
  grantRental(workspace: string): void
  countAudits(workspace: string, action: string): number
}
interface Policy {
  method: 'fixed' | 'asset_percent' | 'rent_percent'
  rate_value: number
  set_rule: 'cost_share' | 'whole_set'
  rounding_enabled: boolean
  courier_date_basis: 'received' | 'dispatched'
}
type Verb = 'GET' | 'POST'
type Navigate = () => Promise<unknown>
const DEFAULT: Policy = { method: 'fixed', rate_value: 10000, set_rule: 'cost_share', rounding_enabled: false, courier_date_basis: 'received' }
const ASSET: Policy = { method: 'asset_percent', rate_value: 300, set_rule: 'whole_set', rounding_enabled: true, courier_date_basis: 'dispatched' }
const RENT: Policy = { method: 'rent_percent', rate_value: 250, set_rule: 'cost_share', rounding_enabled: false, courier_date_basis: 'received' }
const SAVED = 'Pengaturan denda tersimpan.'
const AUDIT = 'rental_late_fee_settings_saved'
const WIDTHS = [360, 768, 1440] as const
const RENDERED = { useInnerText: true } as const
const api = (id: string): string => `/api/workspaces/${id}/rental/late-fee-settings`
const settings = (id: string): string => `/workspaces/${id}/rental-settings`
const rentals = (id: string): string => `/workspaces/${id}/rentals`
const row = (id: string, revision: number, policy: Policy): Policy & { workspace_id: string, revision: number } =>
  ({ workspace_id: id, revision, ...policy })
const headers = (token: string): Record<string, string> => ({ Authorization: `Bearer ${token}` })
const paint = (page: Page): Promise<void> => page.evaluate(() => new Promise<void>(done => requestAnimationFrame(() => done())))

type Form = Record<'method' | 'fixed' | 'percent' | 'rule' | 'basis' | 'round' | 'save' | 'retry' | 'back' | 'link' | 'example' | 'knight', Locator>
function form(page: Page): Form {
  const example = page.getByRole('region', { name: 'Simulasi denda', exact: true })
  return { method: page.getByLabel('Metode denda'), fixed: page.getByLabel('Tarif per barang per hari (Rp)'),
    percent: page.getByLabel('Persentase per hari (%)'), rule: page.getByLabel('Jika sebagian set terlambat'),
    basis: page.getByLabel('Batas hitung denda untuk pengembalian lewat kurir'),
    round: page.getByLabel('Bulatkan denda'), save: page.getByRole('button', { name: 'Simpan pengaturan', exact: true }),
    retry: page.getByRole('button', { name: 'Muat ulang', exact: true }),
    back: page.getByRole('link', { name: 'Kembali ke Draf sewa' }), link: page.getByRole('link', { name: 'Pengaturan denda', exact: true }),
    example, knight: example.locator('.result strong').first() }
}
async function expectPolicy(page: Page, policy: Policy): Promise<void> {
  const { method, fixed, percent, rule, round } = form(page)
  await expect(method).toHaveValue(policy.method)
  if (policy.method === 'fixed') {
    await expect(fixed).toHaveValue(String(policy.rate_value))
    await expect(rule).toHaveCount(0)
  } else {
    await expect(percent).toHaveValue(String(policy.rate_value / 100).replace('.', ','))
    await expect(rule).toHaveValue(policy.set_rule)
  }
  await expect(form(page).basis).toHaveValue(policy.courier_date_basis)
  await expect(page.locator('#courier-example')).toContainText(policy.courier_date_basis === 'received' ? '3 hari' : '1 hari')
  await expect(round).toBeChecked({ checked: policy.rounding_enabled })
}
async function exchange(page: Page, id: string, verb: Verb, action: Navigate, revision: number, policy: Policy): Promise<void> {
  const endpoint = new URL(api(id), page.url()).href
  const [reply] = await Promise.all([page.waitForResponse(r => r.url() === endpoint && r.request().method() === verb), action()])
  expect(reply.status()).toBe(200)
  const request = reply.request()
  const expected = verb === 'GET' ? null : { expected_revision: revision - 1, ...policy }
  expect(isDeepStrictEqual(request.postDataJSON(), expected), 'Exact settings request without tenant or charge fields').toBe(true)
  expect(isDeepStrictEqual(await reply.json(), row(id, revision, policy)), 'Acknowledged workspace, revision and policy').toBe(true)
  await expectPolicy(page, policy)
  await expect(page).toHaveURL(settings(id)); await expect(form(page).back).toHaveAttribute('href', rentals(id))
  if (verb === 'POST') await expect(page.getByRole('status').filter({ hasText: SAVED })).toHaveText(SAVED)
}
async function ownerLink(page: Page, id: string): Promise<void> {
  await expect(page.getByRole('heading', { name: 'Draf sewa', exact: true })).toBeVisible()
  await expect(form(page).link).toHaveAttribute('href', settings(id))
  await form(page).link.click()
}
async function enterOwner(h: Helpers, page: Page, owner: Owner): Promise<void> {
  await h.gotoAuthed(page, rentals(owner.ws), owner.email)
  await previewOnly(page, () => exchange(page, owner.ws, 'GET', () => ownerLink(page, owner.ws), 0, DEFAULT))
}
async function previewOnly(page: Page, edit: Navigate): Promise<void> {
  const attempts: string[] = []
  const guard = (route: Route): Promise<void> => {
    const verb = route.request().method()
    if (['GET', 'HEAD', 'OPTIONS'].includes(verb)) return route.fallback()
    attempts.push(verb) // Block even an accidental write to a different business endpoint.
    return route.abort('blockedbyclient')
  }
  await page.route('**/*', guard)
  try { await edit(); await paint(page); expect(attempts, 'Preview is read-only across the entire page').toEqual([]) }
  finally { await page.unroute('**/*', guard) }
}
async function checkKnight(page: Page): Promise<void> {
  const { example, knight, method, fixed, percent, rule, round, save } = form(page)
  await expect(example).toContainText(/bros.*satu hari/i, RENDERED); await expect(knight).toBeVisible()
  await expect(knight).toHaveText('Rp10.000')
  await fixed.fill('12.000'); await expect(knight).toHaveText('Rp12.000')
  await fixed.fill('0'); await expect(knight).toHaveText('Rp0')
  for (const value of ['12,5', '100x', '2147483648']) {
    await fixed.fill(value); await fixed.press('Enter')
    await expect(save).toBeDisabled(); await expect(knight).toHaveCount(0)
  }
  await method.selectOption('asset_percent')
  await expect(percent).toHaveValue('2'); await expect(rule).toHaveValue('cost_share')
  await expect(knight).toHaveText('Rp4.000')
  await rule.selectOption('whole_set'); await expect(knight).toHaveText('Rp61.000')
  await percent.fill('3'); await expect(knight).toHaveText('Rp91.500')
  await rule.selectOption('cost_share'); await expect(knight).toHaveText('Rp6.000')
  await method.selectOption('rent_percent'); await expect(percent).toHaveValue('5')
  await expect(knight).toHaveText('≈ Rp1.311,48')
  await rule.selectOption('whole_set'); await expect(knight).toHaveText('Rp20.000')
  await rule.selectOption('cost_share')
  for (const value of ['2,555', '2x', '21474836,48']) {
    await percent.fill(value); await percent.press('Enter')
    await expect(save).toBeDisabled(); await expect(knight).toHaveCount(0)
  }
  await percent.fill('2,5'); await expect(knight).toHaveText('≈ Rp655,74')
  await round.check(); await expect(knight).toHaveText('Rp1.000')
}
const rupiahValues = (text: string): number[] => Array.from(text.matchAll(/(?<![\w−-])(?:Rp\.?|IDR)\s*(\d+(?:\.\d{3})*(?:,\d{1,2})?)(?!\w|[.,]\d)/gi),
  ([, amount]) => Number(amount.replaceAll('.', '').replace(',', '.')))
async function checkStandalone(page: Page): Promise<void> {
  const { method, percent, round } = form(page), main = page.getByRole('main')
  const name = /\b(?:satuan|tunggal|lepas|mandiri|individual|terpisah|non[- ]?set|(?:satu|1) (?:barang|item)|(?:bukan|tanpa|di luar) set)\b/i
  const standalone = main.getByRole('region', { name }).or(main.getByRole('group', { name })).or(main.getByRole('article', { name }))
  const result = standalone.locator('output strong, [role=status] strong, .result strong, output:not(:has(strong)), [role=status]:not(:has(strong,output))').filter({ visible: true })
  const notes = main.locator('p, li, aside, small, figcaption, [role=note]').filter({ visible: true })
  await method.selectOption('rent_percent'); await expect(percent).toHaveValue('5'); await expect(round).not.toBeChecked()
  await expect(result).toBeVisible()
  for (const [enabled, amount] of [[false, 3750], [true, 4000], [false, 3750]] as const) {
    await round.setChecked(enabled); await expect.poll(() => result.innerText().then(rupiahValues)).toEqual([amount])
    if (!enabled) continue
    await expect.poll(() => standalone.innerText().then(rupiahValues)).toEqual(expect.arrayContaining([75000, 3750]))
    await expect(main).toContainText(/contoh|ilustrasi|simulasi/i, RENDERED)
    await expect.poll(async () => (await notes.allInnerTexts()).some(text => /dekat/i.test(text) && (rupiahValues(text).includes(1000) || /\b(?:seribu|ribuan)\b/i.test(text)))).toBe(true)
    await expect(notes.filter({ hasText: /tagih|transaksi|pembayaran|dicatat/i }).filter({ hasText: /\b(?:tidak|tak|tanpa|bukan)\b/i }).first()).toBeVisible()
  }
}
async function checkDates(page: Page): Promise<void> {
  const { method, fixed, round, example, knight } = form(page), main = page.getByRole('main'), sentences = new Intl.Segmenter('id', { granularity: 'sentence' })
  const due = /jatuh tempo|batas pengembalian/i, total = /\b(?:total|jumlah|keseluruhan)/i, dates = [1, 2, 3].map(day => new RegExp(`\\b(?:0?${day}\\s+Des(?:ember)?|0?${day}/12|12-0${day})\\b`, 'i'))
  const worked = async (hint: RegExp): Promise<Locator> => { await expect(main).toContainText(hint, RENDERED); const inside = (selector: string): Locator => { const match = page.locator(selector).filter({ hasText: hint, visible: true }); return main.locator(match).filter({ hasNot: match }) }
    const group = inside('section, article, figure, fieldset, [role=region], [role=group]'), list = inside('table, dl, ul, ol, [role=table], [role=list]'); return await group.count() ? group : await list.count() ? list : inside('p') }
  const entriesOf = async (scope: Locator): Promise<string[]> => { const rows = scope.locator('li, tr, dt + dd, [role=listitem], [role=row]').filter({ visible: true })
    return [...await rows.evaluateAll(nodes => nodes.map(node => `${node.matches('dd') ? (node.previousElementSibling as HTMLElement).innerText : ''} ${(node as HTMLElement).innerText}`)), ...Array.from(sentences.segment((await scope.innerText()).replace(/\bRp\.(?=\s*\d)/gi, 'Rp')), part => part.segment)] }
  await expect(main).toContainText(/\b(?:Jakarta|WIB)\b/i, RENDERED); const entries = await entriesOf(await worked(due)), returns = dates.slice(1), onTime = entries.filter(text => !returns.some(date => date.test(text)))
  expect(onTime.some(text => due.test(text) && dates[0].test(text)), 'Due date: December 1').toBe(true); expect(onTime.some(text => (due.test(text) || /hari yang sama/i.test(text) || dates[0].test(text)) && isDeepStrictEqual(rupiahValues(text), [0])), 'Same-day charge').toBe(true)
  const sums = entries.filter(text => total.test(text) && rupiahValues(text).length); expect(new Set((sums.length ? sums : onTime).map(rupiahValues).filter(values => values.length === 1 && values[0] > 0).flat()), 'Fixed calendar total').toEqual(new Set([30000]))
  const durations = (text: string): number[] => Array.from(text.matchAll(/(?<![\w.,/−-])(?:(\d+|satu|dua)\s+hari|sehari)\b/gi), ([, count = 'satu']) => /^satu$/i.test(count) ? 1 : /^dua$/i.test(count) ? 2 : Number(count))
  for (const [index, date] of returns.entries()) expect(new Set(entries.filter(text => date.test(text) && !returns[1 - index].test(text)).flatMap(durations)), `December ${index + 2} item-days`).toEqual(new Set([index + 1]))
  await method.selectOption('rent_percent'); const subtotal = await worked(/(?<![\w−-])(?:Rp\.?|IDR)\s*11\.?250(?:,0{1,2})?(?!\w|[.,]\d)/i), amounts = () => subtotal.innerText().then(rupiahValues)
  const outcomes = (texts: string[]): Set<number> => new Set(texts.map(rupiahValues).filter(values => values.length === 1 || values.includes(11250)).flat().filter(value => [11000, 12000].includes(value))); await expect.poll(amounts).toContain(11250); await round.check()
  await expect.poll(async () => { const active = outcomes(await subtotal.locator('output, .result strong, [role=status]').filter({ visible: true }).allInnerTexts()); return [(await amounts()).includes(11250), active.size ? active : outcomes(await entriesOf(subtotal))] }).toEqual([true, new Set([11000])])
  await method.selectOption('fixed'); await fixed.fill('12500'); await expect.poll(() => example.innerText().then(rupiahValues)).toContain(12500)
  await expect.poll(async () => { const text = await main.innerText(); return /tengah|imbang|\bseri\b|sama (?:dekat|jauh)/i.test(text) || [12000, 13000].every(value => rupiahValues(text).includes(value)) }).toBe(true)
  await expect(main.locator('p, li, aside, small, output, [role=note]').filter({ hasText: /atur|tentu|sepakat|pilih|putus|kebijakan|tetap/i }).filter({ hasText: /\b(?:belum|menunggu|bergantung|tergantung|perlu|memerlukan)\b|(?:tanpa|tidak ada) (?:aturan|ketentuan|keputusan)/i, visible: true }).first()).toBeVisible()
  await expect.poll(async () => { const values = (await knight.allInnerTexts()).flatMap(rupiahValues); return values.length === 1 && [12000, 13000].includes(values[0]) }).toBe(false)
}
async function checkLayout(page: Page): Promise<void> {
  const directory = process.env.E2E_RENTAL_SETTINGS_SCREENSHOTS
  if (directory && (directory !== '/run/lf-captures' || !existsSync('/.dockerenv') || existsSync('/repo/.git') ||
      readdirSync(directory).length !== 0)) throw new Error('Capture requires the fresh private QA mount')
  const { method, percent, rule, round, save, back } = form(page)
  await method.selectOption('rent_percent'); await percent.fill('2,5'); await round.check()
  await page.emulateMedia({ reducedMotion: 'reduce' })
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: width === 360 ? 640 : 900 })
    const ruleWidths = await rule.evaluate(select => {
      const available = select.getBoundingClientRect().width
      // Let the native control size itself to its longest option, including the arrow.
      const previous = select.style.width
      select.style.width = 'max-content'
      const required = select.getBoundingClientRect().width
      select.style.width = previous
      return { available, required }
    })
    expect(ruleWidths.required, `Full partial-set label at ${width}px`).toBeLessThanOrEqual(ruleWidths.available)
    await method.focus(); await page.keyboard.press('Shift+Tab')
    for (const target of [back, method, percent, rule, form(page).basis, round, save]) {
      if (target !== back) await page.keyboard.press('Tab')
      await expect(target).toBeFocused()
      const usable = await target.evaluate(el => {
        const hit = el instanceof HTMLInputElement && el.type === 'checkbox' ? el.labels?.[0] ?? el : el
        const box = hit.getBoundingClientRect()
        return box.width >= 44 && box.height >= 44 && box.left >= 0 && box.right <= document.documentElement.clientWidth &&
          (el.matches(':focus-visible') && parseFloat(getComputedStyle(el).outlineWidth) > 0)
      })
      expect(usable, 'Visible keyboard ring and a 44×44 in-viewport touch target').toBe(true)
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
    if (directory) writeFileSync(`${directory}/rental-settings-${width}.png`,
      await page.screenshot({ fullPage: true, animations: 'disabled', scale: 'css' }), { flag: 'wx', mode: 0o600 })
  }
}
async function choose(page: Page, policy: Policy): Promise<void> {
  const { method, percent, rule, round } = form(page)
  await previewOnly(page, async () => {
    await method.selectOption(policy.method)
    await percent.fill(String(policy.rate_value / 100).replace('.', ','))
    await form(page).basis.selectOption(policy.courier_date_basis)
    await rule.selectOption(policy.set_rule); await round.setChecked(policy.rounding_enabled)
  })
}
async function rentalOwner(page: Page, id: string, token: string, status: 'active' | 'inactive'): Promise<string> {
  const path = `/api/workspaces/${id}`, options = { headers: headers(token) }
  const [workspace, rental] = await Promise.all([page.request.get(path, options), page.request.get(`${path}/modules/rental.basic`, options)])
  expect([workspace.status(), rental.status()], 'Authenticated fixture controls before checking settings').toEqual([200, 200])
  const info = await workspace.json() as { id?: unknown, owner_subject_id?: unknown }
  const state = await rental.json() as { module_id?: unknown, status?: unknown, version?: unknown }
  if (info.id !== id || typeof info.owner_subject_id !== 'string') throw new Error('Missing synthetic workspace owner')
  expect([state.module_id, state.status, state.version]).toEqual(['rental.basic', status, status === 'active' ? '0.1.0' : null])
  return info.owner_subject_id
}
async function expectLogin(page: Page, id: string): Promise<void> {
  await expect(page).toHaveURL(url => url.pathname === '/login' && !url.hash && url.searchParams.size === 1 &&
    url.searchParams.get('next') === settings(id))
  await expect(page.getByRole('button', { name: 'Keluar', exact: true })).toHaveCount(0)
}
async function checkPersistence(h: Helpers, page: Page): Promise<void> {
  const owner = await h.draftSetup(page, 'fee-persist'), first = owner.ws
  const second = await h.uiCreateWorkspace(page, 'Rental B', owner.email)
  expect(first).not.toBe(second)
  h.grantRental(second)
  expect((await page.request.post(`/api/workspaces/${second}/modules/rental.basic/activate`, {
    headers: headers(owner.token), data: { version: '0.1.0' },
  })).status()).toBe(200)
  const [ownerA, ownerB] = await Promise.all([first, second].map(id => rentalOwner(page, id, owner.token, 'active')))
  expect(ownerA === ownerB, 'Both entitled active workspaces belong to the same owner').toBe(true)
  await enterOwner(h, page, owner)
  const { save, back, round, knight } = form(page), before = await mountedReader(page)
  const mutations: string[] = [], origin = new URL(page.url()).origin
  page.on('request', request => {
    if (['GET', 'HEAD', 'OPTIONS'].includes(request.method())) return
    const allowed = [api(first), api(second), '/api/auth/login'].find(path => origin + path === request.url())
    mutations.push(request.method() === 'POST' && allowed ? allowed : 'unexpected')
  })
  const store = async (id: string, revision: number, policy: Policy): Promise<void> => {
    await exchange(page, id, 'POST', () => save.click(), revision, policy)
    expect(h.countAudits(id, AUDIT)).toBe(revision)
  }
  await store(first, 1, DEFAULT)
  await choose(page, ASSET); await store(first, 2, ASSET)
  await exchange(page, second, 'GET', () => before.openRawPath(settings(second)), 0, DEFAULT)
  const roundedRent = { ...RENT, rounding_enabled: true }
  await choose(page, roundedRent); await store(second, 1, roundedRent)
  await back.click()
  await exchange(page, second, 'GET', () => ownerLink(page, second), 1, roundedRent)
  await expect(knight).toHaveText('Rp1.000')
  await previewOnly(page, async () => { await round.uncheck(); await expect(knight).toHaveText('≈ Rp655,74') })
  await store(second, 2, RENT)
  await exchange(page, first, 'GET', () => before.openRawPath(settings(first)), 2, ASSET)
  await page.reload()
  await expectLogin(page, first)
  await page.getByLabel('Email').fill(owner.email); await h.fillLoginPassword(page)
  await exchange(page, first, 'GET', () => page.locator('form button[type="submit"]').click(), 2, ASSET)
  await expect(page).toHaveURL(settings(first))
  const after = await mountedReader(page)
  await exchange(page, second, 'GET', () => after.openRawPath(settings(second)), 2, RENT)
  await expect(knight).toHaveText('≈ Rp655,74')
  await exchange(page, first, 'GET', () => after.openRawPath(settings(first)), 2, ASSET)
  expect([h.countAudits(first, AUDIT), h.countAudits(second, AUDIT)]).toEqual([2, 2])
  expect(mutations).toEqual([api(first), api(first), api(second), api(second), '/api/auth/login'])
}
async function checkConflict(h: Helpers, page: Page): Promise<void> {
  const owner = await h.draftSetup(page, 'fee-editor'), updated = { ...DEFAULT, rate_value: 12500 }
  await enterOwner(h, page, owner)
  const otherSave = await page.request.post(api(owner.ws), { headers: headers(owner.token), data: { expected_revision: 0, ...updated } })
  expect(otherSave.status()).toBe(200)
  const { round, save, retry, knight } = form(page)
  await previewOnly(page, () => round.check())
  const [conflict] = await Promise.all([page.waitForResponse(r => new URL(r.url()).pathname === api(owner.ws) &&
    r.request().method() === 'POST'), save.click()])
  expect(conflict.status()).toBe(409)
  await expect(page.getByRole('alert')).toContainText('Pengaturan sudah berubah'); await expect(save).toBeDisabled()
  await exchange(page, owner.ws, 'GET', () => retry.click(), 1, updated)
  await expect(knight).toHaveText('Rp12.500'); expect(h.countAudits(owner.ws, AUDIT)).toBe(1)
}
async function checkProxy(h: Helpers, page: Page): Promise<void> {
  const active = await h.draftSetup(page, 'fee-proxy'), outsider = await h.r1Setup(page, 'fee-inactive')
  const data = { expected_revision: 0, ...DEFAULT }
  h.grantRental(outsider.ws) // Entitled but deliberately not activated; the same subject is an outsider in A.
  const [ownerA, ownerB] = await Promise.all([rentalOwner(page, active.ws, active.token, 'active'),
    rentalOwner(page, outsider.ws, outsider.token, 'inactive')])
  expect(ownerA !== ownerB).toBe(true)
  for (const verb of ['GET', 'POST'] as const) {
    for (const [id, token, status] of [[active.ws, active.token, 200], [active.ws, '', 401],
      [active.ws, outsider.token, 403], [outsider.ws, outsider.token, 403]] as const) {
      const reply = await page.request.fetch(api(id), { method: verb, headers: token ? headers(token) : {}, data: verb === 'POST' ? data : undefined })
      expect(reply.status(), `${verb} settings status`).toBe(status)
      expect.soft(reply.headers()['cache-control'], `${verb} ${status} at the browser-facing proxy`).toBe('private, no-store')
    }
    for (const [path, status] of [[api('invalid'), 404], [api(active.ws) + '/extra', 404], [api(active.ws) + '?limit=1', 400]] as const) {
      const rejected = await page.request.fetch(path, { method: verb, headers: headers(active.token), data: verb === 'POST' ? data : undefined })
      expect(rejected.status()).toBe(status)
      expect(isDeepStrictEqual(await rejected.json(), { error: status === 404 ? 'tidak ditemukan' : 'permintaan tidak valid' })).toBe(true)
    }
  }
  const endpoint = api(active.ws), auth = headers(active.token)
  expect((await page.request.put(endpoint, { headers: auth, data })).status()).toBe(404)
  const oversized = await page.request.post(endpoint, { headers: { ...auth, 'Content-Type': 'application/json' },
    data: JSON.stringify(data) + ' '.repeat(16 * 1024) })
  expect(oversized.status()).toBe(400)
  expect(isDeepStrictEqual(await oversized.json(), { error: 'permintaan tidak valid' })).toBe(true)
  expect([h.countAudits(active.ws, AUDIT), h.countAudits(outsider.ws, AUDIT)]).toEqual([1, 0])
}

// Controlled views exercise response ownership, not server authorization or storage.
type SessionRoot = HTMLElement & { __vue_app__?: { config: { globalProperties: { $nuxt?: { $session: SessionState } } } } }
type Responder = (route: Route, id: string, verb: Verb) => Promise<void> | void
interface Controlled {
  first: string, second: string, token: string, subject: string, calls: string[]
  reader: Awaited<ReturnType<typeof mountedReader>>
  identify(token: string, subject: string): Promise<void>
  serve(respond: Responder, workspace?: () => string): Promise<void>
}
const RAW = 'private-settings-fixture-detail'
const failure = (status: number): { status: number, json: { error: string } } =>
  ({ status, json: { error: `https://example.invalid/${RAW}` } })
async function controlled(page: Page): Promise<Controlled> {
  await page.goto('/login')
  const session = await page.waitForFunction(() =>
    (document.getElementById('__nuxt') as SessionRoot | null)?.__vue_app__?.config.globalProperties.$nuxt?.$session)
  const first = randomUUID(), second = randomUUID(), token = randomUUID(), subject = randomUUID()
  let expectedToken: string = token
  const identify = async (nextToken: string, nextSubject: string): Promise<void> => {
    expectedToken = nextToken
    await session.evaluate((state, actor) => {
      if (!state) throw new Error('Mounted test session unavailable')
      state.set(actor.token, actor.subject)
    }, { token: nextToken, subject: nextSubject })
  }
  await identify(token, subject)
  const calls: string[] = [], origin = new URL(page.url()).origin
  return { first, second, token, subject, calls, reader: await mountedReader(page), identify,
    serve: (respond, workspace = () => first) => page.route('**/api/**', async route => {
      const request = route.request(), verb = request.method(), id = workspace()
      const authenticated = await request.headerValue('authorization') === `Bearer ${expectedToken}`
      if (request.url() !== origin + api(id) || !authenticated || (verb !== 'GET' && verb !== 'POST') ||
          (verb === 'GET' && request.postDataBuffer() !== null)) {
        calls.push('unexpected'); return route.abort()
      }
      calls.push(verb)
      return respond(route, id, verb)
    }) }
}
async function expectSafe(page: Page, ...markers: string[]): Promise<void> {
  const safe = await page.evaluate(parts => {
    const surfaces = [document.body.textContent ?? '', location.href, ...Array.from(document.links, link => link.href)]
    return parts.every(part => surfaces.every(value => !value.includes(part)))
  }, [RAW, ...markers])
  expect(safe, 'No raw response, foreign destination or credential in text or links').toBe(true)
}
async function wrongRead(page: Page): Promise<void> {
  const state = await controlled(page), { first, second, reader, calls } = state
  const foreign = { ...DEFAULT, rate_value: 98765 }
  await state.serve(route => route.fulfill({ json: calls.length === 1 ? row(second, 7, foreign) : row(first, 0, DEFAULT) }))
  await reader.openRawPath(settings(first))
  await expect(page.getByRole('alert')).toContainText('Pengaturan belum dapat dimuat')
  await expect(form(page).method).toHaveCount(0); await expectSafe(page, second, state.token, 'Rp98.765')
  expect(calls).toEqual(['GET'])
  await form(page).retry.click(); await expectPolicy(page, DEFAULT); expect(calls).toEqual(['GET', 'GET'])
}
type Fault = 'wrong basis' | 'wrong workspace' | 'default ack rev0' | 'lost' | 'malformed' | '409'
function uncertainReply(route: Route, fault: Fault, state: Controlled, policy: Policy): Promise<void> {
  if (fault === 'wrong basis') return route.fulfill({ json: row(state.first, 1, { ...policy, courier_date_basis: 'received' }) })
  if (fault === 'lost') return route.abort('failed')
  if (fault === '409') return route.fulfill(failure(409))
  if (fault === 'malformed') return route.fulfill({ contentType: 'application/json', body: `{"${RAW}":` })
  return route.fulfill({ json: fault === 'default ack rev0' ? row(state.first, 0, policy) : row(state.second, 1, policy) })
}
async function checkRecovery(page: Page, fault: Fault, revision: number, keyboardWidth?: number): Promise<void> {
  if (keyboardWidth) await page.setViewportSize({ width: keyboardWidth, height: 900 })
  const state = await controlled(page), { calls, first, reader } = state
  const attempted = fault === 'default ack rev0' ? DEFAULT : ASSET
  const stored = fault === '409' ? RENT : revision === 0 ? DEFAULT : attempted
  const submissions: boolean[] = []
  await state.serve((route, id, verb) => {
    if (verb === 'GET') return route.fulfill({ json: calls.length === 1 ? row(id, 0, DEFAULT) : row(id, revision, stored) })
    submissions.push(isDeepStrictEqual(route.request().postDataJSON(), { expected_revision: 0, ...attempted }))
    return uncertainReply(route, fault, state, attempted)
  })
  await reader.openRawPath(settings(first)); await expectPolicy(page, DEFAULT)
  if (attempted !== DEFAULT) await choose(page, attempted)
  const { save, retry } = form(page), alert = page.getByRole('alert')
  if (keyboardWidth) await save.press('Enter'); else await save.click()
  await expect.poll(() => submissions, { message: 'Fault applies to the exact submitted policy' }).toEqual([true])
  await expect(alert).toContainText(fault === '409' ? 'Pengaturan sudah berubah' : 'Hasil penyimpanan belum dapat dipastikan')
  await expect(save).toBeDisabled(); await expect(page.getByText(SAVED, { exact: true })).toHaveCount(0)
  await expectSafe(page, state.second, state.token); await paint(page); expect(calls).toEqual(['GET', 'POST'])
  if (keyboardWidth) {
    await expect.poll(() => page.getByRole('main').evaluate(el => el.contains(document.activeElement))).toBe(true)
    if (!await retry.evaluate(el => el === document.activeElement)) await page.keyboard.press('Tab')
    await expect(retry).toBeFocused(); await page.keyboard.press('Enter')
  } else await retry.click()
  await expectPolicy(page, stored); await expect(alert).toHaveCount(0)
  await expect(save).toBeEnabled({ enabled: revision === 0 })
  await expect(page.getByText(SAVED, { exact: true })).toHaveCount(0)
  if (keyboardWidth) await expect.poll(() => page.getByRole('main').evaluate(el => el.contains(document.activeElement))).toBe(true)
  await paint(page); expect(calls).toEqual(['GET', 'POST', 'GET'])
}
async function currentDenial(page: Page, verb: Verb, status: 401 | 403): Promise<void> {
  const state = await controlled(page), { first, calls, reader } = state, retained = await reader.retained()
  await state.serve((route, id, method) => method === verb && calls.length <= (verb === 'GET' ? 1 : 2) ?
    route.fulfill(failure(status)) : route.fulfill({ json: row(id, 0, DEFAULT) }))
  await reader.openRawPath(settings(first))
  if (verb === 'POST') await form(page).save.click()
  if (status === 401) {
    await expectLogin(page, first)
    expect(await reader.signedOut()).toBe(true)
  } else {
    await expect(page).toHaveURL(settings(first))
    await expect(page.getByRole('alert')).toContainText('pemilik usaha dengan fitur Rental aktif')
    await expect(form(page).method).toHaveCount(0); expect(await retained()).toBe(true)
    await expectSafe(page, state.token)
    await form(page).retry.click(); await expectPolicy(page, DEFAULT)
  }
  await expectSafe(page, state.token)
  expect(calls).toEqual([...(verb === 'POST' ? ['GET', 'POST'] : ['GET']), ...(status === 403 ? ['GET'] : [])])
}

async function installConsumedBarrier(page: Page): Promise<void> {
  // A network response event alone precedes apiFetch's JSON continuation and Vue's render.
  await page.evaluate(() => {
    const parse = Response.prototype.json
    Response.prototype.json = function (this: Response): Promise<unknown> {
      const parsed: Promise<unknown> = parse.call(this), marker = this.headers.get('x-fee-completion')
      if (!marker || !this.url.endsWith('/rental/late-fee-settings')) return parsed
      return parsed.then(body => { requestAnimationFrame(() => performance.mark(marker)); return body })
    }
  })
}
type Shift = 'workspace' | 'subject' | 'token'
async function staleCompletion(page: Page, verb: Verb, shift: Shift, status: 200 | 401 | 403): Promise<void> {
  const state = await controlled(page), { reader, first, calls, token, subject } = state
  const nextId = shift === 'workspace' ? state.second : first, held: Route[] = []
  const original = await reader.retained(), marker = randomUUID()
  let switched = false, released = false, subsequent = false
  await installConsumedBarrier(page)
  await state.serve((route, id, incoming) => {
    if (!switched && incoming === verb && !held.length) { held.push(route); return }
    const policy = subsequent ? RENT : switched ? ASSET : DEFAULT
    return route.fulfill({ json: row(id, subsequent ? 9 : switched ? 8 : 0, policy) })
  }, () => switched ? nextId : first)
  try {
    await reader.openRawPath(settings(first))
    if (verb === 'POST') { await expectPolicy(page, DEFAULT); await form(page).save.click() }
    await expect.poll(() => held.length, { message: `First settings ${verb} reached the barrier` }).toBe(1)
    if (verb === 'GET') await expect(page.getByRole('status')).toContainText('Memuat pengaturan')
    else await expect(page.getByRole('button', { name: /Menyimpan/ })).toBeDisabled()
    switched = true
    if (shift === 'workspace') await reader.openRawPath(settings(nextId))
    else await state.identify(shift === 'token' ? randomUUID() : token, shift === 'subject' ? randomUUID() : subject)
    await expectPolicy(page, ASSET)
    const retained = await reader.retained()
    expect(await original()).toBe(shift === 'workspace')
    const late = status === 200 ? { status, json: row(first, 1, DEFAULT) } : failure(status)
    await held[0].fulfill({ ...late, headers: { 'x-fee-completion': marker } }); released = true
    await page.waitForFunction(name => performance.getEntriesByName(name, 'mark').length > 0, marker, { timeout: 10000 })
    await expect(page).toHaveURL(settings(nextId)); await expectPolicy(page, ASSET)
    await expect(page.getByRole('alert')).toHaveCount(0); await expect(page.getByText(SAVED, { exact: true })).toHaveCount(0)
    expect(await retained()).toBe(true); await expectSafe(page, token)
    subsequent = true
    await reader.openRawPath('/workspaces/new'); await reader.openRawPath(settings(nextId))
    await expectPolicy(page, RENT); expect(await retained()).toBe(true)
    expect(calls).toEqual(verb === 'GET' ? ['GET', 'GET', 'GET'] : ['GET', 'POST', 'GET', 'GET'])
  } finally { if (held.length && !released) await held[0].abort('failed') }
}
function registerOutcomes(verb: Verb): void {
  for (const status of [401, 403] as const) {
    test(`current ${verb} ${status}`, async ({ page }) => currentDenial(page, verb, status))
  }
  for (const shift of ['workspace', 'subject', 'token'] as const) {
    for (const status of [200, 401, 403] as const) {
      test(`stale ${verb} ${status} after ${shift}-only change`, async ({ page }) => staleCompletion(page, verb, shift, status))
    }
  }
}

export function registerRentalLateFeeCases(helpers: Helpers): void {
  test.describe('pengaturan denda · real stack', () => {
    test('same owner, defaults → revision one, separate policies after reload and A → B → A', async ({ page }) => checkPersistence(helpers, page))
    test('second editor conflicts and manual read restores the stored rate', async ({ page }) => checkConflict(helpers, page))
    test('same-origin method, route, size, cache and authenticated access boundaries', async ({ page }) => checkProxy(helpers, page))
    for (const [title, tag, check] of [
      ['Knight brooch, rate edits and invalid inputs', 'knight', checkKnight],
      ['standalone agreed rent, illustrative rounding off → on → off', 'standalone', checkStandalone],
      ['Jakarta return dates, final subtotal and ambiguous tie', 'dates', checkDates],
      ['keyboard, touch targets and responsive preview', 'layout', checkLayout],
    ] as const) {
      test(title, async ({ page }) => {
        const owner = await helpers.draftSetup(page, `fee-${tag}`)
        await enterOwner(helpers, page, owner); await previewOnly(page, () => check(page))
        expect(helpers.countAudits(owner.ws, AUDIT)).toBe(0)
      })
    }
  })
  test.describe('pengaturan denda · controlled responses', () => {
    test('wrong-workspace GET hides the foreign policy', async ({ page }) => wrongRead(page))
    for (const [fault, revision] of [['default ack rev0', 0], ['default ack rev0', 1], ['wrong workspace', 0], ['wrong basis', 1],
      ['lost', 1], ['malformed', 0], ['409', 1]] as const) {
      test(`POST ${fault}: manual GET revision ${revision}, no retry`, async ({ page }) => checkRecovery(page, fault, revision))
    }
    for (const width of WIDTHS) {
      test(`keyboard recovery at ${width}`, async ({ page }) => checkRecovery(page, 'lost', 1, width))
    }
    registerOutcomes('GET'); registerOutcomes('POST')
  })
}
