export type Resource = { id: string; name: string; kind: string; enabled: boolean }
export type Proxy = Resource & {
  host: string
  port: number
  connect_timeout_ms: number
  credential_id?: string
}
export type Catalog = { credentials: Resource[]; proxies: Proxy[] }
export type Infra = {
  mode: 'platform' | 'byo'
  status: string
  last_checked_at: string | null
  topic_prefix: string
  webhook_base_url: string
}
export type Binding = {
  mode: Infra['mode']
  pg_host: string
  pg_port: number
  pg_database: string
  pg_user: string
  pg_password: string
  pg_tls: boolean
  kafka_brokers: string[]
  kafka_tls: boolean
  sasl_user: string
  sasl_password: string
  topic_prefix: string
  ca_cert: string
}
export function binding(mode: Binding['mode'], data: FormData): Binding {
  const text = (key: string) => String(data.get(key) ?? '').trim()
  const kafka_brokers = text('brokers')
    .split(/[\s,]+/)
    .filter(Boolean)
  if (mode === 'byo' && !kafka_brokers.length) throw Error('Enter at least one broker.')
  return {
    mode,
    pg_host: text('pg_host'),
    pg_port: Number(text('pg_port')),
    pg_database: text('pg_database'),
    pg_user: text('pg_user'),
    pg_password: String(data.get('pg_password') ?? ''),
    pg_tls: data.has('pg_tls'),
    kafka_brokers,
    kafka_tls: data.has('kafka_tls'),
    sasl_user: text('sasl_user'),
    sasl_password: String(data.get('sasl_password') ?? ''),
    topic_prefix: text('topic_prefix'),
    ca_cert: text('ca_cert'),
  }
}
export type KV = { key: string; value: string; credential_ref?: string }
export type Field = {
  path: string
  name: string
  type: string
  required: boolean
  persist: boolean
  mask?: boolean
  default?: unknown
}
export type Mapping = { record_selector: string; fields: Field[]; entity_key: string[] }
export type Condition = { field: string; op: string; value?: unknown; from?: unknown; to?: unknown }
export type Trigger = {
  id: string
  name: string
  match: string
  conditions: Condition[]
  cooldown_seconds: number
  fire_on_first_seen: boolean
  execution_mode: string
  actions: string[]
}
export type Action = {
  id: string
  name: string
  method: string
  url: string
  proxy_ref: string
  credential_ref?: string
  headers?: KV[]
  body?: Record<string, unknown>
  timeout_seconds: number
  max_attempts: number
  idempotency_header?: string
  success_statuses?: number[]
}
export type Webhook = {
  path_suffix: string
  method: string
  auth_kind: string
  credential_ref?: string
  response_status: number
  max_body_bytes: number
}
export type Draft = {
  source_type: 'api_poll' | 'webhook'
  method: string
  url: string
  headers?: KV[]
  query?: KV[]
  body?: unknown
  auth?: { kind: string; credential_ref?: string; header_name?: string }
  proxy_ref: string
  interval_sec: number
  timeout_sec: number
  accepted_statuses?: number[]
  raw_retention: string
  mapping?: Mapping
  triggers?: Trigger[]
  actions?: Action[]
  webhook?: Webhook
}
export type Source = {
  id: string
  name: string
  status: string
  source_type: Draft['source_type']
  draft: Draft
  active_version?: number
}
export type Sample = {
  body: unknown
  status?: number
  duration_ms?: number
  warning?: string
  truncated?: boolean
}

