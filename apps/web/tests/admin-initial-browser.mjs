// Runs only on the disposable native CI host with a fresh normal gate.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, randomBytes, randomUUID, X509Certificate } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { registerAndProvePair } from './admin-browser-keys.mjs'
import { checkPasswordKey } from './admin-password-key-browser.mjs'
import { checkSignin } from './admin-signin-browser.mjs'

assert.equal(process.env.GITHUB_ACTIONS, 'true')
const origin = 'https://rootumnia.localhost:8443'
function sql(query) {
  return execFileSync('sudo', ['-u', 'postgres', 'psql', '-XAtq', '-v', 'ON_ERROR_STOP=1', '-d', 'umnia_admin'],
    { input: query, encoding: 'utf8' }).trim()
}
function pendingStaff() {
  const principal = randomUUID()
  const code = randomBytes(32).toString('base64url')
  const digest = createHash('sha256').update(code).digest('hex')
  sql(`BEGIN;
  INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role)
    VALUES ('${principal}',sha256('${principal}'),'Initial browser fixture','PLATFORM_OWNER');
  INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
    VALUES ('umnia_enroll_fixture','${principal}','pending_principal_registered','success',gen_random_uuid()),
           ('umnia_issue_fixture','${principal}','initial_grant_issued','success',gen_random_uuid());
  INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
    VALUES (decode('${digest}','hex'),'${principal}','enroll',now()+interval '10 minutes');
  COMMIT;`)
  return { principal, code }
}
const { principal, code } = pendingStaff()
const pins = ['initial', 'signin'].map(mode => {
  const cert = new X509Certificate(readFileSync(join(process.env.RUNNER_TEMP, mode + '.crt')))
  return createHash('sha256').update(cert.publicKey.export({ type: 'spki', format: 'der' })).digest('base64')
})
const browser = await chromium.launch({ channel: 'chrome', args: ['--ignore-certificate-errors-spki-list=' + pins.join(',')] })
try {
  const page = await browser.newPage()
  await page.goto(origin)
  const input = page.getByLabel('Kode pendaftaran')
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 800 })
    assert.ok(await input.isVisible())
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.screenshot({ path: join(process.env.RUNNER_TEMP, `initial-form-${width}.png`) })
  }
  const exchanged = page.waitForResponse(res => res.url() === origin + '/redeem')
  const checked = page.waitForResponse(res => res.url() === origin + '/session')
  await input.fill(code)
  await page.getByRole('button', { name: 'Tukar kode' }).click()
  const result = await exchanged
  assert.ok(result.ok())
  const bearer = await result.text()
  assert.equal((await checked).status(), 204)
  await page.getByRole('button', { name: 'Periksa sesi pendaftaran' }).waitFor()
  const { cdp, devices } = await registerAndProvePair({
    page, origin, principal, bearer, form: 'initial', keepDevices: true,
    keyCount: verified => sql(`SELECT count(*) FROM admin_initial.staged_keys k
      JOIN admin_initial.redemptions r USING (grant_digest)
      WHERE r.principal_id='${principal}' AND k.retired_at IS NULL AND (k.verified_at IS NOT NULL) = ${verified}`)
  })
  const activate = page.getByRole('button', { name: 'Aktifkan akun Admin' })
  await activate.waitFor()
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 800 })
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.screenshot({ path: join(process.env.RUNNER_TEMP, `initial-form-activation-${width}.png`) })
  }
  assert.equal(sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${principal}'`), '0')
  assert.deepEqual(await page.context().cookies(), [])
  assert.deepEqual(await page.evaluate(() => [localStorage.length, sessionStorage.length]), [0, 0])
  assert.equal(sql(`SELECT status FROM admin_auth.principals WHERE id='${principal}'`), 'pending')
  assert.equal(sql('SELECT count(*) FROM admin_auth.sessions'), '0')
  const status = () => page.evaluate(async token => (await fetch('/session', {
    headers: {Authorization: 'Bearer ' + token}
  })).status, bearer)
  const replay = () => page.evaluate(async code => (await fetch('/redeem', {
    method: 'POST', headers: {'Content-Type': 'application/x-www-form-urlencoded'},
    body: new URLSearchParams({code}).toString()
  })).status, code)
  let repeated = await replay()
  if (repeated === 429) {
    await new Promise(resolve => setTimeout(resolve, 1100))
    repeated = await replay()
  }
  assert.equal(repeated, 403)
  assert.equal(await status(), 204)
  // Lose the first confirmation after the real HTTPS exchange has committed.
  await page.evaluate(() => {
    const original = window.fetch
    window.fetch = async (...args) => {
      const response = await original(...args)
      if (new URL(response.url).pathname === '/enrollment/activate' && response.ok) {
        window.fetch = original
        throw new TypeError('Simulated lost confirmation')
      }
      return response
    }
  })
  for (let attempt = 0; attempt < 2; attempt++) {
    const confirmation = page.waitForResponse(res => res.url() === origin + '/enrollment/activate')
    await activate.click()
    assert.equal((await confirmation).status(), 204)
  }
  await page.getByText('Akun Admin sudah aktif.', { exact: true }).waitFor()
  assert.equal(await activate.isVisible(), false)
  assert.equal(sql(`SELECT count(*) FROM admin_auth.audit_events WHERE target_principal_id='${principal}'
    AND action='initial_principal_activated' AND outcome='success'`), '1')
  assert.equal(await status(), 403)
  assert.equal(sql(`SELECT status,authorization_version FROM admin_auth.principals WHERE id='${principal}'`), 'active|2')
  assert.equal(sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${principal}'
    AND verified_at IS NOT NULL AND revoked_at IS NULL`), '2')
  assert.equal(sql('SELECT count(*) FROM admin_auth.sessions'), '0')
  assert.deepEqual(await page.context().cookies(), [])
  await page.reload()
  await input.waitFor()
  assert.equal(await input.inputValue(), '')

  const expiring = pendingStaff()
  const expiringSession = page.waitForResponse(res => res.url() === origin + '/session')
  async function redeemExpiringCode() {
    const exchange = page.waitForResponse(res => res.url() === origin + '/redeem')
    await input.fill(expiring.code)
    await page.getByRole('button', { name: 'Tukar kode' }).click()
    return await exchange
  }
  let exchange = await redeemExpiringCode()
  if (exchange.status() === 429) {
    await new Promise(resolve => setTimeout(resolve, 1100))
    exchange = await redeemExpiringCode()
  }
  assert.ok(exchange.ok())
  assert.equal((await expiringSession).status(), 204)
  sql(`UPDATE admin_initial.redemptions SET expires_at=now()-interval '1 second' WHERE principal_id='${expiring.principal}'`)
  const expired = page.waitForResponse(res => res.url() === origin + '/session')
  await page.getByRole('button', { name: 'Periksa sesi pendaftaran' }).click()
  assert.equal((await expired).status(), 403)
  await input.waitFor()
  assert.equal(await input.inputValue(), '')
  await checkSignin({ page, origin, principal, sql, cdp, devices })
  await checkPasswordKey({ browser, origin, sql })
  await page.goto(origin)
  // The CI runner started with a verified normal gate. Leave it closed for the next systemd check.
  execFileSync('sudo', ['flock', '-x', '/etc/umnia/admin-state.transition', 'mv',
    '/etc/umnia/admin-state/normal', '/etc/umnia/admin-state/restore.lock'])
  assert.equal(await status(), 503)
  assert.equal((await page.goto(origin)).status(), 503)
} finally {
  await browser.close()
}
