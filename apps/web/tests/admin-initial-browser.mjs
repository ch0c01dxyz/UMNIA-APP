// Runs only on the disposable native CI host with a fresh normal gate.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, randomBytes, randomUUID, X509Certificate } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { registerAndProvePair } from './admin-browser-keys.mjs'

assert.equal(process.env.GITHUB_ACTIONS, 'true')
const principal = randomUUID()
const code = randomBytes(32).toString('base64url')
const digest = createHash('sha256').update(code).digest('hex')
const origin = 'https://rootumnia.localhost:8443'
function sql(query) {
  return execFileSync('sudo', ['-u', 'postgres', 'psql', '-XAtq', '-v', 'ON_ERROR_STOP=1', '-d', 'umnia_admin'],
    { input: query, encoding: 'utf8' }).trim()
}
sql(`BEGIN;
  INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role)
    VALUES ('${principal}',sha256('${principal}'),'Initial browser fixture','PLATFORM_OWNER');
  INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
    VALUES ('umnia_enroll_fixture','${principal}','pending_principal_registered','success',gen_random_uuid()),
           ('umnia_issue_fixture','${principal}','initial_grant_issued','success',gen_random_uuid());
  INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
    VALUES (decode('${digest}','hex'),'${principal}','enroll',now()+interval '10 minutes');
  COMMIT;`)
const cert = new X509Certificate(readFileSync(join(process.env.RUNNER_TEMP, 'initial.crt')))
const pin = createHash('sha256').update(cert.publicKey.export({ type: 'spki', format: 'der' })).digest('base64')
const browser = await chromium.launch({ channel: 'chrome', args: ['--ignore-certificate-errors-spki-list=' + pin] })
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
  await registerAndProvePair({
    page, origin, principal, bearer, form: 'initial',
    keyCount: verified => sql(`SELECT count(*) FROM admin_initial.staged_keys k
      JOIN admin_initial.redemptions r USING (grant_digest)
      WHERE r.principal_id='${principal}' AND k.retired_at IS NULL AND (k.verified_at IS NOT NULL) = ${verified}`)
  })
  await page.getByText('Kedua kunci sudah diverifikasi. Akun Admin masih menunggu aktivasi.').waitFor()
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
  sql(`UPDATE admin_initial.redemptions SET expires_at=now()-interval '1 second' WHERE principal_id='${principal}'`)
  const expired = page.waitForResponse(res => res.url() === origin + '/session')
  await page.getByRole('button', { name: 'Periksa sesi pendaftaran' }).click()
  assert.equal((await expired).status(), 403)
  await input.waitFor()
  assert.equal(await input.inputValue(), '')
  await page.reload()
  assert.ok(await input.isVisible())
  assert.equal(await input.inputValue(), '')
  // The CI runner started with a verified normal gate. Leave it closed for the next systemd check.
  execFileSync('sudo', ['flock', '-x', '/etc/umnia/admin-state.transition', 'mv',
    '/etc/umnia/admin-state/normal', '/etc/umnia/admin-state/restore.lock'])
  assert.equal(await status(), 503)
  assert.equal((await page.goto(origin)).status(), 503)
} finally {
  await browser.close()
}
