// Used inside the disposable native enrollment test so the freshly activated
// credentials stay on their original virtual authenticators in the same browser.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { join } from 'node:path'
import { checkKeyReplacement } from './admin-key-replacement-browser.mjs'

export function switchMode(previous, next) {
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
    assert.ok(await page.getByRole('button', { name: 'Atur masa simpan cadangan' }).isHidden())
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
        const retention = page.getByLabel('Berapa lama cadangan disimpan?')
        const notice = page.locator('#retention-status')
        await page.getByRole('button', { name: 'Atur masa simpan cadangan' }).click()
        await retention.waitFor()
        assert.equal(await retention.inputValue(), '7')
        for (const days of [30, 90, 14]) {
          await retention.selectOption(days === 14 ? 'custom' : String(days))
          if (days === 14) {
            const customDays = page.getByLabel('Jumlah hari', { exact: true })
            await customDays.fill('0')
            assert.equal(await customDays.evaluate(input => input.validity.valid), false)
            await customDays.fill('14')
          }
          await page.getByRole('button', { name: 'Simpan masa simpan' }).click()
          await notice.filter({ hasText: `Masa simpan tersimpan: ${days} hari.` }).waitFor()
        }
        await page.reload()
        await page.getByRole('button', { name: 'Atur masa simpan cadangan' }).click()
        await page.getByLabel('Jumlah hari', { exact: true }).waitFor()
        assert.equal(await retention.inputValue(), 'custom')
        assert.equal(await page.getByLabel('Jumlah hari', { exact: true }).inputValue(), '14')
        for (const width of [360, 768, 1440]) {
          await page.setViewportSize({ width, height: 800 })
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
          await page.screenshot({ path: join(process.env.RUNNER_TEMP, `signin-form-retention-${width}.png`), fullPage: true })
        }
        assert.equal(await page.evaluate(async () => (await fetch('/auth/logout', { method: 'POST' })).status), 403)
        assert.equal(await identity(), 200)
        const closed = page.waitForResponse(r => r.url() === origin + '/auth/logout')
        await logout.click()
        assert.equal((await closed).status(), 204)
        assert.equal(await identity(), 401)
        assert.ok(!(await page.context().cookies()).some(c => c.name === '__Host-umnia_admin'))
        assert.equal(await page.evaluate(async () => (await fetch('/auth/logout', { method: 'POST' })).status), 204)
        await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled: false })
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
        const report = page.getByRole('button', { name: 'Laporkan kunci hilang' })
        const confirm = page.getByRole('button', { name: 'Cabut kunci lain dan akhiri semua sesi' })
        await report.click()
        await page.getByRole('button', { name: 'Batal', exact: true }).click()
        assert.equal(await identity(), 200)
        assert.equal(await page.evaluate(async () =>
          (await fetch('/auth/key-loss/options', { method: 'POST' })).status), 403)
        await report.click()
        for (const width of [360, 768, 1440]) {
          await page.setViewportSize({ width, height: 800 })
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
          await page.screenshot({ path: join(process.env.RUNNER_TEMP, `signin-form-loss-${width}.png`) })
        }
        const lossOptions = page.waitForResponse(r => r.url() === origin + '/auth/key-loss/options')
        const revoked = page.waitForResponse(r => r.url() === origin + '/auth/key-loss/finish')
        await confirm.click()
        const proof = await (await lossOptions).json()
        assert.deepEqual(proof.allowCredentials.map(key => key.id), [id])
        assert.equal(proof.userVerification, 'required')
        assert.notEqual(proof.challenge, request.challenge)
        const receipt = await revoked
        assert.equal(receipt.request().postDataJSON().id, id)
        assert.equal(receipt.status(), 204)
        assert.equal(await identity(), 401)
        assert.equal(sql(`SELECT count(*) FROM admin_auth.sessions WHERE principal_id='${principal}' AND revoked_at IS NULL`), '0')
        await login.waitFor()
        const reopened = page.waitForResponse(r => r.url() === origin + '/auth/login/finish')
        await login.click()
        const restored = await reopened
        assert.equal(restored.status(), 204)
        assert.equal(restored.request().postDataJSON().id, id)
        await checkKeyReplacement({ page, origin, principal, sql, cdp, move, survivor: { id, authenticatorId },
          primary: devices.find(device => device.slot === 'primary') })
        await logout.click()
        await login.waitFor()
        await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
        const primary = devices.find(device => device.slot === 'primary')
        await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId: primary.authenticatorId, enabled: true })
        const refused = page.waitForResponse(r => r.url() === origin + '/auth/login/finish')
        await login.click()
        const denied = await refused
        assert.equal(denied.request().postDataJSON().id, primary.id)
        assert.equal(denied.status(), 403)
        assert.equal(await identity(), 401)
        await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: primary.authenticatorId })
      }
    }
  } finally {
    switchMode('signin', 'initial')
  }
}
