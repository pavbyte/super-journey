import { TextField, Button } from '@radix-ui/themes'
import { fieldLabel, formRow } from './layout'
import { useState } from 'react'
import { JsonTree } from '../JsonTree'
import type { Client, Match, Preview } from '../api'
import { fieldFromPath, type Field, type Mapping, type Sample } from '../model'
import type { EditorProps } from './Request'
import { Add, Check, Choice, Remove } from './Shared'
import { replace, toggle, useTask } from './helpers'
import { Properties, Value } from './Values'

type Props = EditorProps & {
  sample?: Sample
  setSample: (s: Sample) => void
  client: Client
  sourceID?: string
}

export function MappingEditor({ draft, change, sample, setSample, client, sourceID }: Props) {
  const m: Mapping = {
    record_selector: draft.mapping?.record_selector || '$',
    fields: draft.mapping?.fields ?? [],
    entity_key: draft.mapping?.entity_key ?? [],
  }
  const { run, busy, feedback } = useTask()
  const [preview, setPreview] = useState<Preview>()
  const [matches, setMatches] = useState<Match[]>()
  const [snapshot, setSnapshot] = useState<{ sample: Sample; draft: typeof draft }>()
  const [old, setOld] = useState<Record<string, unknown>>({})
  const [first, setFirst] = useState(true)
  const [error, setError] = useState('')
  const current = snapshot?.sample === sample && snapshot?.draft === draft
  function update(mapping?: Mapping) {
    setError('')
    setPreview(undefined)
    setMatches(undefined)
    change({ mapping })
  }
  function pick(path: string, value: unknown) {
    if (Array.isArray(value)) {
      update({ ...m, record_selector: path + '[*]' })
      return
    }
    try {
      update(fieldFromPath(path, value, m))
    } catch (e) {
      setError((e as Error).message)
    }
  }
  return (
    <>
      <p>
        Mapping is optional when receiving events without actions. To use triggers, choose the fields to
        keep and mark an identifier, such as an order ID, as the entity key. This tells Ingestra which records belong together.
      </p>
      <label className={fieldLabel}>
        Upload sample JSON to choose fields without sending deliveries
        <input
          type="file"
          accept=".json,application/json"
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file)
              run(async () => {
                if (file.size > 2 ** 20) throw Error('Choose a sample under 1 MiB.')
                setSample({ body: JSON.parse(await file.text()) })
                setPreview(undefined)
                setMatches(undefined)
              })
          }}
        />
      </label>
      {sourceID && (
        <div className={formRow}>
          <Button variant="soft" size="2" color="gray"
            className="nodrag"
            type="button"
            disabled={busy}
            onClick={() =>
              run(async () => {
                const result = await client.samples(sourceID)
                const saved = result.samples?.[0]
                if (!saved) throw Error('No saved sample is available. Upload a JSON file or run a new API test.')
                setSample({ body: saved.payload })
                return `Loaded sample from ${new Date(saved.created_at).toLocaleString()}.`
              })
            }
          >
            Load latest sample
          </Button>
          {sample && !sample.status && (
            <Button variant="soft" size="2" color="gray"
              type="button"
              disabled={busy}
              className="nodrag"
              onClick={() =>
                run(async () => {
                  const saved = await client.capture(sourceID, sample.body)
                  return `Sample saved until ${new Date(saved.expires_at).toLocaleString()}.`
                })
              }
            >
              Store sample for 1 hour
            </Button>
          )}
        </div>
      )}
      {sample && (
        <div className="rounded-lg border border-zinc-700 bg-zinc-950/50 p-3 grid min-w-0 content-start gap-4">
          <h3 className="font-semibold">{sample.status ? `HTTP ${sample.status} · ${sample.duration_ms} ms` : 'Sample payload'}</h3>
          {sample.warning && <p className="rounded-md bg-amber-950 p-3 text-amber-200">{sample.warning}</p>}
          {sample.truncated && <p className="rounded-md bg-amber-950 p-3 text-amber-200">This sample contains only part of the response. Some fields may be missing.</p>}
          <p>If the sample contains a list, select the list first. Then select each field you want to use.</p>
          <div className="max-h-72 overflow-auto rounded bg-zinc-950 p-2">
            <JsonTree data={sample.body} onSelect={pick} />
          </div>
          {error && <p role="alert">{error}</p>}
        </div>
      )}
      {draft.mapping && (
        <>
          <p>
            Remove sensitive data before sending it to Ingestra. Rules may store field values even if you
            turn on masking or turn off persistence.
          </p>
          <div className={formRow}>
            <label className={fieldLabel}>
              Path to records in the JSON
              <TextField.Root className="nodrag min-w-0"
                value={m.record_selector}
                onChange={(e) => update({ ...m, record_selector: e.target.value })}
                placeholder="$.data.alerts[*]"
              />
            </label>
            <Button variant="soft" size="2" color="gray" className="nodrag" type="button" onClick={() => update(undefined)}>
              Clear mapping
            </Button>
          </div>
          {m.fields.map((f, i) => {
            function patch(value?: Partial<Field>) {
              const fields = replace(m.fields, i, value ? { ...f, ...value } : undefined)
              const entity_key = !value
                ? m.entity_key.filter((k) => k !== f.name)
                : m.entity_key.map((k) => (k === f.name ? (value.name ?? k) : k))
              update({ ...m, fields, entity_key })
            }
            return (
              <div className="rounded-lg border border-zinc-700 bg-zinc-950/50 p-3 grid min-w-0 content-start gap-4" key={i}>
                <div className={formRow}>
                  <label className={fieldLabel}>
                    JSON field path
                    <TextField.Root className="nodrag min-w-0"
                      data-publish-field={`field-path-${i}`}
                      required
                      value={f.path}
                      placeholder="$.id"
                      onChange={(e) => patch({ path: e.target.value })}
                    />
                  </label>
                  <label className={fieldLabel}>
                    Field name for rules and actions
                    <TextField.Root className="nodrag min-w-0"
                      data-publish-field={`field-name-${i}`}
                      required
                      value={f.name}
                      pattern="[A-Za-z0-9_]+"
                      onChange={(e) => patch({ name: e.target.value })}
                    />
                  </label>
                  <Choice
                    label="Type"
                    value={f.type || 'string'}
                    options={['string', 'integer', 'number', 'boolean', 'timestamp', 'json']}
                    onChange={(type) => patch({ type })}
                  />
                  <Remove onClick={() => patch()} />
                </div>
                <div className={formRow}>
                  <Check
                    label="Entity key"
                    field="entity-key"
                    checked={m.entity_key.includes(f.name)}
                    onChange={() => update({ ...m, entity_key: toggle(m.entity_key, f.name) })}
                  />
                  <Check label="Required" checked={f.required} onChange={(required) => patch({ required })} />
                  <Check label="Persist value to track changes" field={`persist-${i}`} checked={f.persist} onChange={(persist) => patch({ persist })} />
                  <Check label="Mask value" checked={f.mask} onChange={(mask) => patch({ mask })} />
                  <Check
                    label="Default value"
                    checked={f.default !== undefined}
                    onChange={(on) => patch({ default: on ? '' : undefined })}
                  />
                </div>
                {f.default !== undefined && (
                  <Value label="Default" value={f.default} onChange={(v) => patch({ default: v })} />
                )}
              </div>
            )
          })}
        </>
      )}
      <div data-publish-field="add-field">
        <Add
          label="Mapped field"
          onClick={() =>
            update({
              ...m,
              fields: [...m.fields, { name: '', path: '', type: 'string', persist: false, required: false }],
            })
          }
        />
      </div>
      {feedback}
      {sample && m.fields.length > 0 && (
        <>
          {!!draft.triggers?.length && (
            <>
              <Check
                label="Preview as the first record for this entity key"
                checked={first}
                onChange={(v) => {
                  setFirst(v)
                  setMatches(undefined)
                }}
              />
              {!first && (
                <>
                  <h3 className="font-semibold">Previous field values</h3>
                  <Properties
                    value={old}
                    onChange={(v) => {
                      setOld(v)
                      setMatches(undefined)
                    }}
                  />
                </>
              )}
            </>
          )}
          <div>
            <Button variant="ghost" color="gray"
              type="button"
              disabled={busy || !sourceID}
              onClick={() =>
                run(async () => {
                  if (!sourceID) return
                  setPreview(undefined)
                  setMatches(undefined)
                  setSnapshot({ draft, sample })
                  const result = await client.preview(sourceID, sample.body, m)
                  setPreview(result)
                  if (result.Records?.length && draft.triggers?.length) {
                    setMatches(
                      (
                        await client.evaluate(
                          sourceID,
                          result.Records[0],
                          first ? {} : old,
                          first,
                          draft.triggers,
                        )
                      ).results,
                    )
                  }
                })
              }
            >
              Preview mapping & triggers
            </Button>
          </div>
          {!sourceID && <p>Save the draft to preview mapped fields and see which triggers match.</p>}
          {current && preview && (
            <div>
              <p>
                {preview.Records.length} mapped records
                {matches ? ' · triggers evaluated on the first record only' : ''}
              </p>
              {preview.Errors?.map((e) => (
                <p key={e.index} role="alert">
                  Record {e.index + 1} · {e.field}: {e.message}
                </p>
              ))}
              <pre className="max-h-96 overflow-auto rounded bg-zinc-950 p-3 text-xs">{JSON.stringify(preview.Records, null, 2)}</pre>
              {matches?.map((r) => (
                <p key={r.TriggerID}>
                  {r.TriggerID} · {r.Matched ? 'Matched' : 'Not matched'} · {r.Reason}
                </p>
              ))}
            </div>
          )}
        </>
      )}
    </>
  )
}
