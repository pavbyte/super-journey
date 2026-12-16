import { TextField, Button } from '@radix-ui/themes'
import { fieldLabel, nativeControl, fieldGrid, formRow } from './layout'
import { useState } from 'react'
import type { Client } from '../api'
import { binding, type Infra } from '../model'
import { Badge, Check } from './Shared'
import { useTask } from './helpers'

export function Infrastructure({
  client,
  infra,
  refresh,
}: {
  client: Client
  infra: Infra
  refresh: () => void
}) {
  const [mode, setMode] = useState(infra.mode)
  const [sasl, setSasl] = useState(false)
  const [tested, setTested] = useState(false)
  const [confirmed, setConfirmed] = useState(false)
  const { busy, feedback, run, clear } = useTask()
  const byo = mode === 'byo'
  const switching = mode !== infra.mode
  return (
    <form
      className="grid gap-4 rounded-xl border border-zinc-700 bg-zinc-900 p-5"
      autoComplete="off"
      onChange={(e) => {
        if (e.target instanceof HTMLInputElement && e.target.name === 'confirm') return
        setTested(false)
        setConfirmed(false)
        clear()
      }}
      onSubmit={(e) => {
        e.preventDefault()
        const form = e.currentTarget
        const apply = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('value') === 'apply'
        const data = new FormData(form)
        run(async () => {
          const config = binding(mode, data)
          if (apply && (!tested || !confirmed))
            throw Error('Select “Test connection”, then confirm that existing data will stay where it is.')
          if (!apply) {
            setTested(false)
            setConfirmed(false)
          }
          try {
            const result = await client.connect(apply ? 'apply' : 'test', config)
            if (!result.ok) throw Error('Connection failed.')
          } catch {
            refresh()
            throw Error(
              apply
                ? 'Could not change storage. Check permissions and connection details, pause active sources and wait for pending deliveries to finish.'
                : 'Connection failed. Check both endpoints, credentials and TLS settings.',
            )
          }
          if (!apply) {
            setTested(true)
            return switching || byo ? 'Connection successful. Confirm the change below to switch storage.' : 'Connection successful. Your default storage is available.'
          }
          form.reset()
          setSasl(false)
          setConfirmed(false)
          setTested(false)
          refresh()
          return 'Storage settings saved. The form has been cleared. Wait for the status to show “Ready” before publishing.'
        })
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">{infra.mode === 'platform' ? 'Current storage: Ingestra defaults' : 'Current storage: your Postgres and Kafka'}</h2>
        <Badge status={infra.status} />
      </div>
      <p>
        Last checked:{' '}
        {infra.last_checked_at ? new Date(infra.last_checked_at).toLocaleString() : 'Not yet checked'} · Topic
        prefix: <code>{infra.topic_prefix || '—'}</code>
      </p>
      <fieldset className="grid min-w-0 content-start gap-4" disabled={busy}>
        <div className={fieldGrid}>
          {(['platform', 'byo'] as const).map((m) => (
            <label key={m} className="flex items-center gap-2 rounded-lg border border-zinc-700 p-3 has-[:checked]:border-neutral-400">
              <input className="nodrag size-4 accent-neutral-400" type="radio" name="mode" checked={mode === m} onChange={() => setMode(m)} />
              {m === 'platform' ? 'Use default storage' : 'Connect my own Postgres and Kafka'}
            </label>
          ))}
        </div>
        {byo && (
          <>
            <p>
              To change an existing connection, enter all its details again. Ingestra doesn’t display saved credentials.
            </p>
            <h3 className="font-semibold">Postgres</h3>
            <div className={fieldGrid}>
              <label className={fieldLabel}>
                Host
                <TextField.Root className="nodrag min-w-0" name="pg_host" required placeholder="db.example.com" pattern="\S+" />
              </label>
              <label className={fieldLabel}>
                Port
                <TextField.Root className="nodrag min-w-0" name="pg_port" type="number" required defaultValue="5432" min="1" max="65535" />
              </label>
              <label className={fieldLabel}>
                Database
                <TextField.Root className="nodrag min-w-0" name="pg_database" required />
              </label>
              <label className={fieldLabel}>
                User
                <TextField.Root className="nodrag min-w-0" name="pg_user" required />
              </label>
              <label className={fieldLabel}>
                Password
                <TextField.Root className="nodrag min-w-0" name="pg_password" type="password" autoComplete="new-password" required />
              </label>
              <label className="flex items-center gap-2">
                <input className="nodrag size-4 accent-neutral-400" name="pg_tls" type="checkbox" defaultChecked />
                Postgres TLS
              </label>
            </div>
            <h3 className="font-semibold">Kafka</h3>
            <label className={fieldLabel}>
              Bootstrap brokers · comma or newline separated
              <textarea className={nativeControl} name="brokers" required placeholder="broker-1:9092, broker-2:9092" />
            </label>
            <div className={fieldGrid}>
              <label className={fieldLabel}>
                Base topic prefix
                <TextField.Root className="nodrag min-w-0"
                  name="topic_prefix"
                  required
                  pattern="[A-Za-z0-9_\-][A-Za-z0-9._\-]{0,127}"
                  defaultValue={infra.topic_prefix?.replace(/\.[0-9a-f]{64}\.$/, '.') || 'ingestra.'}
                />
              </label>
              <label className="flex items-center gap-2">
                <input className="nodrag size-4 accent-neutral-400" name="kafka_tls" type="checkbox" defaultChecked />
                Kafka TLS
              </label>
              <Check label="Use SASL" checked={sasl} onChange={setSasl} />
            </div>
            {sasl && (
              <div className={fieldGrid}>
                <label className={fieldLabel}>
                  SASL user
                  <TextField.Root className="nodrag min-w-0" name="sasl_user" required />
                </label>
                <label className={fieldLabel}>
                  SASL password
                  <TextField.Root className="nodrag min-w-0" name="sasl_password" type="password" autoComplete="new-password" required />
                </label>
              </div>
            )}
            <p>
              Use 1–32 host:port addresses. TLS is required outside development. Ingestra adds a project
              identifier to the base topic prefix.
            </p>
            <label className={fieldLabel}>
              CA certificate · optional
              <textarea className={nativeControl} name="ca_cert" spellCheck={false} placeholder="PEM certificate" />
            </label>
          </>
        )}
        <p className="rounded-md bg-amber-950 p-3 text-amber-200">
          Before switching storage, pause all active sources and wait for pending deliveries to finish.
          Existing data and source settings won’t move. Connecting your own database runs migrations that change its Postgres schema.
        </p>
        {feedback}
        {(switching || byo) && tested && (
          <label className="flex items-center gap-2">
            <input className="nodrag size-4 accent-neutral-400"
              type="checkbox"
              name="confirm"
              checked={confirmed}
              onChange={(e) => setConfirmed(e.target.checked)}
            />
            I understand that existing data and settings will stay in the previous storage.
          </label>
        )}
        <div className={formRow}>
          <Button variant="soft" size="2" color="gray" type="submit" className="nodrag" value="test">
            Test connection
          </Button>
          {(switching || byo) && (
            <Button variant="solid" size="2" type="submit" className="nodrag" value="apply" disabled={!tested || !confirmed}>
              {byo ? 'Connect and update database schema' : 'Switch to default storage'}
            </Button>
          )}
        </div>
      </fieldset>
    </form>
  )
}
