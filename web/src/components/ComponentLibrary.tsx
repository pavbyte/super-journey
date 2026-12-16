import { TextField } from '@radix-ui/themes'
import { useEffect, useRef, useState } from 'react'
import { componentLabels, componentDragType, type ComponentKind } from './flowModel'

import { Globe, Webhook, Braces, Zap, Send, Cable, Workflow, Search, ChevronDown, GripVertical, List, Scan, Plus, Minus, CircleHelp, SlidersHorizontal, Play, ArrowLeft } from 'lucide-react'
import * as Collapsible from '@radix-ui/react-collapsible'
const icons = { api_poll: Globe, webhook: Webhook, mapping: Braces, trigger: Zap, action: Send, input: Cable,
  flow: Workflow, search: Search, down: ChevronDown, grip: GripVertical, list: List, fit: Scan, plus: Plus,
  minus: Minus, help: CircleHelp, settings: SlidersHorizontal, play: Play, back: ArrowLeft }
const componentIconColors: Partial<Record<keyof typeof icons, string>> = {
  input: 'text-blue-300',
  api_poll: 'text-sky-300',
  webhook: 'text-pink-300',
  mapping: 'text-violet-300',
  trigger: 'text-amber-300',
  action: 'text-orange-300',
}

export function FlowIcon({ name }: { name: keyof typeof icons }) {
  const Icon = icons[name]
  return <Icon size={17} strokeWidth={1.65} className={`shrink-0 ${componentIconColors[name] ?? ''}`} aria-hidden="true" />
}

const groups = [
  { label: 'Input & Output', icon: 'input', items: ['api_poll', 'webhook'] },
  { label: 'Processing', icon: 'mapping', items: ['mapping', 'trigger'] },
  { label: 'Actions', icon: 'action', items: ['action'] },
] as const

export function ComponentLibrary({ open, choose, lockedType, onBack }: {
  open: boolean; choose: (kind: ComponentKind) => void; lockedType?: 'api_poll' | 'webhook'
  onBack: () => void
}) {
  const [query, setQuery] = useState('')
  const [collapsed, setCollapsed] = useState<string[]>([])
  const search = useRef<HTMLInputElement>(null)
  useEffect(() => {
    function key(event: KeyboardEvent) {
      if (open && event.key === '/' && !event.metaKey && !event.ctrlKey &&
        !(event.target instanceof HTMLElement && event.target.closest('input, textarea, select, [contenteditable=true]'))) {
        event.preventDefault()
        search.current?.focus()
      }
    }
    window.addEventListener('keydown', key)
    return () => window.removeEventListener('keydown', key)
  }, [open])
  const term = query.trim().toLowerCase()
  const filtered = groups.map(group => ({ ...group, items: group.items.filter(kind =>
    (group.label + ' ' + componentLabels[kind]).toLowerCase().includes(term)) })).filter(group => group.items.length)
  if (!open) return null
  return <aside className="component-library z-10 flex h-full w-60 shrink-0 flex-col border-r border-zinc-700 bg-zinc-900 max-md:absolute max-md:inset-y-0 max-md:left-0 max-md:shadow-xl" id="component-library" aria-label="Components">
    <div className="border-b border-zinc-700 p-3">
      <TextField.Root ref={search} size="3" type="search" value={query} aria-label="Search components" placeholder="Search" onChange={e => setQuery(e.target.value)}>
        <TextField.Slot><FlowIcon name="search" /></TextField.Slot>
        <TextField.Slot><kbd className="text-xs">/</kbd></TextField.Slot>
      </TextField.Root>
    </div>
    <div className="min-h-0 flex-1 overflow-y-auto p-3 [&>h2]:mb-3 [&>h2]:px-2 [&>h2]:font-semibold [&>h2]:text-zinc-400"><h2 className="text-sm font-semibold">Components</h2>
      {filtered.map(group => {
        const expanded = !!term || !collapsed.includes(group.label)
        return <Collapsible.Root key={group.label} open={expanded} onOpenChange={next => {
          setCollapsed(current => next ? current.filter(item => item !== group.label) : [...current, group.label])
        }} className="mb-2">
          <Collapsible.Trigger disabled={!!term} className="flex w-full items-center gap-2 rounded px-2 py-2 font-semibold hover:bg-zinc-800 [&>svg:last-child]:ml-auto data-[state=closed]:[&>svg:last-child]:-rotate-90">
            <FlowIcon name={group.icon} />{group.label}<FlowIcon name="down" /></Collapsible.Trigger>
          <Collapsible.Content>{group.items.map(kind => {
            const locked = !!lockedType && (kind === 'api_poll' || kind === 'webhook') && lockedType !== kind
            const draggable = !locked
            return <button type="button" className="mt-1 flex w-full items-center gap-2 rounded-md bg-zinc-800 px-2.5 py-1.5 text-left hover:bg-zinc-700 disabled:opacity-40 [&>svg:nth-child(2)]:ml-auto [&>svg:nth-child(2)]:text-zinc-400" key={kind}
              disabled={locked}
              draggable={draggable} onDragStart={e => {
                e.dataTransfer.setData(componentDragType, kind)
                e.dataTransfer.effectAllowed = 'copy'
              }} onClick={() => choose(kind)}>
              <FlowIcon name={kind} />{componentLabels[kind]}{draggable && <FlowIcon name="grip" />}
            </button>
          })}</Collapsible.Content>
        </Collapsible.Root>
      })}
      {!filtered.length && <p>No matching components.</p>}
    </div>
    <button className="flex items-center gap-2 border-t border-zinc-700 px-4 py-3 hover:bg-zinc-800" type="button" onClick={onBack}><FlowIcon name="back" />Event sources</button>
  </aside>
}
