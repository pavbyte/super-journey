import { TextField, Button } from '@radix-ui/themes'
import { fieldLabel, nativeControl, formRow } from './layout'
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
    <div className="grid min-w-0 content-start gap-4 gap-2">
      <div className={formRow}>
        <Choice
          label={`${label} type`}
          options={Object.keys(defaults)}
          value={type}
          onChange={(t) => onChange(defaults[t])}
        />
        {type === 'string' && (
          <label className={fieldLabel}>
            {label}
            <TextField.Root className="nodrag min-w-0" value={String(value ?? '')} onChange={(e) => onChange(e.target.value)} />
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
          <label className={fieldLabel}>
            {label}
            <TextField.Root className="nodrag min-w-0"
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
        <div className="rounded-lg border border-zinc-700 bg-zinc-950/50 p-3 grid min-w-0 content-start gap-4">
          {value.map((v, i) => (
            <div className={formRow} key={i}>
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
    <div className="grid min-w-0 content-start gap-4 rounded-lg border border-zinc-700 bg-zinc-950/50 p-3">
      {entries.map(([k, v], i) => (
        <div key={i} className={formRow}>
          <label className={fieldLabel}>
            Key
            <TextField.Root className="nodrag min-w-0"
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
      <div className={formRow}>
        <Button variant="soft" size="2" color="gray"
          type="button"
          className="nodrag"
          disabled={Object.hasOwn(value, '')}
          onClick={() => onChange({ ...value, '': '' })}
        >
          + Property
        </Button>
        {fields.map((name) => (
          <Button variant="ghost" color="gray"
            type="button"
            key={name}
            disabled={Object.hasOwn(value, name)}
            onClick={() => onChange({ ...value, [name]: `{{event.${name}}}` })}
          >
            + {name}
          </Button>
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
    <div className="grid min-w-0 content-start gap-4 gap-2">
      {items.map((pair, i) => {
        const patch = (p: Partial<KV>) => onChange(replace(items, i, { ...pair, ...p }))
        return (
          <div key={i} className={formRow}>
            <label className={fieldLabel}>
              {label} name
              <TextField.Root className="nodrag min-w-0" required value={pair.key} onChange={(e) => patch({ key: e.target.value })} />
            </label>
            <label className={fieldLabel}>
              Credential
              <select className={nativeControl}
                value={pair.credential_ref ?? ''}
                onChange={(e) => patch({ credential_ref: e.target.value || undefined, value: '' })}
              >
                <option value="">Literal value</option>
                <Options items={credentials.filter((c) => c.kind !== 'basic')} value={pair.credential_ref} />
              </select>
            </label>
            {!pair.credential_ref && (
              <label className={fieldLabel}>
                Value
                <TextField.Root className="nodrag min-w-0"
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
    <div className={formRow}>
      {items.map((status, i) => (
        <div className={formRow} key={i}>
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
