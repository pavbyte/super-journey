import { Button } from '@radix-ui/themes'
import { useState } from 'react'

type Props = {
  data: unknown
  path?: string
  onSelect?: (path: string, value: unknown) => void
}

export function JsonTree({ data, path = '$', onSelect }: Props) {
  if (data !== null && typeof data === 'object' && !Array.isArray(data)) {
    return (
      <ul className="ml-3 border-l border-zinc-700 pl-3">
        {Object.entries(data as Record<string, unknown>).map(([k, v]) => (
          <TreeNode key={k} label={k} value={v} path={`${path}.${k}`} onSelect={onSelect} />
        ))}
      </ul>
    )
  }
  if (Array.isArray(data)) {
    return (
      <ul className="ml-3 border-l border-zinc-700 pl-3">
        {data.map((v, i) => (
          <TreeNode key={i} label={`[${i}]`} value={v} path={`${path}[${i}]`} onSelect={onSelect} />
        ))}
      </ul>
    )
  }
  return <span className="font-mono" onClick={() => onSelect?.(path, data)}>{String(data)}</span>
}

function TreeNode({ label, value, path, onSelect }: { label: string; value: unknown; path: string; onSelect?: Props['onSelect'] }) {
  const complex = value !== null && typeof value === 'object'
  const [open, setOpen] = useState(true)
  const type = Array.isArray(value) ? 'array' : value === null ? 'null' : typeof value
  return (
    <li>
      <div className="flex w-max items-center gap-2 py-0.5">
        {complex ? (
          <Button variant="soft" size="1" color="gray" type="button" className="nodrag" onClick={() => setOpen(!open)}>{open ? '▾' : '▸'}</Button>
        ) : <span className="w-6" />}
        <Button variant="ghost" size="2" color="gray" type="button" className="nodrag" onClick={() => onSelect?.(path, value)}>
          <code>{label}</code>
        </Button>
        <span className="text-zinc-400 text-xs">{type}</span>
        {!complex && <code className="text-neutral-300">{JSON.stringify(value)}</code>}
      </div>
      {complex && open && <JsonTree data={value} path={path} onSelect={onSelect} />}
    </li>
  )
}
