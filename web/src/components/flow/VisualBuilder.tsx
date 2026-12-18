import { useState, type ReactNode } from 'react'
import { Background, Controls, ReactFlow, ReactFlowProvider, useReactFlow } from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import './flow.css'
import type { Draft } from '../../model'
import { canConnect, connect, draftToFlow, newAction, newTrigger, removeItems, type Point } from '../../flow/adapters'
import type { EditorProps } from '../Request'
import { Actions, Triggers } from '../Rules'
import { ComponentNode, type Card } from './ComponentNode'
import { Palette } from './Palette'
import { components, componentType, type ComponentKey } from './components'

const nodeTypes = { component: ComponentNode }
type Props = {
  editor: EditorProps
  name: string
  rename: (name: string) => void
  locked: boolean
  disabled: boolean
  switchType: (type: Draft['source_type'], layout: Draft['layout']) => void
  sourceFields: ReactNode
  mappingFields: ReactNode
}

export default function VisualBuilder(props: Props) {
  return <ReactFlowProvider><Canvas {...props} /></ReactFlowProvider>
}

function Canvas({ editor, name, rename, locked, disabled, switchType, sourceFields, mappingFields }: Props) {
  const { draft, change } = editor
  const { nodes, edges } = draftToFlow(draft)
  const { screenToFlowPosition, setCenter } = useReactFlow()
  const [selected, setSelected] = useState<string[]>([])
  const [measured, setMeasured] = useState<Record<string, Card['measured']>>({})
  const layout = draft.layout?.nodes ?? {}
  const triggers = draft.triggers ?? []
  const actions = draft.actions ?? []

  function focus(point: Point) {
    void setCenter(point.x + 180, point.y + 235, { zoom: 1, duration: 240 })
  }
  function add(component: ComponentKey, drop?: Point, copy?: string) {
    if (disabled) return
    if (component !== 'trigger' && component !== 'action') {
      const id = component === 'mapping' ? 'mapping' : 'source'
      const current = nodes.find(n => n.id === id)!
      const position = drop ?? current.position
      const nextLayout = { nodes: { ...layout, [id]: position } }
      if (component !== 'mapping' && component !== draft.source_type) {
        if (locked || !window.confirm('Replace the current ingress settings? Mapping, triggers and actions will be kept.')) return
        switchType(component, nextLayout)
      } else if (drop || current.data.collapsed) {
        change({ layout: nextLayout })
      }
      focus(position)
      return
    }
    const patch: Partial<Draft> = {}
    let id: string
    if (component === 'trigger') {
      const t = newTrigger(triggers, triggers.find(t => t.id === copy))
      patch.triggers = [...triggers, t]
      id = `trigger:${t.id}`
    } else {
      const a = newAction(actions, actions.find(a => a.id === copy))
      patch.actions = [...actions, a]
      id = `action:${a.id}`
    }
    const position = drop ?? { x: component === 'trigger' ? 880 : 1320, y: 0 }
    if (!drop) {
      while (nodes.some(n => Math.abs(n.position.x - position.x) < 380 && Math.abs(n.position.y - position.y) < 510))
        position.y += 530
      focus(position)
    }
    change({ ...patch, layout: { nodes: { ...layout, [id]: position } } })
    setSelected([id])
  }

  const cards: Card[] = nodes.map(node => {
    const { id, position, data: { kind, key, collapsed } } = node
    const component = kind === 'source' ? draft.source_type : kind
    const title = kind === 'source' ? name : kind === 'mapping' ? `${draft.mapping?.fields?.length ?? 0} fields`
      : (kind === 'trigger' ? triggers : actions).find(item => item.id === key)?.name ?? ''
    function editTitle(value: string) {
      if (kind === 'source') rename(value)
      if (kind === 'trigger') change({ triggers: triggers.map(t => t.id === key ? { ...t, name: value } : t) })
      if (kind === 'action') change({ actions: actions.map(a => a.id === key ? { ...a, name: value } : a) })
    }
    return {
      ...node, measured: measured[id], selected: selected.includes(id),
      data: {
        component, title, collapsed,
        placeholder: key || 'Source name',
        editTitle: kind === 'mapping' || (kind === 'source' && locked) ? undefined : editTitle,
        fields: kind === 'source' ? sourceFields : kind === 'mapping' ? mappingFields
          : kind === 'trigger' ? <Triggers {...editor} only={key} /> : <Actions {...editor} only={key} />,
        toggle: () => change({ layout: { nodes: { ...layout, [id]: { ...position, collapsed: !collapsed } } } }),
        duplicate: key ? () => add(component, undefined, key) : undefined,
        remove: key ? () => change(removeItems(draft, [id], [])) : undefined,
      },
    }
  })

  function select(updates: { id: string; selected: boolean }[]) {
    if (!updates.length) return
    setSelected(previous => {
      const ids = new Set(previous)
      for (const c of updates) {
        if (c.selected) ids.add(c.id)
        else ids.delete(c.id)
      }
      return [...ids]
    })
  }
  return (
    <section className="flow-workspace" aria-label="Visual builder">
      <Palette add={add} locked={locked ? draft.source_type : undefined} />
      <div className="flow-stage" inert={disabled}
        onDragOver={event => {
          if (event.dataTransfer.types.includes(componentType)) {
            event.preventDefault()
            event.dataTransfer.dropEffect = 'copy'
          }
        }}
        onDrop={event => {
          event.preventDefault()
          const key = event.dataTransfer.getData(componentType)
          if (Object.hasOwn(components, key)) {
            add(key as ComponentKey, screenToFlowPosition({ x: event.clientX, y: event.clientY }))
          }
        }}>
        <ReactFlow<Card>
          nodes={cards} edges={edges.map(e => ({ ...e, selected: selected.includes(e.id) }))}
          nodeTypes={nodeTypes} fitView fitViewOptions={{ maxZoom: 1, padding: 0.12 }}
          minZoom={0.2} maxZoom={1.5} deleteKeyCode={disabled ? null : ['Backspace', 'Delete']}
          onNodesChange={changes => {
            select(changes.getByType('select'))
            const sizes = changes.getByType('dimensions')
            if (sizes.length) {
              setMeasured(previous => ({
                ...previous, ...Object.fromEntries(sizes.map(c => [c.id, c.dimensions])),
              }))
            }
            const positions = changes.getByType('position')
            if (disabled || !positions.length) return
            const moved = { ...layout }
            for (const c of positions) {
              if (c.position) moved[c.id] = { ...layout[c.id], ...c.position }
            }
            change({ layout: { nodes: moved } })
          }}
          onEdgesChange={changes => select(changes.getByType('select'))}
          onDelete={({ nodes, edges }) => {
            if (!disabled) change(removeItems(draft, nodes.map(n => n.id), edges))
            setSelected([])
          }}
          isValidConnection={link => canConnect(draft, link)}
          onConnect={link => change(connect(draft, link))}>
          <Background gap={20} size={1} color="#394451" />
          <Controls showInteractive={false} />
        </ReactFlow>
      </div>
    </section>
  )
}
