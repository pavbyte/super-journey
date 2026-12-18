import type { Action, Draft, Trigger } from '../model'

export type Kind = 'source' | 'mapping' | 'trigger' | 'action'
export type Point = { x: number; y: number }
export type Link = { source: string; target: string }

function nextID(prefix: string, items: { id: string }[]) {
  let i = 1
  while (items.some(item => item.id === `${prefix}_${i}`)) i++
  return `${prefix}_${i}`
}

export function newAction(actions: Action[], copy?: Action): Action {
  return {
    url: '', method: 'POST', proxy_ref: 'direct', timeout_seconds: 10,
    max_attempts: 3, idempotency_header: 'Idempotency-Key',
    ...copy, id: nextID('act', actions), name: copy ? `${copy.name} copy` : '',
  }
}

export function newTrigger(triggers: Trigger[], copy?: Trigger): Trigger {
  return {
    match: 'all', conditions: [], fire_on_first_seen: false, cooldown_seconds: 0,
    execution_mode: 'parallel', actions: [],
    ...copy, id: nextID('trg', triggers), name: copy ? `${copy.name} copy` : '',
  }
}

export function draftToFlow(draft: Draft) {
  const triggers = draft.triggers ?? []
  const actions = draft.actions ?? []
  function node(kind: Kind, x: number, index = 0, key = '') {
    const id = key ? `${kind}:${key}` : kind
    const saved = draft.layout?.nodes?.[id]
    const position = saved && Number.isFinite(saved.x) && Number.isFinite(saved.y)
      ? { x: saved.x, y: saved.y } : { x, y: index * 530 }
    return {
      id, type: 'component', position, deletable: !!key, dragHandle: '.component-grip',
      data: { kind, key, collapsed: !!saved?.collapsed },
    }
  }
  const nodes = [
    node('source', 0), node('mapping', 440),
    ...triggers.map((t, i) => node('trigger', 880, i, t.id)),
    ...actions.map((a, i) => node('action', 1320, i, a.id)),
  ]
  const edge = (source: string, target: string, editable = false) => ({
    id: JSON.stringify([source, target]), source, target, deletable: editable, selectable: editable,
    className: editable ? 'delivery-edge' : 'pipeline-edge',
  })
  const targets = new Set(actions.map(a => a.id))
  const edges = [
    edge('source', 'mapping'),
    ...triggers.flatMap(t => [
      edge('mapping', `trigger:${t.id}`),
      ...[...new Set(t.actions)].filter(id => targets.has(id))
        .map(id => edge(`trigger:${t.id}`, `action:${id}`, true)),
    ]),
  ]
  return { nodes, edges }
}

export function canConnect(draft: Draft, link: Link) {
  const trigger = draft.triggers?.find(t => `trigger:${t.id}` === link.source)
  const action = draft.actions?.find(a => `action:${a.id}` === link.target)
  return !!trigger && !!action && !trigger.actions?.includes(action.id)
}

export function connect(draft: Draft, link: Link): Partial<Draft> {
  if (!canConnect(draft, link)) return {}
  return { triggers: draft.triggers?.map(t => `trigger:${t.id}` === link.source
    ? { ...t, actions: [...(t.actions ?? []), link.target.slice('action:'.length)] } : t) }
}

export function removeItems(draft: Draft, ids: string[], links: Link[]): Partial<Draft> {
  const nodes = { ...draft.layout?.nodes }
  for (const id of ids) {
    if (id.startsWith('trigger:') || id.startsWith('action:')) delete nodes[id]
  }
  return {
    layout: { nodes },
    actions: draft.actions?.filter(a => !ids.includes(`action:${a.id}`)),
    triggers: draft.triggers?.filter(t => !ids.includes(`trigger:${t.id}`)).map(t => ({
      ...t,
      actions: (t.actions ?? []).filter(id => !ids.includes(`action:${id}`) &&
        !links.some(link => link.source === `trigger:${t.id}` && link.target === `action:${id}`)),
    })),
  }
}
