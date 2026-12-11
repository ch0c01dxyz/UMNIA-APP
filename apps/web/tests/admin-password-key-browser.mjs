import assert from 'node:assert/strict'
import { createHash, randomBytes, randomUUID } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { join } from 'node:path'
import { switchMode } from './admin-signin-browser.mjs'

export async function enrollPasswordKey({ page, origin, code, password, initial, prefix = '' }) {
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  await cdp.send('WebAuthn.addVirtualAuthenticator', { options: {
    protocol: 'u2f', transport: 'usb', hasResidentKey: false, hasUserVerification: false,
    automaticPresenceSimulation: true,
  } })
  const response = path => page.waitForResponse(r => r.url() === origin + prefix + path)
  await page.goto(origin + prefix + '/')
  await page.getByLabel(initial ? 'Kode pendaftaran' : 'Kode pemulihan').fill(code)
  const exchange = response('/redeem')
  await page.getByRole('button', { name: 'Tukar kode' }).click()
  if ((await exchange).status() === 429) {
    await new Promise(resolve => setTimeout(resolve, 1100))
    await page.getByLabel(initial ? 'Kode pendaftaran' : 'Kode pemulihan').fill(code)
    await page.getByRole('button', { name: 'Tukar kode' }).click()
  }
  for (const [action, label] of [['registration', 'Daftarkan YubiKey'], ['proof', 'Verifikasi YubiKey']]) {
    const done = response((initial ? '/enrollment/' : '/') + action + '/finish')
    await page.getByRole('button', { name: label }).click()
    assert.equal((await done).status(), 204)
  }
  await page.getByLabel('Kata sandi lokal baru').waitFor()
  for (const width of [360, 768, 1440]) {
    await page.setViewportSize({ width, height: 800 })
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    const mode = prefix ? 'targeted-recovery' : initial ? 'initial' : 'recovery'
    await page.screenshot({ path: join(process.env.RUNNER_TEMP, mode + '-form-password-' + width + '.png') })
  }
  await page.getByLabel('Kata sandi lokal baru').fill(password)
  const saved = response(initial ? '/enrollment/password' : '/password')
  await page.getByRole('button', { name: 'Simpan kata sandi' }).click()
  assert.equal((await saved).status(), 204)
  if (initial) await page.getByText('Akun Admin sudah aktif.', { exact: true }).waitFor()
}

async function newAccount(browser, origin, sql) {
  const principal = randomUUID()
  const account = 'u2f-' + principal
  const password = randomBytes(24).toString('base64url')
  const code = randomBytes(32).toString('base64url')
  const digest = createHash('sha256').update(code).digest('hex')
  sql(`BEGIN;
    SET LOCAL SESSION AUTHORIZATION umnia_enroll_browser;
    SELECT admin_provision.register_pending_u2f('${principal}','USB browser fixture',sha256('${principal}'),'CI enrollment','${account}');
    RESET SESSION AUTHORIZATION;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
      VALUES ('umnia_issue_fixture','${principal}','initial_grant_issued','success',gen_random_uuid());
    INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
      VALUES (decode('${digest}','hex'),'${principal}','enroll',now()+interval '10 minutes');
    COMMIT;`)
  const page = await browser.newPage()
  await enrollPasswordKey({ page, origin, code, password, initial: true })
  return { page, account, principal, password }
}

async function signIn(origin, { page, account, password, principal }) {
  await page.goto(origin)
  await page.locator('#account').fill(account)
  await page.locator('#password').fill(password)
  const options = page.waitForResponse(r => r.url() === origin + '/auth/password-key/options')
  const signed = page.waitForResponse(r => r.url() === origin + '/auth/password-key/finish')
  await page.locator('#password-login').click()
  const request = await (await options).json()
  assert.equal(request.allowCredentials.length, 1)
  assert.equal(request.userVerification, 'discouraged')
  assert.equal((await signed).status(), 204)
  const identity = await page.evaluate(async () => (await fetch('/auth/session')).json())
  assert.equal(identity.principal_id, principal)
}

export async function checkPasswordKey({ browser, origin, sql }) {
  sql('CREATE ROLE umnia_enroll_browser LOGIN; GRANT umnia_admin_enrollment TO umnia_enroll_browser;')
  const target = await newAccount(browser, origin, sql)
  const other = await newAccount(browser, origin, sql)
  const password = randomBytes(24).toString('base64url')
  const code = randomBytes(32).toString('base64url')
  const digest = createHash('sha256').update(code).digest('hex')
  const caseId = randomUUID()
  const operatorPassword = randomBytes(32).toString('base64url')
  sql(`CREATE ROLE umnia_recover_browser LOGIN PASSWORD '${operatorPassword}';
       CREATE ROLE umnia_issue_browser LOGIN PASSWORD '${operatorPassword}';
       GRANT umnia_admin_recovery TO umnia_recover_browser;
       GRANT umnia_admin_grant_issuer TO umnia_issue_browser;`)
  const operator = (role, query) => execFileSync('psql', ['-XAtq', '-h', '127.0.0.1', '-U', role,
    '-d', 'umnia_admin', '-v', 'ON_ERROR_STOP=1'], {input: query, env: {...process.env, PGPASSWORD: operatorPassword}})
  const status = page => page.evaluate(async () => (await fetch('/auth/session')).status)
  switchMode('initial', 'signin')
  try {
    await signIn(origin, target)
    await signIn(origin, other)
    operator('umnia_recover_browser', `SELECT admin_recovery.approve_password_key_loss('${caseId}','${target.principal}');`)
    assert.equal(await status(target.page), 401)
    assert.equal(await status(other.page), 200)
    operator('umnia_issue_browser', `SELECT admin_recovery.issue_password_key_loss('${caseId}','${target.principal}',decode('${digest}','hex'));`)
    const replacement = await browser.newPage()
    await enrollPasswordKey({ page: replacement, origin, code, password, prefix: '/recover-account' })
    await signIn(origin, { ...target, page: replacement, password })
    assert.equal(await status(target.page), 401)
    assert.equal(await status(other.page), 200)
    await replacement.close()
  } finally {
    switchMode('signin', 'initial')
    await target.page.close()
    await other.page.close()
  }
}
