import { TextField, Button } from '@radix-ui/themes'
import { fieldLabel, nativeControl, fieldGrid, formRow } from './layout'
import { useState } from 'react'
import type { Client } from '../api'
import { CurlImport } from './CurlImport'
import { webhookURL, type Catalog, type Draft, type Resource, type Webhook } from '../model'
import { Add, Choice, Num, Options, Remove } from './Shared'
import { Pairs, Statuses, Value } from './Values'

import { methods } from './helpers'
export type EditorProps = {
  draft: Draft
  catalog: Catalog
  change: (patch: Partial<Draft>) => void
  client: Client
  onCredential: (credential: Resource) => void
  setImporting: (busy: boolean) => void
}

export function Route({
  proxies,
  value,
  onChange,
}: {
  proxies: Resource[]
  value: string
  onChange: (id: string) => void
}) {
  return (
    <label className={fieldLabel}>
      Proxy
      <select className={nativeControl} value={value || 'direct'} onChange={(e) => onChange(e.target.value)}>
        <option value="direct">Direct connection</option>
        <Options items={proxies} value={value} />
      </select>
    </label>
  )
}
export function Credential({
  items,
  value,
  onChange,
  optional = false,
}: {
  items: Resource[]
  value?: string
  onChange: (id: string) => void
  optional?: boolean
}) {
  return (
    <label className={fieldLabel}>
      Credential
      <select className={nativeControl} required={!optional} value={value ?? ''} onChange={(e) => onChange(e.target.value)}>
        <option value="">
          {optional ? 'None' : items.length ? 'Choose a credential' : 'Add a credential in Credentials first'}
        </option>
        <Options items={items} value={value} />
      </select>
    </label>
  )
}
function Endpoint({
  base,
  config,
  credentials,
  onChange,
}: {
  base: string
  config: Webhook
  credentials: Resource[]
  onChange: (v: Partial<Webhook>) => void
}) {
  const [copied, setCopied] = useState('')
  const url = webhookURL(base, config.path_suffix)
  const kind = config.auth_kind
  return (
    <>
      <div className={fieldGrid}>
        <Choice
          label="Method"
          value={config.method}
          options={['POST', 'PUT', 'PATCH']}
          onChange={(method) => onChange({ method })}
        />
        <label className={fieldLabel}>
          Webhook path
          <TextField.Root className="nodrag min-w-0"
            data-publish-field="webhook-path"
            required
            pattern="[A-Za-z0-9_~.\-]+(?:/[A-Za-z0-9_~.\-]+)*"
            placeholder="alerts/production"
            value={config.path_suffix}
            onChange={(e) => onChange({ path_suffix: e.target.value.replace(/^\/+/, '') })}
          />
        </label>
      </div>
      <div className={formRow}>
        <label className={fieldLabel}>
          Webhook URL (available after publishing)
          <TextField.Root className="nodrag min-w-0" readOnly value={url} placeholder="Enter a webhook path to generate the URL" onFocus={(e) => e.target.select()} />
        </label>
        <Button variant="soft" size="2" color="gray"
          className="nodrag"
          type="button"
          disabled={!url}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(url)
              setCopied(url)
            } catch {
              setCopied('manual')
            }
          }}
        >
          {copied === url && url ? 'Copied' : 'Copy URL'}
        </Button>
      </div>
      {copied === 'manual' && <p>Select and copy the URL manually. Clipboard access is unavailable.</p>}
      <div className={fieldGrid}>
        <Choice
          label="Authentication"
          value={kind}
          options={['api_key', 'bearer', 'hmac_sha256']}
          onChange={(auth_kind) => onChange({ auth_kind, credential_ref: undefined })}
        />
        <div data-publish-field="webhook-credential">
          <Credential
            items={credentials.filter((c) =>
              kind === 'hmac_sha256' ? ['api_key', 'header', 'hmac_sha256'].includes(c.kind) : c.kind === kind,
            )}
            value={config.credential_ref}
            onChange={(credential_ref) => onChange({ credential_ref })}
          />
        </div>
        <Num
          label="HTTP status to return to the sender"
          value={config.response_status}
          min={200}
          max={299}
          onChange={(response_status) => onChange({ response_status })}
        />
        <Num
          label="Maximum request size (bytes)"
          value={config.max_body_bytes}
          onChange={(max_body_bytes) => onChange({ max_body_bytes })}
        />
      </div>
      <p>
        {kind === 'api_key'
          ? 'Send the key in X-API-Key.'
          : kind === 'bearer'
            ? 'Send an Authorization: Bearer token.'
            : 'Use an API key as the signing secret. Send the hex HMAC of the raw body in X-Signature.'}
      </p>
    </>
  )
}
export function Request({
  draft: d,
  catalog,
  client,
  onCredential,
  setImporting,
  change,
  base,
}: EditorProps & { base: string }) {
  const kind = d.auth?.kind || 'none'
  const { credentials, proxies } = catalog
  return (
    <>
      {d.source_type === 'api_poll' && (
        <CurlImport target="poll" apply={change} {...{ client, catalog, onCredential, setImporting }} />
      )}
      <Choice
        label="How long to keep the original event data"
        value={d.raw_retention || '7d'}
        options={['1d', '3d', '7d', '30d']}
        onChange={(raw_retention) => change({ raw_retention })}
      />
      {d.webhook ? (
        <Endpoint
          config={d.webhook}
          base={base}
          credentials={credentials}
          onChange={(patch) =>
            change({ webhook: { ...d.webhook!, ...patch }, method: patch.method ?? d.method })
          }
        />
      ) : (
        <>
          <div className={formRow}>
            <Choice
              label="Method"
              value={d.method}
              options={methods}
              onChange={(method) => change({ method })}
            />
            <label className="min-w-[min(100%,14rem)] flex-1">
              Request URL (http or https)
              <TextField.Root className="nodrag min-w-0"
                required
                type="url"
                pattern="https?://.+"
                placeholder="http://api.example.com/alerts or https://..."
                data-publish-field="request-url"
                value={d.url}
                onChange={(e) => change({ url: e.target.value })}
              />
            </label>
          </div>
          <div className={fieldGrid}>
            <Num
              label="Time between API requests (seconds)"
              value={d.interval_sec}
              min={1}
              onChange={(interval_sec) => change({ interval_sec })}
            />
            <Num
              label="Request timeout (seconds)"
              value={d.timeout_sec}
              onChange={(timeout_sec) => change({ timeout_sec })}
            />
            <Route proxies={proxies} value={d.proxy_ref} onChange={(proxy_ref) => change({ proxy_ref })} />
            <Choice
              label="Authentication"
              value={kind}
              options={['none', 'api_key', 'bearer', 'basic']}
              onChange={(kind) => change({ auth: { kind } })}
            />
            {kind !== 'none' && (
              <Credential
                items={credentials.filter((c) => c.kind === kind)}
                value={d.auth?.credential_ref}
                onChange={(credential_ref) => change({ auth: { ...d.auth, kind, credential_ref } })}
              />
            )}
            {kind === 'api_key' && (
              <label className={fieldLabel}>
                API key header
                <TextField.Root className="nodrag min-w-0"
                  value={d.auth?.header_name ?? ''}
                  placeholder="X-API-Key"
                  onChange={(e) => change({ auth: { ...d.auth, kind, header_name: e.target.value } })}
                />
              </label>
            )}
          </div>
          {d.query?.some((q) => q.credential_ref) && (
            <p className="rounded-md bg-amber-950 p-3 text-amber-200">
              Query credentials appear in the request URL and may be logged by proxies or the destination.
              Use a header when possible.
            </p>
          )}
          <Statuses
            label="Accepted HTTP status code"
            items={d.accepted_statuses}
            onChange={(accepted_statuses) => change({ accepted_statuses })}
          />
          <Pairs
            label="Header"
            items={d.headers}
            credentials={credentials}
            onChange={(headers) => change({ headers })}
          />
          <Pairs
            label="Query parameter"
            items={d.query}
            credentials={credentials}
            onChange={(query) => change({ query })}
          />
          {d.body === undefined ? (
            <div>
              <Add label="Request body" onClick={() => change({ body: {} })} />
            </div>
          ) : (
            <div className="rounded-lg border border-zinc-700 bg-zinc-950/50 p-3 grid min-w-0 content-start gap-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h3 className="font-semibold">Request body</h3>
                <Remove onClick={() => change({ body: undefined })} />
              </div>
              <Value label="Body" value={d.body} onChange={(body) => change({ body })} />
            </div>
          )}
        </>
      )}
    </>
  )
}
