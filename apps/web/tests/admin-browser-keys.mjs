import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { join } from 'node:path'

export async function registerAndProvePair({ page, origin, principal, bearer, form, keyCount, keepDevices = false }) {
  const routePrefix = form === 'initial' ? '/enrollment' : ''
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
    const optionsResponse = page.waitForResponse(res => res.url() === origin + routePrefix + '/registration/options')
    const finishResponse = page.waitForResponse(res => res.url() === origin + routePrefix + '/registration/finish')
    const label = slot === 'primary' ? 'Daftarkan kunci utama' : 'Daftarkan kunci cadangan'
    if (slot === 'primary') {
      for (const width of [360, 768, 1440]) {
        await page.setViewportSize({ width, height: 800 })
        await page.getByRole('button', { name: label }).waitFor()
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        await page.screenshot({ path: join(process.env.RUNNER_TEMP, `${form}-form-registration-${width}.png`) })
      }
    }
    await page.getByRole('button', { name: label }).click()
    const options = await (await optionsResponse).json()
    if (form === 'initial' && slot === 'spare') {
      assert.deepEqual(options.excludeCredentials.map(key => key.id), [devices[0].id])
    }
    const finish = await finishResponse
    assert.equal(finish.status(), 204)
    const response = finish.request().postDataJSON()
    const client = JSON.parse(Buffer.from(response.response.clientDataJSON, 'base64url').toString())
    assert.equal(client.origin, origin)
    assert.equal(client.type, 'webauthn.create')
    assert.equal(client.challenge, options.challenge)
    assert.equal(options.user.id, createHash('sha256').update(principal).digest('base64url'))
    assert.ok(!challenges.has(options.challenge) && !credentials.has(response.id), slot)
    const replayStatus = await page.evaluate(async ({ token, response, routePrefix }) => {
      const res = await fetch(routePrefix + '/registration/finish', {method: 'POST',
        headers: {Authorization: 'Bearer ' + token, 'Content-Type': 'application/json'},
        credentials: 'omit', redirect: 'error', body: JSON.stringify(response)})
      return res.status
    }, { token: bearer, response, routePrefix })
    assert.equal(replayStatus, 403)
    challenges.add(options.challenge)
    credentials.add(response.id)
    devices.push({ authenticatorId, id: response.id, slot })
    if (form === 'initial' && slot === 'primary') {
      // Only the primary device is attached. It must not create the spare.
      const duplicate = await page.evaluate(async token => {
        const res = await fetch('/enrollment/registration/options', {
          method: 'POST', headers: { Authorization: 'Bearer ' + token }, credentials: 'omit'
        })
        if (!res.ok) return { status: res.status }
        const options = await res.json()
        try {
          await navigator.credentials.create({
            publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
            signal: AbortSignal.timeout(5000),
          })
          return { created: true }
        } catch (err) {
          return { excluded: options.excludeCredentials.map(key => key.id), error: err.name }
        }
      }, bearer)
      assert.deepEqual(duplicate.excluded, [response.id])
      assert.ok(['InvalidStateError', 'NotAllowedError', 'TimeoutError'].includes(duplicate.error))
      assert.equal((await cdp.send('WebAuthn.getCredentials', { authenticatorId })).credentials.length, 1)
    }
    await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: false })
  }
  assert.equal(keyCount(false), '2')
  for (const { authenticatorId, id, slot } of devices) {
    await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: true })
    const optionsResponse = page.waitForResponse(res => res.url() === origin + routePrefix + '/proof/options')
    const finishResponse = page.waitForResponse(res => res.url() === origin + routePrefix + '/proof/finish')
    const label = slot === 'primary' ? 'Verifikasi kunci utama' : 'Verifikasi kunci cadangan'
    const button = page.getByRole('button', { name: label })
    if (slot === 'primary') {
      await button.waitFor()
      for (const width of [360, 768, 1440]) {
        await page.setViewportSize({ width, height: 800 })
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        await page.screenshot({ path: join(process.env.RUNNER_TEMP, `${form}-form-proof-${width}.png`) })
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
    assert.equal(await page.evaluate(async ({ token, assertion, routePrefix }) => {
      const res = await fetch(routePrefix + '/proof/finish', {method: 'POST',
        headers: {Authorization: 'Bearer ' + token, 'Content-Type': 'application/json'},
        credentials: 'omit', redirect: 'error', body: JSON.stringify(assertion)})
      return res.status
    }, { token: bearer, assertion, routePrefix }), 403)
    assert.equal(keyCount(true), slot === 'primary' ? '1' : '2')
    if (keepDevices) {
      await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: false })
    } else {
      await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
    }
  }
  if (keepDevices) return { cdp, devices }
}
