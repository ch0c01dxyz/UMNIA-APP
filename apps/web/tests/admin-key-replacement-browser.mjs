// Runs inside checkSignin on the disposable native CI host while the surviving key holds the
// only session, after one-key loss and before any authenticator is removed.
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { join } from 'node:path'

const RP_ID = 'rootumnia.localhost'
const VIEWPORT_WIDTHS = [360, 768, 1440]
const SESSION_COOKIE = '__Host-umnia_admin'
const CHALLENGE_COOKIE = '__Host-umnia_admin_replacement'
const CREATE_HOOK = 'umniaBeforeReplacementCreate'
const FAILED_NOTICE = 'Kunci pengganti belum berhasil ditambahkan. Siapkan kedua kunci, lalu coba lagi.'
const VERIFIED_NOTICE = 'Kunci pengganti terverifikasi. Semua sesi telah berakhir; masuk lagi dengan salah satu kunci.'
const LOGIN_FAILED = 'Belum berhasil masuk. Periksa kunci keamanan dan coba lagi.'
const STEPS = ['options', 'authorize', 'register', 'finish']

const hex = id => Buffer.from(id, 'base64url').toString('hex')
const bytea = id => `decode('${hex(id)}','hex')`
const sortedIds = keys => keys.map(key => key.id).sort()
const clientData = credential => JSON.parse(Buffer.from(credential.response.clientDataJSON, 'base64url').toString())
const activeId = page => page.evaluate(() => document.activeElement?.id)

async function setPresence(context, activeDevices) {
  for (const device of [context.survivor, context.primary, context.fresh]) {
    await context.cdp.send('WebAuthn.setAutomaticPresenceSimulation', {
      authenticatorId: device.authenticatorId, enabled: activeDevices.includes(device),
    })
  }
}

async function readSessionCsrf(page) {
  return page.evaluate(async () => (await fetch('/auth/session')).headers.get('X-CSRF-Token'))
}

function postReplacement(page, step, csrf, body) {
  return page.evaluate(async ({ step, csrf, body }) => {
    const headers = csrf ? { 'X-CSRF-Token': csrf } : {}
    if (body) headers['Content-Type'] = 'application/json'
    const response = await fetch('/auth/replacement/' + step, {
      method: 'POST', headers, body: body ? JSON.stringify(body) : undefined,
    })
    return response.status
  }, { step, csrf, body })
}

// A flipped signature byte keeps the assertion parseable, so the server consumes the proof row
// and answers 403 at once instead of waiting for the 300 s ceremony timeout.
async function tamperFinish(page, origin, captured) {
  await page.route(origin + '/auth/replacement/finish', async route => {
    captured.finishBody = route.request().postDataJSON()
    const signature = Buffer.from(captured.finishBody.response.signature, 'base64url')
    signature[signature.length - 1] ^= 1
    const response = { ...captured.finishBody.response, signature: signature.toString('base64url') }
    await route.continue({ postData: JSON.stringify({ ...captured.finishBody, response }) })
  })
}

// Clicks the real button and collects every server answer of one ceremony.
async function runCeremony(context, tamper) {
  const { page, origin } = context
  const responses = STEPS.map(step => page.waitForResponse(r => r.url() === origin + '/auth/replacement/' + step))
  const captured = {}
  if (tamper) await tamperFinish(page, origin, captured)
  // Only the survivor answers the authorize get(); a present device without that credential
  // would end it with NotAllowedError. The create hook then hands presence to the new device.
  await setPresence(context, [context.survivor])
  await page.locator('#replacement-start').click()
  const [options, authorize, register, finish] = await Promise.all(responses)
  for (const response of [options, authorize, register]) assert.equal(response.status(), 200, response.url())
  if (tamper) await page.unroute(origin + '/auth/replacement/finish')
  return {
    options: await options.json(), authorizeBody: authorize.request().postDataJSON(),
    creation: await authorize.json(), registerBody: register.request().postDataJSON(),
    proof: await register.json(), finishBody: captured.finishBody ?? finish.request().postDataJSON(),
    finishStatus: finish.status(),
  }
}

function assertClient(credential, type, challenge, origin) {
  const client = clientData(credential)
  assert.equal(client.type, type)
  assert.equal(client.challenge, challenge)
  assert.equal(client.origin, origin)
}

function assertCeremony(context, ceremony) {
  const { options, authorizeBody, creation, registerBody, proof, finishBody } = ceremony
  const { origin, survivor, primary, principal } = context
  assert.equal(options.rpId, RP_ID)
  assert.equal(options.userVerification, 'required')
  assert.deepEqual(sortedIds(options.allowCredentials), [survivor.id])
  assert.equal(authorizeBody.id, survivor.id)
  assertClient(authorizeBody, 'webauthn.get', options.challenge, origin)
  assert.equal(creation.rp.id, RP_ID)
  assert.equal(creation.authenticatorSelection.userVerification, 'required')
  assert.equal(creation.authenticatorSelection.residentKey, 'required')
  assert.equal(creation.user.id, createHash('sha256').update(principal).digest('base64url'))
  assert.deepEqual(sortedIds(creation.excludeCredentials), [survivor.id, primary.id].sort())
  assertClient(registerBody, 'webauthn.create', creation.challenge, origin)
  assert.ok(![survivor.id, primary.id].includes(registerBody.id))
  assert.equal(proof.rpId, RP_ID)
  assert.equal(proof.userVerification, 'required')
  assert.deepEqual(sortedIds(proof.allowCredentials), [registerBody.id])
  assert.equal(finishBody.id, registerBody.id)
  assertClient(finishBody, 'webauthn.get', proof.challenge, origin)
}

