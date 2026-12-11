// Executed against the disposable native CI installation after the restore lock is set.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, randomBytes, randomUUID, X509Certificate } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { enrollPasswordKey } from './admin-password-key-browser.mjs'
import { registerAndProvePair } from './admin-browser-keys.mjs'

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
    await page.locator('#redeem').getByRole('button').click()
    return (await response).status()
  }
  const session = page.waitForResponse(res => res.url() === origin + '/session')
  const exchange = page.waitForResponse(res => res.url() === origin + '/redeem')
  assert.ok((await submit()) < 300)
  assert.equal((await session).status(), 204)
  const bearer = await (await exchange).text()
  await registerAndProvePair({
    page, origin, principal, bearer, form: 'recovery',
    keyCount: verified => sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${principal}'
      AND (verified_at IS NOT NULL) = ${verified} AND revoked_at IS NULL`)
  })
  assert.equal(sql(`SELECT count(*) FROM admin_auth.sessions WHERE principal_id='${principal}'`), '0')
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
  assert.equal(sql(`SELECT count(*) FROM admin_auth.sessions WHERE principal_id='${principal}'`), '0')
  const target = randomUUID()
  const oneKeyCode = randomBytes(32).toString('base64url')
  const oneKeyDigest = createHash('sha256').update(oneKeyCode).digest('hex')
  sql(`BEGIN;
    INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status)
      VALUES ('${target}',sha256('${target}'),'Recovery USB fixture','PLATFORM_OWNER','disabled');
    INSERT INTO admin_signin.password_profiles(principal_id,account_name) VALUES ('${target}','key-${target}');
    INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
      VALUES (decode('${oneKeyDigest}','hex'),'${target}','recover',now()+interval '10 minutes');
    COMMIT;`)
  const oneKeyPage = await browser.newPage()
  await enrollPasswordKey({ page: oneKeyPage, origin, code: oneKeyCode, password: randomBytes(24).toString('base64url'), initial: false })
  assert.equal(sql(`SELECT status FROM admin_auth.principals WHERE id='${target}'`), 'disabled')
  assert.equal(sql(`SELECT admin_recovery.activate_restored_principal('${caseId}','${target}')`, 'umnia_recover_ci'), 't')
  assert.equal(sql(`SELECT count(*) FROM admin_auth.credentials WHERE principal_id='${target}' AND verified_at IS NOT NULL AND revoked_at IS NULL`), '1')
} finally {
  await browser.close()
}
