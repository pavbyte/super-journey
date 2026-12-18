import { useState } from 'react'

type Props = {
  data: unknown
  path?: string
  onSelect?: (path: string, value: unknown) => void
}

export function JsonTree({ data, path = '$', onSelect }: Props) {
  if (data !== null && typeof data === 'object' && !Array.isArray(data)) {
    return (
      <ul className="tree">
        {Object.entries(data as Record<string, unknown>).map(([k, v]) => (
          <TreeNode key={k} label={k} value={v} path={`${path}.${k}`} onSelect={onSelect} />
        ))}
      </ul>
    )
  }
  if (Array.isArray(data)) {
    return (
      <ul className="tree">
        {data.map((v, i) => (
          <TreeNode key={i} label={`[${i}]`} value={v} path={`${path}[${i}]`} onSelect={onSelect} />
        ))}
      </ul>
    )
  }
  return onSelect
    ? <button className="link" type="button" onClick={() => onSelect(path, data)}>{String(data)}</button>
    : <span>{String(data)}</span>
}

function TreeNode({ label, value, path, onSelect }: { label: string; value: unknown; path: string; onSelect?: Props['onSelect'] }) {
  const complex = value !== null && typeof value === 'object'
  const [open, setOpen] = useState(true)
  const type = Array.isArray(value) ? 'array' : value === null ? 'null' : typeof value
  return (
    <li>
      <div className="tree-row">
        {complex ? (
          <button type="button" className="ghost tiny" aria-expanded={open} aria-label={label} onClick={() => setOpen(!open)}>{open ? '▾' : '▸'}</button>
        ) : <span className="spacer" />}
        <button type="button" className="link" onClick={() => onSelect?.(path, value)}>
          <code>{label}</code>
        </button>
        <span className="muted type">{type}</span>
        {!complex && <code className="preview">{JSON.stringify(value)}</code>}
      </div>
      {complex && open && <JsonTree data={value} path={path} onSelect={onSelect} />}
    </li>
  )
}
