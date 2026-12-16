import { fieldLabel, nativeControl, fieldGrid, formRow } from './layout'
import { TextField } from '@radix-ui/themes'
import type { Action, Condition, Field, Trigger } from '../model'
import { CurlImport } from './CurlImport'
import { Credential, Route, type EditorProps } from './Request'
import { Add, Check, Choice, Num, Remove } from './Shared'
import { methods, replace, toggle } from './helpers'
import { Pairs, Properties, Statuses, Value } from './Values'

type ActionProps = Pick<EditorProps, 'catalog' | 'client' | 'onCredential' | 'setImporting'> & {
  action: Action
  fields: string[]
  patch: (value: Partial<Action>) => void
}

export function ActionEditor({ action: a, fields, patch, ...props }: ActionProps) {
  const { client, catalog, onCredential, setImporting } = props
  return (
    <div className="grid min-w-0 content-start gap-4">
      <p>
        Select a mapped field to add it to the request body. Use
        {' '}<code>{'{{event.field_name}}'}</code> to insert a mapped value in a header or body.
      </p>
      <CurlImport target="action" apply={patch} {...{ client, catalog, onCredential, setImporting }} />
      <div className={formRow}>
        <label className={fieldLabel}>
          Name
          <TextField.Root className="nodrag min-w-0" required value={a.name} onChange={(e) => patch({ name: e.target.value })} />
        </label>
        <Choice
          label="Method"
          value={a.method || 'POST'}
          options={methods}
          onChange={(method) => patch({ method })}
        />
        <label className="min-w-[min(100%,14rem)] flex-1">
          Destination URL (http or https)
          <TextField.Root className="nodrag min-w-0"
            required
            type="url"
            pattern="https?://.+"
            placeholder="http://... or https://..."
            value={a.url}
            onChange={(e) => patch({ url: e.target.value })}
          />
        </label>
      </div>
      <div className={fieldGrid}>
        <Route
          proxies={catalog.proxies}
          value={a.proxy_ref}
          onChange={(proxy_ref) => patch({ proxy_ref })}
        />
        <Credential
          optional
          items={catalog.credentials.filter((c) => ['bearer', 'api_key', 'basic'].includes(c.kind))}
          value={a.credential_ref}
          onChange={(credential_ref) => patch({ credential_ref })}
        />
        <Num
          label="Timeout (s)"
          value={a.timeout_seconds}
          onChange={(timeout_seconds) => patch({ timeout_seconds })}
        />
        <Num
          label="Maximum delivery attempts"
          value={a.max_attempts}
          onChange={(max_attempts) => patch({ max_attempts })}
        />
        <label className={fieldLabel}>
          Idempotency header
          <TextField.Root className="nodrag min-w-0"
            value={a.idempotency_header ?? ''}
            onChange={(e) => patch({ idempotency_header: e.target.value })}
          />
        </label>
      </div>
      <Statuses
        label="HTTP status code for success"
        items={a.success_statuses}
        onChange={(success_statuses) => patch({ success_statuses })}
      />
      <Pairs
        label="Header"
        items={a.headers}
        credentials={catalog.credentials}
        onChange={(headers) => patch({ headers })}
      />
      <h3 className="font-semibold">Request body</h3>
      <Properties
        fields={fields}
        value={a.body ?? {}}
        onChange={(body) => patch({ body: Object.keys(body).length ? body : undefined })}
      />
    </div>
  )
}

type TriggerProps = {
  trigger: Trigger
  fields: Field[]
  actions: Action[]
  patch: (value: Partial<Trigger>) => void
}

export function TriggerEditor({ trigger: t, fields, actions, patch }: TriggerProps) {
  const conditions = t.conditions ?? []
  const ids = t.actions ?? []
  return (
    <div className="grid min-w-0 content-start gap-4">
      <div className={fieldGrid}>
        <label className={fieldLabel}>
          Name
          <TextField.Root className="nodrag min-w-0" required value={t.name} onChange={(e) => patch({ name: e.target.value })} />
        </label>
        <Choice
          label="When to run actions"
          value={t.match || 'all'}
          options={['all', 'any']}
          onChange={(match) => patch({ match })}
        />
        <Num
          label="Wait between runs (seconds)"
          value={t.cooldown_seconds}
          min={0}
          onChange={(cooldown_seconds) => patch({ cooldown_seconds })}
        />
        <Check
          label="Allow actions on the first record for an entity key"
          checked={t.fire_on_first_seen}
          onChange={(fire_on_first_seen) => patch({ fire_on_first_seen })}
        />
      </div>
      {!conditions.length && (
        <p className="rounded-md bg-amber-950 p-3 text-amber-200">This trigger matches every record. Add a condition to limit when it runs.</p>
      )}
      {conditions.map((c, j) => {
        const set = (next?: Condition) => patch({ conditions: replace(conditions, j, next) })
        const op =
          ({ always: 'every', equals: 'eq', not_equals: 'neq' } as Record<string, string>)[c.op] ?? c.op
        return (
          <div className={formRow} key={j}>
            <Choice
              label="Condition type"
              value={op}
              options={[
                'eq',
                'neq',
                'contains',
                'gt',
                'gte',
                'lt',
                'lte',
                'exists',
                'changed',
                'changed_to',
                'transition',
                'new_entity',
                'every',
              ]}
              onChange={(op) => {
                const operands =
                  op === 'transition'
                    ? { from: '', to: '' }
                    : ['every', 'new_entity', 'exists', 'changed'].includes(op)
                      ? {}
                      : { value: '' }
                set({ field: c.field, op, ...operands })
              }}
            />
            {!['every', 'new_entity'].includes(op) && (
              <label className={fieldLabel}>
                Mapped field
                <select className={nativeControl} required data-publish-field={`condition-field-${j}`} value={c.field} onChange={(e) => set({ ...c, field: e.target.value })}>
                  <option value="">Choose field</option>
                  {fields.map((f) => (
                    <option key={f.name}>{f.name}</option>
                  ))}
                </select>
              </label>
            )}
            {op === 'transition' ? (
              <>
                <Value
                  label="From"
                  value={c.from ?? c.value}
                  onChange={(from) => set({ ...c, from })}
                />
                <Value label="To" value={c.to} onChange={(to) => set({ ...c, to })} />
              </>
            ) : (
              !['every', 'new_entity', 'changed', 'exists'].includes(op) && (
                <Value label="Compare with" value={c.value} onChange={(value) => set({ ...c, value })} />
              )
            )}
            <Remove onClick={() => set()} />
          </div>
        )
      })}
      <div>
        <Add
          label="Condition"
          onClick={() =>
            patch({
              conditions: [...conditions, { field: fields[0]?.name ?? '', op: 'eq', value: '' }],
            })
          }
        />
      </div>
      <h3 className="font-semibold">Actions to run together when this trigger matches</h3>
      <div className={formRow} data-publish-field="trigger-actions" tabIndex={-1}>
        {actions.length ? (
          actions.map((a) => (
            <Check
              key={a.id}
              label={a.name || a.id}
              checked={ids.includes(a.id)}
              onChange={() => patch({ actions: toggle(ids, a.id) })}
            />
          ))
        ) : (
          <p>Add an HTTP action to the canvas, then select it here.</p>
        )}
      </div>
    </div>
  )
}
