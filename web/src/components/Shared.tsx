import { TextField, Button, Badge as StatusBadge, Table as DataTable } from '@radix-ui/themes'
import { fieldLabel, nativeControl } from './layout'
import { useState, type ReactNode } from 'react'
import { Search } from 'lucide-react'
import type { Resource } from '../model'

export function Badge({ status }: { status: string }) {
  const tone = ['ready', 'enabled', 'active', 'succeeded', 'mapped', 'accepted'].includes(status)
    ? 'green'
    : /failed|error|dead_letter/.test(status)
      ? 'red'
      : /pending|retry|processing|provisioning/.test(status) ? 'amber' : 'gray'
  return <StatusBadge color={tone}>{status.replaceAll('_', ' ')}</StatusBadge>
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
      <div className="flex flex-wrap items-center gap-3">
        <TextField.Root type="search" aria-label={search} placeholder={search} value={query} onChange={e => setQuery(e.target.value)}>
          <TextField.Slot><Search size={16} /></TextField.Slot>
        </TextField.Root>
        <select className={nativeControl + ' max-w-48'} aria-label="Filter by status" value={filter} onChange={e => setFilter(e.target.value)}>
          <option value="">All statuses</option>
          {[...statuses].sort().map(s => <option key={s} value={s}>{s.replaceAll('_', ' ')}</option>)}
        </select>
        <span role="status">{visible.length} of {rows.length}</span>
      </div>
    )}
    {visible.length ? (
    <div className="min-w-0">
      <div className="overflow-x-auto" tabIndex={0} aria-label={columns.join(', ')} role="region">
        <DataTable.Root>
          <DataTable.Header>
            <DataTable.Row>
              {columns.map((k) => (
                <DataTable.ColumnHeaderCell scope="col" key={k}>{k}</DataTable.ColumnHeaderCell>
              ))}
            </DataTable.Row>
          </DataTable.Header>
          <DataTable.Body>
            {visible.map(row => (
              <DataTable.Row key={row.id}>
                {row.cells.map((value, j) => (
                  <DataTable.Cell key={j} data-label={columns[j]} className={mono.includes(j) ? 'font-mono' : undefined}>
                    {value}
                  </DataTable.Cell>
                ))}
              </DataTable.Row>
            ))}
          </DataTable.Body>
        </DataTable.Root>
      </div>
    </div>
    ) : (
      <div className="rounded-lg border border-dashed border-zinc-700 p-8 text-center text-zinc-400">
        <strong>No results match your search and filters.</strong>
        <Button variant="ghost" size="2" color="gray" type="submit" className="nodrag" onClick={() => { setQuery(''); setFilter('') }}>Clear filters</Button>
      </div>
    )}
    </>
  ) : (
    <p className="rounded-lg border border-dashed border-zinc-700 p-8 text-center text-zinc-400">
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
    <label className={fieldLabel}>
      {label}
      <select className={nativeControl} value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map((v) => (
          <option key={v} value={v}>
            {optionLabels[v] ?? v.replaceAll('_', ' ')}
          </option>
        ))}
      </select>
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
    <label className={fieldLabel}>
      {label}
      <TextField.Root className="nodrag min-w-0"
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
  field,
}: {
  label: string
  checked?: boolean
  onChange: (v: boolean) => void
  field?: string
}) {
  return (
    <label className="flex items-center gap-2">
      <input className="nodrag size-4 accent-neutral-400" type="checkbox" data-publish-field={field} checked={!!checked} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  )
}

export function Remove({ onClick }: { onClick: () => void }) {
  return (
    <Button variant="ghost" size="2" color="red" type="button" className="nodrag" onClick={onClick}>
      Remove
    </Button>
  )
}

export function Add({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Button variant="soft" size="2" color="gray" type="button" className="nodrag" onClick={onClick}>
      + {label}
    </Button>
  )
}
