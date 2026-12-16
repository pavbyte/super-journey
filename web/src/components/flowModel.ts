import type { Action, Draft, Trigger } from '../model'

export const componentLabels = { api_poll: 'API Request', webhook: 'Webhook', mapping: 'Field Mapper', trigger: 'Trigger', action: 'HTTP Action' }
export type ComponentKind = keyof typeof componentLabels
export const componentDragType = 'application/x-ingestra-card'

export type Point = { x: number; y: number }
export type Positions = Record<string, Point>
export type CardKind = 'source' | 'mapping' | 'trigger' | 'action'
export type Card = { id: string; kind: CardKind; title: string; detail: string }
export type Link = { source: string; target: string; editable: boolean }

export const triggerCard = (id: string) => `trigger:${id}`
export const actionCard = (id: string) => `action:${id}`

export function flowCards(draft: Draft, name: string): Card[] {
  const fieldCount = draft.mapping?.fields?.length ?? 0
  return [
    { id: 'source', kind: 'source', title: name || 'Untitled source', detail: draft.source_type === 'webhook' ? 'Webhook' : 'API poll' },
    { id: 'mapping', kind: 'mapping', title: 'Map fields', detail: draft.mapping ? `${fieldCount} mapped ${fieldCount === 1 ? 'field' : 'fields'}` : 'Optional · not configured' },
    ...(draft.triggers ?? []).map((trigger): Card => {
      const count = trigger.conditions?.length ?? 0
      return { id: triggerCard(trigger.id), kind: 'trigger', title: trigger.name || 'Untitled trigger', detail: count ? `${count} ${count === 1 ? 'condition' : 'conditions'}` : 'Matches every record' }
    }),
    ...(draft.actions ?? []).map((action): Card =>
      ({ id: actionCard(action.id), kind: 'action', title: action.name || 'Untitled HTTP action', detail: `${action.method || 'POST'} · HTTP action` }),
    ),
  ]
}

export function flowLinks(draft: Draft): Link[] {
  const actions = new Set(draft.actions?.map(action => action.id))
  const links: Link[] = [{ source: 'source', target: 'mapping', editable: false }]
  for (const trigger of draft.triggers ?? []) {
    const source = triggerCard(trigger.id)
    links.push({ source: 'mapping', target: source, editable: false })
    for (const id of new Set(trigger.actions)) {
      if (actions.has(id)) links.push({ source, target: actionCard(id), editable: true })
    }
  }
  return links
}

export function canConnect(draft: Draft, source: string | null, target: string | null) {
  const trigger = draft.triggers?.find(item => triggerCard(item.id) === source)
  const action = draft.actions?.find(item => actionCard(item.id) === target)
  return !!trigger && !!action && !trigger.actions?.includes(action.id)
}

export function changeLink(draft: Draft, source: string, target: string, connect: boolean): Draft {
  const action = draft.actions?.find(item => actionCard(item.id) === target)
  if (!action || (connect && !canConnect(draft, source, target))) return draft
  const trigger = draft.triggers?.find(item => triggerCard(item.id) === source)
  if (!trigger || (!connect && !trigger.actions?.includes(action.id))) return draft
  const ids = trigger.actions ?? []
  return {
    ...draft,
    triggers: draft.triggers?.map(item => item === trigger
      ? { ...item, actions: connect ? [...ids, action.id] : ids.filter(id => id !== action.id) }
      : item),
  }
}

export function removeAction(draft: Draft, id: string): Partial<Draft> {
  return {
    actions: draft.actions?.filter(action => action.id !== id),
    triggers: draft.triggers?.map(trigger => trigger.actions?.includes(id)
      ? { ...trigger, actions: trigger.actions.filter(actionID => actionID !== id) }
      : trigger),
  }
}

function nextID(prefix: string, items: { id: string }[]) {
  let i = 1
  while (items.some(item => item.id === `${prefix}_${i}`)) i++
  return `${prefix}_${i}`
}

export function newTrigger(items: Trigger[]): Trigger {
  return { id: nextID('trg', items), name: '', match: 'all', conditions: [], fire_on_first_seen: false, cooldown_seconds: 0, execution_mode: 'parallel', actions: [] }
}

export function newAction(items: Action[]): Action {
  return { id: nextID('act', items), name: '', url: '', method: 'POST', proxy_ref: 'direct', timeout_seconds: 10, max_attempts: 3, idempotency_header: 'Idempotency-Key' }
}

const columns: Record<CardKind, number> = { source: 0, mapping: 392, trigger: 784, action: 1176 }

export function layoutCards(cards: Card[], saved: Positions): Positions {
  const positions: Positions = {}
  for (const { id } of cards) {
    if (Object.hasOwn(saved, id)) positions[id] = saved[id]
  }
  for (const { id, kind } of cards) {
    if (Object.hasOwn(positions, id)) continue
    const x = columns[kind]
    let y = kind === 'mapping' ? 13 : 0
    while (Object.values(positions).some(point => Math.abs(x - point.x) < 330 && Math.abs(y - point.y) < 385)) {
      y += 420
    }
    positions[id] = { x, y }
  }
  return positions
}

const storageKey = (project: string, source: string, version = 2) =>
  `ingestra:flow-layout:v${version}:${JSON.stringify([project, source])}`

export function readPositions(project: string, source?: string): Positions {
  if (!source) return {}
  try {
    const current = localStorage.getItem(storageKey(project, source))
    const saved = JSON.parse(current ?? localStorage.getItem(storageKey(project, source, 1)) ?? '{}')
    if (!saved || typeof saved !== 'object') return {}
    return Object.fromEntries(Object.entries(saved).flatMap(([id, value]) => {
      const point = value as Point | null
      return point && Number.isFinite(point.x) && Number.isFinite(point.y)
        ? [[id, current ? { x: point.x, y: point.y } : { x: point.x * 392 / 258, y: point.y * 3.5 }]]
        : []
    }))
  } catch {
    return {}
  }
}

export function savePositions(project: string, source: string, positions: Positions) {
  try {
    localStorage.setItem(storageKey(project, source), JSON.stringify(positions))
  } catch {
    // The editor still works when browser storage is unavailable.
  }
}