export function initialDraft(source_type: Draft['source_type']): Draft {
  const common = {
    source_type,
    url: '',
    proxy_ref: 'direct',
    interval_sec: 30,
    timeout_sec: 10,
    raw_retention: '7d',
  }
  return source_type === 'api_poll'
    ? { ...common, method: 'GET', accepted_statuses: [200, 201, 202, 204] }
    : {
        ...common,
        method: 'POST',
        webhook: {
          method: 'POST',
          auth_kind: 'api_key',
          path_suffix: '',
          response_status: 202,
          max_body_bytes: 1048576,
        },
      }
}
export function webhookURL(base: string, suffix: string) {
  const path = suffix.trim().replace(/^\/+|\/+$/g, '')
  return base && path ? `${base.replace(/\/+$/, '')}/${path}` : ''
}
export function fieldFromPath(path: string, value: unknown, mapping: Mapping) {
  let selector = mapping.record_selector || '$'
  const array = path.match(/^(.*?)\[\d+\]/)
  if (!mapping.fields.length && selector === '$' && array) selector = array[1] + '[*]'
  const prefix = selector.endsWith('[*]') && array && array[1] === selector.slice(0, -3) ? array[0] : selector
  if (path !== prefix && !path.startsWith(prefix + '.')) throw Error(`Choose a field inside ${selector}.`)
  const relative = '$' + path.slice(prefix.length)
  const stem = relative.split('.').pop()?.replace(/\W/g, '_') || 'field'
  let name = stem
  for (let n = 2; mapping.fields.some((f) => f.name === name); n++) name = `${stem}_${n}`
  const type = value === null ? 'string' : typeof value === 'object' ? 'json' : typeof value
  return {
    ...mapping,
    record_selector: selector,
    fields: [...mapping.fields, { name, path: relative, type, required: false, persist: false }],
  }
}
type PublishIssue = {
  message: string
  field: string
} & ({ section: 'source' | 'mapping' } | { section: 'trigger'; triggerID: string })

export function sourcePublishIssue(d: Draft): PublishIssue | undefined {
  const m = d.mapping,
    fields = m?.fields ?? [],
    names = fields.map((f) => f.name)

  if (d.source_type === 'webhook' && (!d.webhook?.credential_ref || !d.webhook.path_suffix || d.webhook.path_suffix.includes('..'))) {
    const field = !d.webhook?.path_suffix || d.webhook.path_suffix.includes('..') ? 'webhook-path' : 'webhook-credential'
    return { message: 'Enter a valid webhook path and select a credential.', section: 'source', field }
  }
  if (m && (!m.entity_key?.length || m.entity_key.some((k) => !names.includes(k))))
    return { message: 'Select an entity key, such as an order ID, to identify related records.', section: 'mapping', field: fields.length ? 'entity-key' : 'add-field' }
  const invalidField = fields.findIndex((f, index) => !f.name.trim() || !f.path.trim() || names.indexOf(f.name) !== index)
  if (invalidField !== -1)
    return { message: 'Give each mapped field a unique name and path.', section: 'mapping', field: fields[invalidField].path.trim() ? `field-name-${invalidField}` : `field-path-${invalidField}` }
  if (d.triggers?.length && !m)
    return { message: 'Triggers need mapped fields and an entity key.', section: 'mapping', field: 'add-field' }
  for (const t of d.triggers ?? []) {
    if (!t.actions?.length || t.actions.some((id) => !d.actions?.some((a) => a.id === id)))
      return { message: `Select an action for ${t.name || 'the untitled trigger'}.`, section: 'trigger', triggerID: t.id, field: 'trigger-actions' }
    for (const [index, c] of (t.conditions ?? []).entries()) {
      if (['new_entity', 'every', 'always'].includes(c.op)) continue
      const fieldIndex = fields.findIndex((f) => f.name === c.field)
      if (fieldIndex === -1)
        return { message: 'Select a mapped field for each condition.', section: 'trigger', triggerID: t.id, field: `condition-field-${index}` }
      if (['changed', 'changed_to', 'transition'].includes(c.op) && !fields[fieldIndex].persist)
        return { message: `Select “Persist value to track changes” for ${c.field}.`, section: 'mapping', field: `persist-${fieldIndex}` }
    }
  }
}

export function publishIssue(d: Draft) {
  return sourcePublishIssue(d)?.message ?? ''
}
