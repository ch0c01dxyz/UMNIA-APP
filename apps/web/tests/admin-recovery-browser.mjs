// Executed against the disposable native CI installation after the restore lock is set.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, randomBytes, randomUUID, X509Certificate } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'

assert.equal(process.env.GITHUB_ACTIONS, 'true')
const caseId = execFileSync('sudo', ['cat', '/etc/umnia/admin-state.case'], { encoding: 'utf8' }).trim()
assert.match(caseId, /^[0-9a-f-]{36}$/)
const principal = randomUUID()
const code = randomBytes(32).toString('base64url')
const digest = createHash('sha256').update(code).digest('hex')
function sql(query, operator = 'postgres') {
  return execFileSync('sudo', ['-u', operator, 'psql', '-XAtq', '-v', 'ON_ERROR_STOP=1', '-d', 'umnia_admin'],
    { input: query, encoding: 'utf8' }).trim()
}
sql(`BEGIN;
  INSERT INTO admin_issuance.current_restore(case_id) VALUES ('${caseId}');
  INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status)
    VALUES ('${principal}',sha256('${principal}'),'Disposable browser fixture','PLATFORM_OWNER','disabled');
  INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
    VALUES (decode('${digest}','hex'),'${principal}','recover',now()+interval '10 minutes');
  COMMIT;`)

const cert = new X509Certificate(readFileSync(process.env.RECOVERY_TEST_CERT))
const spki = cert.publicKey.export({ type: 'spki', format: 'der' })
const origin = 'https://rootumnia.localhost:8443'
const browser = await chromium.launch({ channel: 'chrome', args: [
  '--ignore-certificate-errors-spki-list=' + createHash('sha256').update(spki).digest('base64'),
] })
try {
  const page = await browser.newPage()
  await page.goto(origin)
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 800 })
    assert.ok(await page.getByLabel('Kode pemulihan').isVisible())
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.screenshot({ path: join(process.env.RUNNER_TEMP, `recovery-form-${width}.png`) })
  }
  async function submit() {
    await page.locator('[name=code]').fill(code)
    const response = page.waitForResponse(res => res.url() === origin + '/redeem')
    await page.locator('form').getByRole('button').click()
    return (await response).status()
  }
  const session = page.waitForResponse(res => res.url() === origin + '/session')
  const exchange = page.waitForResponse(res => res.url() === origin + '/redeem')
  assert.ok((await submit()) < 300)
  assert.equal((await session).status(), 204)
  const bearer = await (await exchange).text()
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  const challenges = new Set()
  const credentials = new Set()
  const devices = []
  for (const slot of ['primary', 'spare']) {
    const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', { options: {
      protocol: 'ctap2', transport: 'usb', hasResidentKey: true, hasUserVerification: true,
      isUserVerified: true, automaticPresenceSimulation: true,
    } })
    const optionsResponse = page.waitForResponse(res => res.url() === origin + '/registration/options')
    const finishResponse = page.waitForResponse(res => res.url() === origin + '/registration/finish')
    const label = slot === 'primary' ? 'Daftarkan kunci utama' : 'Daftarkan kunci cadangan'
    if (slot === 'primary') {
      for (const width of [360, 768, 1440]) {
        await page.setViewportSize({ width, height: 800 })
        await page.getByRole('button', { name: label }).waitFor()
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        await page.screenshot({ path: join(process.env.RUNNER_TEMP, `recovery-form-registration-${width}.png`) })
      }
    }
    await page.getByRole('button', { name: label }).click()
    const options = await (await optionsResponse).json()
    const finish = await finishResponse
    assert.equal(finish.status(), 204)
    const response = finish.request().postDataJSON()
    const client = JSON.parse(Buffer.from(response.response.clientDataJSON, 'base64url').toString())
    assert.equal(client.origin, origin)
    assert.equal(client.type, 'webauthn.create')
    assert.equal(client.challenge, options.challenge)
    assert.equal(options.user.id, createHash('sha256').update(principal).digest('base64url'))
    assert.ok(!challenges.has(options.challenge) && !credentials.has(response.id), slot)
    const replayStatus = await page.evaluate(async ({ token, response }) => {
      const res = await fetch('/registration/finish', {method: 'POST',
        headers: {Authorization: 'Bearer ' + token, 'Content-Type': 'application/json'},
        credentials: 'omit', redirect: 'error', body: JSON.stringify(response)})
      return res.status
    }, { token: bearer, response })
    assert.equal(replayStatus, 403)
    challenges.add(options.challenge)
    credentials.add(response.id)
    devices.push({ authenticatorId, id: response.id, slot })
    await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: false })
  }
  assert.equal(sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${principal}'
    AND verified_at IS NULL AND revoked_at IS NULL`), '2')
  for (const { authenticatorId, id, slot } of devices) {
    await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: true })
    const optionsResponse = page.waitForResponse(res => res.url() === origin + '/proof/options')
    const finishResponse = page.waitForResponse(res => res.url() === origin + '/proof/finish')
    const label = slot === 'primary' ? 'Verifikasi kunci utama' : 'Verifikasi kunci cadangan'
    const button = page.getByRole('button', { name: label })
    if (slot === 'primary') {
      await button.waitFor()
      for (const width of [360, 768, 1440]) {
        await page.setViewportSize({ width, height: 800 })
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        await page.screenshot({ path: join(process.env.RUNNER_TEMP, `recovery-form-proof-${width}.png`) })
      }
    }
    await button.click()
    const options = await (await optionsResponse).json()
    assert.deepEqual(options.allowCredentials.map(key => key.id), [id])
    const finish = await finishResponse
    assert.equal(finish.status(), 204)
    const assertion = finish.request().postDataJSON()
    assert.equal(assertion.id, id)
    const client = JSON.parse(Buffer.from(assertion.response.clientDataJSON, 'base64url').toString())
    assert.equal(client.type, 'webauthn.get')
    assert.equal(client.challenge, options.challenge)
    assert.ok(!challenges.has(options.challenge))
    challenges.add(options.challenge)
    assert.equal(await page.evaluate(async ({ token, assertion }) => {
      const res = await fetch('/proof/finish', {method: 'POST',
        headers: {Authorization: 'Bearer ' + token, 'Content-Type': 'application/json'},
        credentials: 'omit', redirect: 'error', body: JSON.stringify(assertion)})
      return res.status
    }, { token: bearer, assertion }), 403)
    assert.equal(sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${principal}'
      AND verified_at IS NOT NULL AND revoked_at IS NULL`), slot === 'primary' ? '1' : '2')
    await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
  }
  assert.equal(sql('SELECT count(*) FROM admin_auth.sessions'), '0')
  assert.equal(sql(`SELECT admin_recovery.activate_restored_principal('${caseId}','${principal}')`, 'umnia_recover_ci'), 't')
  assert.equal(sql(`SELECT status FROM admin_auth.principals WHERE id='${principal}'`), 'active')
  assert.equal(await page.evaluate(async token => (await fetch('/session', {
    headers: {Authorization: 'Bearer ' + token}, credentials: 'omit'
  })).status, bearer), 403)
  await page.reload()
  let replay = await submit()
  if (replay === 429) {
    await new Promise(resolve => setTimeout(resolve, 1100))
    replay = await submit()
  }
  assert.equal(replay, 403, 'the same code must fail on replay')
  assert.deepEqual(await page.context().cookies(), [])
  assert.equal(sql('SELECT count(*) FROM admin_auth.sessions'), '0')
} finally {
  await browser.close()
}
