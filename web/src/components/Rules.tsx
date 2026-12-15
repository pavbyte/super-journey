import type { Action, Condition, Trigger } from '../model'
import { CurlImport } from './CurlImport'
import { Credential, Route, type EditorProps } from './Request'
import { Add, Check, Choice, Num, Remove } from './Shared'
import { methods, replace, toggle } from './helpers'
import { Pairs, Properties, Statuses, Value } from './Values'

function nextID(prefix: string, items: { id: string }[]) {
  let i = 1
  while (items.some((x) => x.id === `${prefix}_${i}`)) i++
  return `${prefix}_${i}`
}

export function Actions({ draft, catalog, change, client, onCredential, setImporting }: EditorProps) {
  const actions = draft.actions ?? []
  const fields = draft.mapping?.fields?.map((f) => f.name).filter(Boolean) ?? []
  return (
    <>
      <p>
        Select a mapped field to add it to the request body. In a header or body value, replace
        {' '}<code>field_name</code> in <code>{'{{event.field_name}}'}</code> with the name you chose in step 2.
      </p>
      {actions.map((a, i) => {
        const patch = (p: Partial<Action>) => change({ actions: replace(actions, i, { ...a, ...p }) })
        return (
          <div className="nested stack" key={a.id}>
            <div className="row">
              <h3>HTTP action · {a.id}</h3>
              <Remove
                onClick={() =>
                  change({
                    actions: replace(actions, i),
                    triggers: draft.triggers?.map((t) => ({
                      ...t,
                      actions: t.actions?.filter((id) => id !== a.id) ?? [],
                    })),
                  })
                }
              />
            </div>
            <CurlImport target="action" apply={patch} {...{ client, catalog, onCredential, setImporting }} />
            <div className="line">
              <label>
                Name
                <input required value={a.name} onChange={(e) => patch({ name: e.target.value })} />
              </label>
              <Choice
                label="Method"
                value={a.method || 'POST'}
                options={methods}
                onChange={(method) => patch({ method })}
              />
              <label className="wide">
                Destination URL (http or https)
                <input
                  required
                  type="url"
                  pattern="https?://.+"
                  placeholder="http://... or https://..."
                  value={a.url}
                  onChange={(e) => patch({ url: e.target.value })}
                />
              </label>
            </div>
            <div className="grid">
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
              <label>
                Idempotency header
                <input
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
            <h3>Request body</h3>
            <Properties
              fields={fields}
              value={a.body ?? {}}
              onChange={(body) => patch({ body: Object.keys(body).length ? body : undefined })}
            />
          </div>
        )
      })}
      <div>
        <Add
          label="HTTP action"
          onClick={() =>
            change({
              actions: [
                ...actions,
                {
                  id: nextID('act', actions),
                  name: '',
                  url: '',
                  method: 'POST',
                  proxy_ref: 'direct',
                  timeout_seconds: 10,
                  max_attempts: 3,
                  idempotency_header: 'Idempotency-Key',
                },
              ],
            })
          }
        />
      </div>
    </>
  )
}

export function Triggers({ draft, change }: EditorProps) {
  const triggers = draft.triggers ?? []
  const fields = draft.mapping?.fields ?? []
  return (
    <>
      {triggers.map((t, i) => {
        const patch = (p: Partial<Trigger>) => change({ triggers: replace(triggers, i, { ...t, ...p }) })
        const conditions = t.conditions ?? []
        const ids = t.actions ?? []
        return (
          <div className="nested stack" key={t.id}>
            <div className="row">
              <h3>Trigger · {t.id}</h3>
              <Remove onClick={() => change({ triggers: replace(triggers, i) })} />
            </div>
            <div className="grid">
              <label>
                Name
                <input required value={t.name} onChange={(e) => patch({ name: e.target.value })} />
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
              <p className="warn">This trigger matches every record. Add a condition to limit when it runs.</p>
            )}
            {conditions.map((c, j) => {
              const set = (next?: Condition) => patch({ conditions: replace(conditions, j, next) })
              const op =
                ({ always: 'every', equals: 'eq', not_equals: 'neq' } as Record<string, string>)[c.op] ?? c.op
              return (
                <div className="line" key={j}>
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
                    <label>
                      Mapped field
                      <select required value={c.field} onChange={(e) => set({ ...c, field: e.target.value })}>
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
            <h3>Actions to run together when this trigger matches</h3>
            <div className="line">
              {draft.actions?.length ? (
                draft.actions.map((a) => (
                  <Check
                    key={a.id}
                    label={a.name || a.id}
                    checked={ids.includes(a.id)}
                    onChange={() => patch({ actions: toggle(ids, a.id) })}
                  />
                ))
              ) : (
                <p>Add an HTTP action in step 3, then select it here.</p>
              )}
            </div>
          </div>
        )
      })}
      <div>
        <Add
          label="Trigger"
          onClick={() =>
            change({
              triggers: [
                ...triggers,
                {
                  id: nextID('trg', triggers),
                  name: '',
                  match: 'all',
                  conditions: [],
                  fire_on_first_seen: false,
                  cooldown_seconds: 0,
                  execution_mode: 'parallel',
                  actions: [],
                },
              ],
            })
          }
        />
      </div>
    </>
  )
}