// Holds the browser's create() until the survivor stops answering and the new authenticator
// starts, so the excluded survivor cannot end the registration with InvalidStateError.
async function installCreateHook(context) {
  const states = []
  await context.page.exposeFunction(CREATE_HOOK, async state => {
    states.push(state)
    await context.cdp.send('WebAuthn.setAutomaticPresenceSimulation', {
      authenticatorId: context.survivor.authenticatorId, enabled: false,
    })
    await context.cdp.send('WebAuthn.setAutomaticPresenceSimulation', {
      authenticatorId: context.fresh.authenticatorId, enabled: true,
    })
  })
  await context.page.evaluate(hook => {
    const create = navigator.credentials.create.bind(navigator.credentials)
    navigator.credentials.create = async options => {
      await window[hook]({
        busy: document.querySelector('#replacement-start').disabled,
        notice: document.querySelector('#replacement-status').textContent,
      })
      return create(options)
    }
  }, CREATE_HOOK)
  return states
}

function principalSql(context) {
  const where = `principal_id='${context.principal}'`
  return {
    version: () => Number(context.sql(`SELECT authorization_version FROM admin_auth.principals WHERE id='${context.principal}'`)),
    liveSessions: () => context.sql(`SELECT count(*) FROM admin_auth.sessions WHERE ${where} AND revoked_at IS NULL`),
    audits: (action, outcome) => context.sql(`SELECT count(*) FROM admin_auth.audit_events
      WHERE target_principal_id='${context.principal}' AND action='${action}' AND outcome='${outcome}'`),
    keyState: id => context.sql(`SELECT verified_at IS NOT NULL, revoked_at IS NOT NULL
      FROM admin_auth.credentials WHERE ${where} AND credential_id=${bytea(id)}`),
  }
}

async function captureScreens(page) {
  await page.locator('#replacement-start').waitFor()
  for (const width of VIEWPORT_WIDTHS) {
    await page.setViewportSize({ width, height: 800 })
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.screenshot({ path: join(process.env.RUNNER_TEMP, `signin-form-replacement-${width}.png`), fullPage: true })
  }
}

async function abandonFirst(context, db, states) {
  const { page } = context
  const versionBefore = db.version()
  const abandoned = await runCeremony(context, true)
  assertCeremony(context, abandoned)
  assert.equal(abandoned.finishStatus, 403)
  assert.deepEqual(states.at(-1), { busy: true, notice: 'Daftarkan kunci baru…' })
  await page.getByText(FAILED_NOTICE, { exact: true }).waitFor()
  assert.equal(await activeId(page), 'replacement-status')
  assert.ok(await page.locator('#replacement-start').isEnabled())
  assert.equal(db.keyState(abandoned.registerBody.id), 'f|f')
  assert.equal(db.audits('admin_key_replacement_proof', 'failure'), '1')
  assert.equal(db.version(), versionBefore)
  assert.equal(db.liveSessions(), '1')
  return { abandoned, versionBefore }
}

async function checkRestoreLock(context) {
  const csrf = await readSessionCsrf(context.page)
  context.move('normal', 'restore.lock')
  try {
    assert.equal(await postReplacement(context.page, 'options', csrf), 503)
  } finally {
    context.move('restore.lock', 'normal')
  }
  assert.equal(await context.page.evaluate(async () => (await fetch('/auth/session')).status), 200)
}

