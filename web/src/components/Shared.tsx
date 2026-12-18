import { NativeSelect, TextInput } from '@mantine/core'
import { useId, useRef, useState, type ReactNode } from 'react'
import type { Resource } from '../model'

export function Badge({ status }: { status: string }) {
  const tone = ['ready', 'enabled', 'active', 'succeeded', 'mapped', 'accepted'].includes(status)
    ? 'green'
    : /failed|error|dead_letter/.test(status)
      ? 'red'
      : /pending|retry|processing|provisioning/.test(status) ? 'amber' : ''
  return <span className={'badge ' + tone}>{status.replaceAll('_', ' ')}</span>
}

export function DangerAction({ action, subject, message, disabled, onConfirm }: {
  action: string
  subject: string
  message: string
  disabled: boolean
  onConfirm: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const id = useId()
  return (
    <>
      <button type="button" className="danger" aria-label={`${action} ${subject}`} disabled={disabled}
        aria-haspopup="dialog" onClick={() => dialog.current?.showModal()}>
        {action}
      </button>
      <dialog ref={dialog} className="confirmation" aria-labelledby={id} aria-describedby={id + '-message'}>
        <h2 id={id}>{action} “{subject}”?</h2>
        <p id={id + '-message'}>{message}</p>
        <div className="line">
          <button type="button" className="ghost" onClick={() => dialog.current?.close()}>Cancel</button>
          <button type="button" className="danger" disabled={disabled} onClick={() => {
            dialog.current?.close()
            onConfirm()
          }}>{action}</button>
        </div>
      </dialog>
    </>
  )
}

export function Table({
  columns,
  rows,
  empty,
  mono = [],
  search,
}: {
  columns: string[]
  rows: { id: string; status: string; name?: string; cells: ReactNode[] }[]
  empty: string
  mono?: number[]
  search?: string
}) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('')
  const term = query.trim().toLowerCase()
  const statuses = new Set(rows.map(row => row.status))
  if (filter) statuses.add(filter)
  const visible = search ? rows.filter(row =>
    (!filter || row.status === filter) &&
    (!term || [row.name, row.status, ...row.cells].some(value =>
      typeof value === 'string' && value.toLowerCase().includes(term)))
  ) : rows
  return rows.length || (search && (query || filter)) ? (
    <>
    {search && (
      <div className="tools">
        <label className="search">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
            <circle cx="10" cy="10" r="7" /><path d="m15 15 6 6" />
          </svg>
          <TextInput type="search" aria-label={search} placeholder={search} value={query} onChange={e => setQuery(e.target.value)} />
        </label>
        <NativeSelect aria-label="Filter by status" value={filter} onChange={e => setFilter(e.target.value)}>
          <option value="">All statuses</option>
          {[...statuses].sort().map(s => <option key={s} value={s}>{s.replaceAll('_', ' ')}</option>)}
        </NativeSelect>
        <span role="status">{visible.length} of {rows.length}</span>
      </div>
    )}
    {visible.length ? (
    <div className="table-wrap">
      <div className="scroll" tabIndex={0} aria-label={columns.join(', ')} role="region">
        <table>
          <thead>
            <tr>
              {columns.map((k) => (
                <th scope="col" key={k}>{k}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {visible.map(row => (
              <tr key={row.id}>
                {row.cells.map((value, j) => (
                  <td key={j} data-label={columns[j]} className={mono.includes(j) ? 'mono' : undefined}>
                    {value}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
    ) : (
      <div className="empty">
        <strong>No results match your search and filters.</strong>
        <button className="link" onClick={() => { setQuery(''); setFilter('') }}>Clear filters</button>
      </div>
    )}
    </>
  ) : (
    <p className="empty">
      {empty}
    </p>
  )
}

export function Options({ items, value }: { items: Resource[]; value?: string }) {
  const enabled = items.filter((x) => x.enabled)
  return (
    <>
      {value && value !== 'direct' && !enabled.some((x) => x.id === value) && (
        <option disabled value={value}>
          Unavailable · {value}
        </option>
      )}
      {enabled.map((item) => (
        <option key={item.id} value={item.id}>
          {item.name} · {item.kind}
        </option>
      ))}
    </>
  )
}

const optionLabels: Record<string, string> = {
  api_key: 'API key', bearer: 'Bearer token', basic: 'Basic authentication', header: 'Custom header',
  hmac_sha256: 'HMAC-SHA256 signature', none: 'None',
  '1d': '1 day', '3d': '3 days', '7d': '7 days', '30d': '30 days',
  all: 'All conditions must match', any: 'At least one condition must match',
  eq: 'Equals', neq: 'Does not equal', gt: 'Greater than', gte: 'Greater than or equal to',
  lt: 'Less than', lte: 'Less than or equal to', contains: 'Contains', exists: 'Has a value',
  changed: 'Value changed', changed_to: 'Value changed to', transition: 'Value changed from … to …',
  new_entity: 'First record for this entity key', every: 'Every record',
  string: 'Text', boolean: 'True or false', json: 'JSON', integer: 'Whole number',
}

export function Choice({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: string[]
  onChange: (v: string) => void
}) {
  return (
    <label>
      {label}
      <NativeSelect value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map((v) => (
          <option key={v} value={v}>
            {optionLabels[v] ?? v.replaceAll('_', ' ')}
          </option>
        ))}
      </NativeSelect>
    </label>
  )
}

export function Num({
  label,
  value,
  min = 1,
  max,
  onChange,
}: {
  label: string
  value: number
  min?: number
  max?: number
  onChange: (v: number) => void
}) {
  return (
    <label>
      {label}
      <TextInput
        required
        type="number"
        min={min}
        max={max}
        value={Number.isNaN(value) ? '' : value}
        onChange={(e) => onChange(e.target.valueAsNumber)}
      />
    </label>
  )
}

export function Check({
  label,
  checked,
  onChange,
}: {
  label: string
  checked?: boolean
  onChange: (v: boolean) => void
}) {
  return (
    <label className="check">
      <input type="checkbox" checked={!!checked} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  )
}

export function Remove({ onClick }: { onClick: () => void }) {
  return (
    <button type="button" className="link danger" onClick={onClick}>
      Remove
    </button>
  )
}

export function Add({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" className="ghost" onClick={onClick}>
      + {label}
    </button>
  )
}
