import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, createPublicKey, randomBytes, verify, X509Certificate } from 'node:crypto'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:https'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import test from 'node:test'
import { chromium } from 'playwright'

const rpId = 'rootumnia.localhost'
const hash = bytes => createHash('sha256').update(bytes).digest()

test('primary and spare can each sign for the permanent Admin RP', async t => {
  const dir = await mkdtemp(join(tmpdir(), 'umnia-virtual-keys-'))
  t.after(() => rm(dir, { recursive: true, force: true }))
  const keyFile = join(dir, 'tls.key')
  const certFile = join(dir, 'tls.crt')
  const config = join(dir, 'openssl.cnf')
  await writeFile(config, '[req]\ndistinguished_name=dn\n[dn]\n')
  execFileSync('openssl', ['req', '-config', config, '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
    '-subj', '/CN=' + rpId, '-addext', 'subjectAltName=DNS:' + rpId,
    '-keyout', keyFile, '-out', certFile], { stdio: 'ignore' })
  const cert = await readFile(certFile)
  const server = createServer({ cert, key: await readFile(keyFile) }, (_, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html' }).end('<title>Admin RP test</title>')
  })
  await new Promise((resolve, reject) => server.once('error', reject).listen(0, '127.0.0.1', resolve))
  t.after(() => new Promise(resolve => { server.close(resolve); server.closeAllConnections() }))
  const origin = 'https://' + rpId + ':' + server.address().port
  const spki = new X509Certificate(cert).publicKey.export({ type: 'spki', format: 'der' })
  const browser = await chromium.launch({ args: ['--ignore-certificate-errors-spki-list=' + hash(spki).toString('base64')] })
  t.after(() => browser.close())
  const page = await browser.newPage()
  await page.goto(origin)
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  const user = [...randomBytes(32)]
  const denied = await page.evaluate(async () => {
    try {
      await navigator.credentials.get({ publicKey: { rpId: 'unrelated.localhost',
        challenge: crypto.getRandomValues(new Uint8Array(32)), timeout: 3000 } })
    } catch (err) { return err.name }
  })
  assert.equal(denied, 'SecurityError', 'unrelated RP must be rejected')
  const ids = new Set()
  for (const name of ['primary', 'spare']) {
    const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', { options: {
      protocol: 'ctap2', transport: 'usb', hasResidentKey: true, hasUserVerification: true,
      isUserVerified: true, automaticPresenceSimulation: true
    } })
    const challenge = randomBytes(32)
    const registration = await page.evaluate(async ({ name, user, rpId, challenge }) => {
      const credential = await navigator.credentials.create({ publicKey: {
        rp: { id: rpId, name: 'UMNIA Admin' }, user: { id: Uint8Array.from(user), name: 'fixture', displayName: 'Fixture' },
        challenge: Uint8Array.from(challenge), pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
        authenticatorSelection: { residentKey: 'required', userVerification: 'required' }, timeout: 10000
      } })
      return { id: credential.id, key: Array.from(new Uint8Array(credential.response.getPublicKey())),
        client: new TextDecoder().decode(credential.response.clientDataJSON) }
    }, { name, user, rpId, challenge: [...challenge] })
    assert.equal(ids.has(registration.id), false, name)
    ids.add(registration.id)
    const client = JSON.parse(registration.client)
    assert.deepEqual([client.origin, client.type, client.challenge], [origin, 'webauthn.create', challenge.toString('base64url')])
    const nonce = randomBytes(32)
    const assertion = await page.evaluate(async ({ rpId, nonce }) => {
      const credential = await navigator.credentials.get({ publicKey: {
        rpId, challenge: Uint8Array.from(nonce), userVerification: 'required', timeout: 10000
      } })
      const response = credential.response
      const bytes = value => Array.from(new Uint8Array(value))
      return { id: credential.id, client: bytes(response.clientDataJSON), data: bytes(response.authenticatorData),
        signature: bytes(response.signature), handle: bytes(response.userHandle) }
    }, { rpId, nonce: [...nonce] })
    const data = Buffer.from(assertion.data)
    const rawClient = Buffer.from(assertion.client)
    const authClient = JSON.parse(rawClient)
    assert.equal(assertion.id, registration.id)
    assert.deepEqual(assertion.handle, user)
    assert.deepEqual([authClient.origin, authClient.type, authClient.challenge], [origin, 'webauthn.get', nonce.toString('base64url')])
    assert.deepEqual(data.subarray(0, 32), hash(rpId))
    assert.equal(data[32] & 0x0d, 0x05, 'presence and verification required; backup eligibility clear')
    const key = createPublicKey({ key: Buffer.from(registration.key), format: 'der', type: 'spki' })
    assert.ok(verify('sha256', Buffer.concat([data, hash(rawClient)]), key, Buffer.from(assertion.signature)))
    await cdp.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId })
  }
})
