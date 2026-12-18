import { TextInput } from '@mantine/core'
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

export function MappingEditor({ draft, change, sample, setSample, client, sourceID, readOnly }: Props) {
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
      {readOnly ? <p>{m.fields.length} mapped fields</p> : <>
      <p>
        Skip this step to receive events without running actions. To use triggers, choose the fields to
        keep and mark an identifier, such as an order ID, as the entity key. This tells Ingestra which records belong together.
      </p>
      <label>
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
        <div className="line">
          <button
            className="ghost"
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
          </button>
          {sample && !sample.status && (
            <button
              type="button"
              disabled={busy}
              className="ghost"
              onClick={() =>
                run(async () => {
                  const saved = await client.capture(sourceID, sample.body)
                  return `Sample saved until ${new Date(saved.expires_at).toLocaleString()}.`
                })
              }
            >
              Store sample for 1 hour
            </button>
          )}
        </div>
      )}
      {sample && (
        <div className="nested stack">
          <h3>{sample.status ? `HTTP ${sample.status} · ${sample.duration_ms} ms` : 'Sample payload'}</h3>
          {sample.warning && <p className="warn">{sample.warning}</p>}
          {sample.truncated && <p className="warn">This sample contains only part of the response. Some fields may be missing.</p>}
          <p>If the sample contains a list, select the list first. Then select each field you want to use.</p>
          <div className="treebox">
            <JsonTree data={sample.body} onSelect={pick} />
          </div>
          {error && <p role="alert">{error}</p>}
        </div>
      )}
      </>}
      {draft.mapping && (
        <>
          <p>
            Remove sensitive data before sending it to Ingestra. Rules may store field values even if you
            turn on masking or turn off persistence.
          </p>
          <div className="line">
            <label>
              Path to records in the JSON
              <TextInput
                value={m.record_selector}
                onChange={(e) => update({ ...m, record_selector: e.target.value })}
                placeholder="$.data.alerts[*]"
              />
            </label>
            <button className="ghost" type="button" onClick={() => update(undefined)}>
              Clear mapping
            </button>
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
              <div className="nested stack" key={i}>
                <div className="line">
                  <label>
                    JSON field path
                    <TextInput
                      required
                      value={f.path}
                      placeholder="$.id"
                      onChange={(e) => patch({ path: e.target.value })}
                    />
                  </label>
                  <label>
                    Field name for rules and actions
                    <TextInput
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
                <div className="line">
                  <Check
                    label="Entity key"
                    checked={m.entity_key.includes(f.name)}
                    onChange={() => update({ ...m, entity_key: toggle(m.entity_key, f.name) })}
                  />
                  <Check label="Required" checked={f.required} onChange={(required) => patch({ required })} />
                  <Check label="Persist value to track changes" checked={f.persist} onChange={(persist) => patch({ persist })} />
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
      {!readOnly && <div>
        <Add
          label="Mapped field"
          onClick={() =>
            update({
              ...m,
              fields: [...m.fields, { name: '', path: '', type: 'string', persist: false, required: false }],
            })
          }
        />
      </div>}
      {!readOnly && feedback}
      {!readOnly && sample && m.fields.length > 0 && (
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
                  <h3>Previous field values</h3>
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
            <button
              type="button"
              className="ghost"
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
            </button>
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
              <pre>{JSON.stringify(preview.Records, null, 2)}</pre>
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
