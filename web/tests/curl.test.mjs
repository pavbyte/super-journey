import test from 'node:test'
import assert from 'node:assert/strict'
import { importCurl, parseCurl } from '../src/components/curl.ts'

function mockClient() {
  const calls = []
  return {
    calls,
    async createCredential(input) {
      calls.push(input)
      return { id: 'cred_test', kind: input.kind, name: input.name, enabled: true }
    },
  }
}

test('multiline poll import creates a bearer reference without storing the token in the draft', async () => {
  const client = mockClient()
  const command = String.raw`curl --location 'http://alerts.example.test/api/alerts/7792' \
    --header 'Authorization: Bearer dummy-token' \
    -H 'Accept: application/json'`
  const imported = await importCurl(command, 'poll', client, [])
  assert.deepEqual(client.calls, [{ name: 'alerts.example.test bearer', kind: 'bearer', secret: 'dummy-token' }])
  assert.equal(imported.patch.url, 'http://alerts.example.test/api/alerts/7792')
  assert.equal(imported.patch.method, 'GET')
  assert.deepEqual(imported.patch.auth, { kind: 'bearer', credential_ref: 'cred_test' })
  assert.deepEqual(imported.patch.headers, [{ key: 'Accept', value: 'application/json' }])
  assert.ok(!JSON.stringify(imported).includes('dummy-token'))
})

test('query rows preserve ordering, repeats, empty values and decoded spaces', async () => {
  const client = mockClient()
  const { patch } = await importCurl("curl --url 'https://example.test/a?q=one+two&q=%26&empty='", 'poll', client, [])
  assert.equal(patch.url, 'https://example.test/a')
  assert.deepEqual(patch.query, [
    { key: 'q', value: 'one two' }, { key: 'q', value: '&' }, { key: 'empty', value: '' },
  ])
  const updated = { auth: { kind: 'basic' }, body: { stale: true }, interval_sec: 8, proxy_ref: 'local', ...patch }
  assert.equal(updated.auth, undefined)
  assert.equal(updated.body, undefined)
  assert.equal(updated.interval_sec, 8)
  assert.equal(updated.proxy_ref, 'local')
  assert.equal(client.calls.length, 0)
})

test('JSON body flags infer POST, explicit methods override it', () => {
  for (const flag of ['-d', '--data', '--data-raw', '--data-binary']) {
    const parsed = parseCurl(`curl https://example.test ${flag} '{"a":[1,"two words",false]}'`)
    assert.equal(parsed.method, 'POST')
    assert.deepEqual(parsed.body, { a: [1, 'two words', false] })
  }
  const parsed = parseCurl(String.raw`curl --request=PATCH https://example.test -d "{\"msg\":\"ok\"}"`)
  assert.equal(parsed.method, 'PATCH')
  assert.deepEqual(parsed.body, { msg: 'ok' })
})

test('Basic credentials from either syntax preserve colons in passwords', async () => {
  for (const auth of ["-u 'user:test:pass'", `-H "Authorization: Basic ${btoa('user:test:pass')}"`]) {
    const client = mockClient()
    const { patch } = await importCurl(`curl https://example.test ${auth}`, 'poll', client, [])
    assert.deepEqual(client.calls, [{ name: 'example.test basic', kind: 'basic', username: 'user', secret: 'test:pass' }])
    assert.deepEqual(patch.auth, { kind: 'basic', credential_ref: 'cred_test' })
  }
})

test('action imports retain query, JSON and credential selection without overwriting existing credentials', async () => {
  const client = mockClient()
  const { patch } = await importCurl(`curl -XPUT 'https://example.test/send?a=b' -H 'X-API-Key: dummy' -d '{"id":"{{event.id}}"}'`,
    'action', client, [{ name: 'example.test api_key' }])
  assert.equal(client.calls[0].name, 'example.test api_key 2')
  assert.deepEqual(patch, {
    method: 'PUT', url: 'https://example.test/send?a=b', body: { id: '{{event.id}}' },
    headers: [], credential_ref: 'cred_test',
  })
})

test('custom authorization uses the original header name for both editors', async () => {
  const command = `curl https://example.test -H 'authorization: Token dummy'`
  const poll = await importCurl(command, 'poll', mockClient(), [])
  assert.equal(poll.patch.auth.header_name, 'Authorization')
  const action = await importCurl(command, 'action', mockClient(), [])
  assert.deepEqual(action.patch.headers, [{ key: 'Authorization', value: '', credential_ref: 'cred_test' }])
  assert.equal(action.patch.credential_ref, undefined)
})

test('invalid requests fail before credential creation', async () => {
  const client = mockClient()
  for (const invalid of ["'unclosed", '--form file=@test', '-d @file', '-d bad', '-d []', '--url https://second.test',
    '-H "Authorization: Bearer another"', '| command', '-H "Cookie: session=test"', '--data']) {
    await assert.rejects(importCurl(`curl https://example.test -u user:pass ${invalid}`, 'action', client, []))
  }
  assert.equal(client.calls.length, 0)
})
