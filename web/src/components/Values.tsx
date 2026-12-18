import { NativeSelect, TextInput } from '@mantine/core'
import { Add, Choice, Num, Options, Remove } from './Shared'
import { replace } from './helpers'
import type { KV, Resource } from '../model'

type ObjectValue = Record<string, unknown>
const defaults: ObjectValue = { string: '', number: 0, boolean: true, null: null, object: {}, array: [] }

// Keep nested values typed: a numeric comparison must not become a string
// and a whole-field template must survive a draft round trip unchanged.
export function Value({
  label,
  value,
  onChange,
}: {
  label: string
  value: unknown
  onChange: (v: unknown) => void
}) {
  const type = value === null ? 'null' : Array.isArray(value) ? 'array' : typeof (value ?? '')
  return (
    <div className="stack compact">
      <div className="line">
        <Choice
          label={`${label} type`}
          options={Object.keys(defaults)}
          value={type}
          onChange={(t) => onChange(defaults[t])}
        />
        {type === 'string' && (
          <label>
            {label}
            <TextInput value={String(value ?? '')} onChange={(e) => onChange(e.target.value)} />
          </label>
        )}
        {type === 'boolean' && (
          <Choice
            label={label}
            options={['true', 'false']}
            value={String(value)}
            onChange={(v) => onChange(v === 'true')}
          />
        )}
        {type === 'number' && (
          <label>
            {label}
            <TextInput
              type="number"
              step="any"
              required
              value={Number.isNaN(value) ? '' : Number(value)}
              onChange={(e) => onChange(e.target.valueAsNumber)}
            />
          </label>
        )}
      </div>
      {type === 'object' && <Properties value={value as ObjectValue} onChange={onChange} />}
      {Array.isArray(value) && (
        <div className="nested stack">
          {value.map((v, i) => (
            <div className="line" key={i}>
              <Value
                label={`Item ${i + 1}`}
                value={v}
                onChange={(next) => onChange(replace(value, i, next))}
              />
              <Remove onClick={() => onChange(replace(value, i))} />
            </div>
          ))}
          <div>
            <Add label="Item" onClick={() => onChange([...value, ''])} />
          </div>
        </div>
      )}
    </div>
  )
}
export function Properties({
  value,
  onChange,
  fields = [],
}: {
  value: ObjectValue
  onChange: (v: ObjectValue) => void
  fields?: string[]
}) {
  const entries = Object.entries(value)
  const update = (i: number, pair?: [string, unknown]) =>
    onChange(Object.fromEntries(replace(entries, i, pair)))
  return (
    <div className="stack nested">
      {entries.map(([k, v], i) => (
        <div key={i} className="line">
          <label>
            Key
            <TextInput
              required
              value={k}
              onChange={(e) => {
                const key = e.target.value
                if (!Object.hasOwn(value, key)) update(i, [key, v])
              }}
            />
          </label>
          <Value label="Value" value={v} onChange={(n) => update(i, [k, n])} />
          <Remove onClick={() => update(i)} />
        </div>
      ))}
      <div className="line">
        <button
          type="button"
          className="ghost"
          disabled={Object.hasOwn(value, '')}
          onClick={() => onChange({ ...value, '': '' })}
        >
          + Property
        </button>
        {fields.map((name) => (
          <button
            className="link"
            type="button"
            key={name}
            disabled={Object.hasOwn(value, name)}
            onClick={() => onChange({ ...value, [name]: `{{event.${name}}}` })}
          >
            + {name}
          </button>
        ))}
      </div>
    </div>
  )
}
export function Pairs({
  label,
  items = [],
  credentials,
  onChange,
}: {
  label: string
  items?: KV[]
  credentials: Resource[]
  onChange: (items: KV[]) => void
}) {
  return (
    <div className="stack compact">
      {items.map((pair, i) => {
        const patch = (p: Partial<KV>) => onChange(replace(items, i, { ...pair, ...p }))
        return (
          <div key={i} className="line">
            <label>
              {label} name
              <TextInput required value={pair.key} onChange={(e) => patch({ key: e.target.value })} />
            </label>
            <label>
              Credential
              <NativeSelect
                value={pair.credential_ref ?? ''}
                onChange={(e) => patch({ credential_ref: e.target.value || undefined, value: '' })}
              >
                <option value="">Literal value</option>
                <Options items={credentials.filter((c) => c.kind !== 'basic')} value={pair.credential_ref} />
              </NativeSelect>
            </label>
            {!pair.credential_ref && (
              <label>
                Value
                <TextInput
                  value={pair.value}
                  onChange={(e) => patch({ value: e.target.value })}
                  placeholder="Non-secret value"
                />
              </label>
            )}
            <Remove onClick={() => onChange(replace(items, i))} />
          </div>
        )
      })}
      <div>
        <Add label={label} onClick={() => onChange([...items, { key: '', value: '' }])} />
      </div>
    </div>
  )
}
export function Statuses({
  label,
  items = [],
  onChange,
}: {
  label: string
  items?: number[]
  onChange: (items: number[]) => void
}) {
  return (
    <div className="line">
      {items.map((status, i) => (
        <div className="line" key={i}>
          <Num
            label={label}
            value={status}
            min={100}
            max={599}
            onChange={(n) => onChange(replace(items, i, n))}
          />
          <Remove onClick={() => onChange(replace(items, i))} />
        </div>
      ))}
      <Add label={label} onClick={() => onChange([...items, 200])} />
    </div>
  )
}
