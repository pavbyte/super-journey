import test from 'node:test'
import assert from 'node:assert/strict'
import { api, projectApi } from '../src/api.ts'
import { binding, fieldFromPath, initialDraft, publishIssue, webhookURL } from '../src/model.ts'

test('flat BYO input preserves secrets, numeric port, TLS flags and broker list', () => {
  const data = new FormData()
  for (const [key, value] of Object.entries({
    pg_host: 'db',
    pg_port: '5432',
    pg_database: 'tenant',
    pg_user: 'user',
    pg_password: ' with spaces ',
    pg_tls: 'on',
    brokers: ' kafka:9092, kafka:9093\nkafka:9094 ',
    sasl_user: 'client',
    sasl_password: 'pass',
    topic_prefix: 'demo.',
    ca_cert: 'cert',
  }))
    data.set(key, value)
  assert.deepEqual(binding('byo', data), {
    mode: 'byo',
    pg_host: 'db',
    pg_port: 5432,
    pg_database: 'tenant',
    pg_user: 'user',
    pg_password: ' with spaces ',
    pg_tls: true,
    kafka_brokers: ['kafka:9092', 'kafka:9093', 'kafka:9094'],
    kafka_tls: false,
    sasl_user: 'client',
    sasl_password: 'pass',
    topic_prefix: 'demo.',
    ca_cert: 'cert',
  })
  assert.throws(() => binding('byo', new FormData()), /broker/)
})
test('webhooks require a credential and append the suffix once to a project URL', () => {
  const draft = initialDraft('webhook')
  assert.equal(draft.webhook.method, 'POST')
  draft.webhook.path_suffix = 'alerts/inbound'
  assert.match(publishIssue(draft), /credential/)
  draft.webhook.credential_ref = 'key'
  assert.equal(publishIssue(draft), '')
  assert.equal(
    webhookURL('https://ingest.test/webhooks/prj_1/', '/alerts/inbound/'),
    'https://ingest.test/webhooks/prj_1/alerts/inbound',
  )
  assert.equal(webhookURL('', 'alerts'), '')
})
test('tree selection produces record-relative fields, unique names and native types', () => {
  const start = { record_selector: '$', fields: [], entity_key: [] }
  const one = fieldFromPath('$.data.alerts[1].id', 42, start)
  const two = fieldFromPath('$.data.alerts[0].nested.id', true, one)
  assert.equal(two.record_selector, '$.data.alerts[*]')
  assert.deepEqual(
    two.fields.map((f) => [f.name, f.type, f.path]),
    [
      ['id', 'number', '$.id'],
      ['id_2', 'boolean', '$.nested.id'],
    ],
  )
  assert.throws(() => fieldFromPath('$.data.other', 1, two), /inside/)
  assert.equal(fieldFromPath('$[0].name', 'A', start).record_selector, '$[*]')
})
test('publish requires an entity key, linked action and persisted change field', () => {
  const d = initialDraft('api_poll')
  d.mapping = fieldFromPath('$.id', 'alert', { record_selector: '$', fields: [], entity_key: [] })
  assert.match(publishIssue(d), /entity key/)
  d.mapping.entity_key = ['id']
  d.triggers = [{ name: 'Changed', actions: ['notify'], conditions: [{ op: 'changed', field: 'id' }] }]
  assert.match(publishIssue(d), /action/)
  d.actions = [{ id: 'notify' }]
  assert.match(publishIssue(d), /Persist/)
  d.mapping.fields[0].persist = true
  assert.equal(publishIssue(d), '')
})
test('project, infra and source endpoints serialize exact request envelopes', async (t) => {
  const requests = []
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    requests.push([init.method, url, init.body && JSON.parse(init.body)])
    return Response.json({ ok: true })
  })
  const client = projectApi('p')
  const config = binding('platform', new FormData())
  const draft = initialDraft('api_poll')
  const base = '/api/v1/projects/p'
  await api.createProject('Demo')
  await client.infra()
  await client.connect('test', config)
  await client.connect('apply', config)
  await client.save('', 'Demo', draft)
  await client.save('s', 'Demo', draft)
  await client.test('s')
  await client.publish('s')
  assert.deepEqual(requests, [
    ['POST', '/api/v1/projects', { name: 'Demo' }],
    ['GET', base + '/infra', undefined],
    ['POST', base + '/infra/test', config],
    ['POST', base + '/infra/apply', config],
    ['POST', base + '/sources', { name: 'Demo', source_type: 'api_poll', draft }],
    ['PATCH', base + '/sources/s', { draft }],
    ['POST', base + '/sources/s/test', {}],
    ['POST', base + '/sources/s/publish', {}],
  ])
})
test('failed draft saves reject with the backend message', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ message: 'invalid draft' }, { status: 400 }))
  await assert.rejects(projectApi('p').save('s', 'Demo', initialDraft('api_poll')), /invalid draft/)
})