async function retryOnSameAuthenticator(context, db, states, { abandoned, versionBefore }) {
  const { page, survivor, cdp, fresh } = context
  const abandonedId = abandoned.registerBody.id
  const replaced = await runCeremony(context, false)
  assertCeremony(context, replaced)
  assert.ok(!sortedIds(replaced.creation.excludeCredentials).includes(abandonedId))
  assert.notEqual(replaced.registerBody.id, abandonedId)
  assert.equal(replaced.finishStatus, 204)
  assert.deepEqual(states, [states[0], { busy: true, notice: 'Daftarkan kunci baru…' }])
  const challenges = [abandoned, replaced].flatMap(c => [c.options, c.creation, c.proof].map(o => o.challenge))
  assert.equal(new Set(challenges).size, 6)
  await page.getByText(VERIFIED_NOTICE, { exact: true }).waitFor()
  assert.equal(await activeId(page), 'status')
  assert.ok(await page.getByRole('button', { name: 'Masuk dengan kunci keamanan' }).isVisible())
  assert.equal(await page.evaluate(async () => (await fetch('/auth/session')).status), 401)
  assert.ok(!(await page.context().cookies()).some(c => [SESSION_COOKIE, CHALLENGE_COOKIE].includes(c.name)))
  const newId = replaced.registerBody.id
  assert.equal(context.sql(`SELECT admin_issuance.verified_pair('${context.principal}',${bytea(survivor.id)},${bytea(newId)})`), 't')
  assert.equal(db.version(), versionBefore + 1)
  assert.equal(db.keyState(abandonedId), 'f|t')
  assert.equal(db.audits('admin_key_replacement_abandoned', 'success'), '1')
  assert.equal(db.audits('admin_key_replacement_verified', 'success'), '1')
  assert.equal(db.liveSessions(), '0')
  // CTAP2 overwrites a discoverable key with the same user handle; drop a leftover only if the
  // virtual device kept one, so the discoverable sign-in below has a single answer.
  const { credentials } = await cdp.send('WebAuthn.getCredentials', { authenticatorId: fresh.authenticatorId })
  const held = id => credentials.filter(c => Buffer.from(c.credentialId, 'base64').toString('base64url') === id)
  assert.equal(held(newId).length, 1)
  for (const { credentialId } of held(abandonedId)) {
    await cdp.send('WebAuthn.removeCredential', { authenticatorId: fresh.authenticatorId, credentialId })
  }
  fresh.id = newId
  return replaced
}

async function signIn(context, device, expectedStatus) {
  const { page, origin } = context
  await setPresence(context, [device])
  const finish = page.waitForResponse(r => r.url() === origin + '/auth/login/finish')
  await page.getByRole('button', { name: 'Masuk dengan kunci keamanan' }).click()
  const response = await finish
  assert.equal(response.request().postDataJSON().id, device.id)
  assert.equal(response.status(), expectedStatus)
  if (expectedStatus === 204) {
    await page.getByRole('button', { name: 'Keluar', exact: true }).waitFor()
    return
  }
  await page.getByText(LOGIN_FAILED, { exact: true }).waitFor()
  assert.equal(await page.evaluate(async () => (await fetch('/auth/session')).status), 401)
}

async function signOut(context) {
  const closed = context.page.waitForResponse(r => r.url() === context.origin + '/auth/logout')
  await context.page.getByRole('button', { name: 'Keluar', exact: true }).click()
  assert.equal((await closed).status(), 204)
  await context.page.getByRole('button', { name: 'Masuk dengan kunci keamanan' }).waitFor()
}

async function checkIneligible(context) {
  const { page, origin } = context
  const refused = page.waitForResponse(r => r.url() === origin + '/auth/replacement/options')
  await page.locator('#replacement-start').click()
  assert.equal((await refused).status(), 403)
  await page.locator('#replacement-ineligible').waitFor()
  assert.equal(await activeId(page), 'replacement-ineligible')
  assert.equal(await postReplacement(page, 'options', await readSessionCsrf(page)), 403)
}

// Presents each consumed challenge again through its own cookie inside a valid session.
async function checkReplays(context, ceremonies) {
  const { page, origin } = context
  const csrf = await readSessionCsrf(page)
  for (const c of ceremonies) {
    for (const [step, challenge, body] of [['authorize', c.options.challenge, c.authorizeBody],
      ['register', c.creation.challenge, c.registerBody], ['finish', c.proof.challenge, c.finishBody]]) {
      await page.context().addCookies([{ name: CHALLENGE_COOKIE, value: challenge, url: origin,
        secure: true, httpOnly: true, sameSite: 'Lax' }])
      assert.ok((await page.context().cookies(origin)).some(k => k.name === CHALLENGE_COOKIE && k.value === challenge))
      assert.equal(await postReplacement(page, step, csrf, body), 403, step)
    }
  }
  await page.context().clearCookies({ name: CHALLENGE_COOKIE })
  assert.equal(await postReplacement(page, 'options'), 403)
}

export async function checkKeyReplacement({ page, origin, principal, sql, cdp, move, survivor, primary }) {
  assert.equal(process.env.GITHUB_ACTIONS, 'true')
  const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', { options: {
    protocol: 'ctap2', transport: 'usb', hasResidentKey: true, hasUserVerification: true,
    isUserVerified: true, automaticPresenceSimulation: true,
  } })
  const context = { page, origin, principal, sql, cdp, move, survivor, primary, fresh: { authenticatorId } }
  const db = principalSql(context)
  const states = await installCreateHook(context)
  await captureScreens(page)
  const first = await abandonFirst(context, db, states)
  await checkRestoreLock(context)
  const replaced = await retryOnSameAuthenticator(context, db, states, first)
  await signIn(context, context.fresh, 204)
  await signOut(context)
  await signIn(context, primary, 403)
  await signIn(context, survivor, 204)
  await checkIneligible(context)
  const versionAfter = db.version()
  await checkReplays(context, [first.abandoned, replaced])
  assert.equal(db.version(), versionAfter)
  assert.equal(db.audits('admin_key_replacement_abandoned', 'success'), '1')
  assert.equal(db.audits('admin_key_replacement_proof', 'failure'), '1')
  await page.evaluate(() => delete navigator.credentials.create)
  await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
}
