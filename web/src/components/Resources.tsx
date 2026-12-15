import { useState } from 'react'
import type { Client } from '../api'
import type { Catalog } from '../model'
import { Badge, Choice, Options, Table } from './Shared'
import { useTask } from './helpers'

export function Resources({
  client,
  catalog,
  proxy,
  refresh,
}: {
  client: Client
  catalog: Catalog
  proxy: boolean
  refresh: () => void
}) {
  const [creating, setCreating] = useState(false)
  const [kind, setKind] = useState('bearer')
  const [testID, setTestID] = useState('')
  const { busy, feedback, run, clear } = useTask()
  const title = proxy ? 'proxy' : 'credential'
  const { proxies, credentials } = catalog
  const state = (enabled: boolean) => enabled ? 'enabled' : 'disabled'
  return (
    <section className="panel stack">
      <div className="row">
        <h2>{proxy ? 'Saved proxies' : 'Saved credentials'}</h2>
        <button
          disabled={busy}
          onClick={() => {
            setCreating(!creating)
            setTestID('')
            clear()
          }}
        >
          {creating ? 'Cancel' : `+ Add ${title}`}
        </button>
      </div>
      {creating && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            const data = new FormData(e.currentTarget)
            const text = (k: string) => String(data.get(k) ?? '').trim()
            run(async () => {
              const name = text('name')
              if (!name) throw Error(`Enter a name for this ${title}.`)
              if (proxy)
                await client.createProxy({
                  name,
                  kind: text('kind'),
                  host: text('host'),
                  port: Number(text('port')),
                  connect_timeout_ms: Number(text('timeout')),
                  credential_id: text('credential') || undefined,
                })
              else
                await client.createCredential({
                  name,
                  kind,
                  username: text('username') || undefined,
                  secret: String(data.get('secret')),
                })
              setCreating(false)
              refresh()
              return `Created ${name}.`
            })
          }}
        >
          <fieldset disabled={busy} className="stack">
            <div className="grid">
              <label>
                Name
                <input name="name" required placeholder={proxy ? 'Office proxy' : 'Billing API'} />
              </label>
              {proxy ? (
                <>
                  <label>
                    Protocol
                    <select name="kind">
                      <option>http</option>
                      <option>https</option>
                      <option>socks5</option>
                    </select>
                  </label>
                  <label>
                    Host
                    <input name="host" required pattern="\S+" placeholder="proxy.example.com" />
                  </label>
                  <label>
                    Port
                    <input name="port" required type="number" min="1" max="65535" defaultValue="8080" />
                  </label>
                  <label>
                    Connect timeout (ms)
                    <input name="timeout" required type="number" min="1" defaultValue="5000" />
                  </label>
                  <label>
                    Basic authentication
                    <select name="credential">
                      <option value="">None</option>
                      <Options items={credentials.filter((c) => c.kind === 'basic')} />
                    </select>
                  </label>
                </>
              ) : (
                <>
                  <Choice
                    label="Credential type"
                    options={['bearer', 'api_key', 'basic', 'header']}
                    value={kind}
                    onChange={setKind}
                  />
                  {kind === 'basic' && (
                    <label>
                      Username
                      <input name="username" required />
                    </label>
                  )}
                  <label>
                    {kind === 'basic' ? 'Password' : kind === 'bearer' ? 'Bearer token' : kind === 'api_key' ? 'API key or signing secret' : 'Header value'}
                    <input required name="secret" type="password" autoComplete="new-password" />
                  </label>
                </>
              )}
            </div>
            {!proxy && (
              <p>For a signed webhook, choose “API key” and enter the signing secret. You won’t be able to view the secret after you save it.</p>
            )}
            <div>
              <button>Save {title}</button>
            </div>
          </fieldset>
        </form>
      )}
      {testID && (
        <form
          className="line"
          onSubmit={(e) => {
            e.preventDefault()
            const url = String(new FormData(e.currentTarget).get('url'))
            run(async () => {
              const r = await client.testProxy(testID, url)
              if (!r.ok) throw Error(r.error || `HTTP ${r.http_status}`)
              return `HTTP ${r.http_status} · ${r.duration_ms} ms`
            })
          }}
        >
          <label>
            Approved URL to test through {proxies.find((p) => p.id === testID)?.name}
            <input name="url" type="url" required />
          </label>
          <button disabled={busy}>Test connection</button>
        </form>
      )}
      {feedback}
      {proxy ? (
        <Table
          columns={['Name', 'Protocol', 'Endpoint', 'Status', 'Action']}
          search="Search proxies"
          mono={[2]}
          rows={proxies.map((p) => ({ id: p.id, status: state(p.enabled), cells: [
            p.name,
            p.kind,
            `${p.host}:${p.port}`,
            <Badge key="status" status={state(p.enabled)} />,
            <button
              key={p.id}
              className="link"
              disabled={busy || !p.enabled}
              onClick={() => {
                setCreating(false)
                clear()
                setTestID(p.id)
              }}
            >
              Test proxy
            </button>,
          ] }))}
          empty="No proxies saved. Select “Add proxy” to set up a route you can choose for API polls and actions."
        />
      ) : (
        <Table
          columns={['Name', 'Type', 'Status']}
          search="Search credentials"
          rows={credentials.map(c => ({
            id: c.id,
            name: `${c.name} ${c.kind} ${c.kind.replaceAll('_', ' ')}`,
            status: state(c.enabled),
            cells: [
              <span className="key-name" key="name">
                <svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round">
                  <path d="M9.5 11a6.5 6.5 0 1 1 3.5 3.5L10 18H7v3H3v-4Z" />
                  <circle cx="16" cy="8" r="1" />
                </svg>
                {c.name}
              </span>,
              <code key="kind">{c.kind === 'api_key' ? 'API key' : c.kind.replaceAll('_', ' ')}</code>,
              <Badge key="status" status={state(c.enabled)} />,
            ],
          }))}
          empty="No credentials saved. Select “Add credential” to save an API key, token, password or header value."
        />
      )}
    </section>
  )
}
