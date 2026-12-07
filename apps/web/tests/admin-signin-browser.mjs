// Used inside the disposable native enrollment test so the freshly activated
// credentials stay on their original virtual authenticators in the same browser.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { join } from 'node:path'

function switchMode(previous, next) {
  execFileSync('sudo', ['systemctl', 'stop', 'umnia-test-' + previous])
  execFileSync('sudo', ['systemctl', 'start', 'umnia-test-' + next])
  execFileSync('curl', ['--noproxy', '*', '--resolve', 'rootumnia.localhost:8443:127.0.0.1',
    '--cacert', join(process.env.RUNNER_TEMP, next + '.crt'), '--retry-connrefused',
    '--retry', '10', '--retry-delay', '1', '-fsS', 'https://rootumnia.localhost:8443/'])
}

export async function checkSignin({ page, origin, principal, sql, cdp, devices }) {
  assert.equal(process.env.GITHUB_ACTIONS, 'true')
  switchMode('initial', 'signin')
  try {
    await page.goto(origin)
    const login = page.getByRole('button', { name: 'Masuk dengan kunci keamanan' })
    const logout = page.getByRole('button', { name: 'Keluar', exact: true })
    const identity = () => page.evaluate(async () => (await fetch('/auth/session')).status)
    assert.equal(await identity(), 401)
    await login.waitFor()
    for (const width of [360, 768, 1440]) {
      await page.setViewportSize({ width, height: 800 })
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      await page.screenshot({ path: join(process.env.RUNNER_TEMP, `signin-form-${width}.png`) })
    }
    for (const { slot, id, authenticatorId } of devices) {
      await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: true })
      const options = page.waitForResponse(r => r.url() === origin + '/auth/login/options')
      const finish = page.waitForResponse(r => r.url() === origin + '/auth/login/finish')
      await login.click()
      const request = await (await options).json()
      assert.equal(request.rpId, 'rootumnia.localhost')
      assert.equal(request.userVerification, 'required')
      assert.equal(request.allowCredentials?.length ?? 0, 0)
      const signed = await finish
      assert.equal(signed.status(), 204)
      assert.equal(signed.request().postDataJSON().id, id)
      await logout.waitFor()
      const session = await page.evaluate(async () => {
        const response = await fetch('/auth/session')
        return { status: response.status, identity: await response.json(),
          csrf: Boolean(response.headers.get('X-CSRF-Token')), cache: response.headers.get('Cache-Control') }
      })
      assert.equal(session.status, 200)
      assert.equal(session.identity.principal_id, principal)
      assert.equal(session.identity.display_label, 'Initial browser fixture')
      assert.equal(session.identity.platform_role, 'PLATFORM_OWNER')
      assert.ok(Date.parse(session.identity.expires_at) > Date.now())
      assert.ok(session.csrf && session.cache.includes('no-store'))
      const cookie = (await page.context().cookies()).find(c => c.name === '__Host-umnia_admin')
      assert.ok(cookie?.httpOnly && cookie.secure && cookie.sameSite === 'Lax')
      assert.equal(cookie.path, '/')
      assert.equal(cookie.domain, 'rootumnia.localhost')
      assert.equal(await page.evaluate(() => document.cookie.includes('__Host-umnia_admin=')), false)
      if (slot === 'primary') {
        await page.getByText('Initial browser fixture', { exact: true }).waitFor()
        for (const width of [360, 768, 1440]) {
          await page.setViewportSize({ width, height: 800 })
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
          await page.screenshot({ path: join(process.env.RUNNER_TEMP, `signin-form-session-${width}.png`) })
        }
        assert.equal(await page.evaluate(async () => (await fetch('/auth/logout', { method: 'POST' })).status), 403)
        assert.equal(await identity(), 200)
        const closed = page.waitForResponse(r => r.url() === origin + '/auth/logout')
        await logout.click()
        assert.equal((await closed).status(), 204)
        assert.equal(await identity(), 401)
        assert.ok(!(await page.context().cookies()).some(c => c.name === '__Host-umnia_admin'))
        assert.equal(await page.evaluate(async () => (await fetch('/auth/logout', { method: 'POST' })).status), 204)
      } else {
        const marker = '/etc/umnia/admin-state/'
        const move = (from, to) => execFileSync('sudo', ['flock', '-x', '/etc/umnia/admin-state.transition',
          'mv', marker + from, marker + to])
        move('normal', 'restore.lock')
        try {
          assert.equal(await identity(), 503)
        } finally {
          move('restore.lock', 'normal')
        }
        // Exercise post-revocation browser behavior. This disposable SQL fixture
        // supplies the pair directly, before an operator/browser entry point exists.
        const primary = devices.find(device => device.slot === 'primary')
        const hex = credential => Buffer.from(credential, 'base64url').toString('hex')
        assert.equal(sql(`SELECT admin_auth.revoke_lost_key(id, authorization_version,
          decode('${hex(primary.id)}','hex'), decode('${hex(id)}','hex'))
          FROM admin_auth.principals WHERE id='${principal}'`), 't')
        assert.equal(await identity(), 401)
        await page.reload()
        const refused = page.waitForResponse(r => r.url() === origin + '/auth/login/finish')
        await login.click()
        const denied = await refused
        assert.equal(denied.request().postDataJSON().id, id)
        assert.equal(denied.status(), 403)
        assert.equal(await identity(), 401)
      }
      await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
    }
  } finally {
    switchMode('signin', 'initial')
  }
}
