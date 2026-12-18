import { useEffect, useState, type ReactNode } from 'react'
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
const fitOptions = { maxZoom: 1, padding: 0.12 }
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
  const { draft, change, readOnly } = editor
  const editable = !disabled && !readOnly
  const [collapsedOverrides, setCollapsedOverrides] = useState<Record<string, boolean>>({})
  const { nodes, edges } = draftToFlow(draft)
  const { screenToFlowPosition, setCenter, fitView } = useReactFlow()
  useEffect(() => {
    const mobile = window.matchMedia('(max-width: 760px)')
    const refit = () => { void fitView(fitOptions) }
    mobile.addEventListener('change', refit)
    return () => mobile.removeEventListener('change', refit)
  }, [fitView])
  const [selected, setSelected] = useState<string[]>([])
  const [measured, setMeasured] = useState<Record<string, Card['measured']>>({})
  const layout = draft.layout?.nodes ?? {}
  const triggers = draft.triggers ?? []
  const actions = draft.actions ?? []

  function focus(point: Point) {
    const zoom = Math.min(1, (window.innerWidth - 60) / 360)
    void setCenter(point.x + 180, point.y + 235, { zoom, duration: 240 })
  }
  function add(component: ComponentKey, drop?: Point, copy?: string) {
    if (!editable) return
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
    const { id, position, data: { kind, key } } = node
    const collapsed = readOnly ? collapsedOverrides[id] ?? node.data.collapsed : node.data.collapsed
    const component = kind === 'source' ? draft.source_type : kind
    const title = kind === 'source' ? name : kind === 'mapping' ? `${draft.mapping?.fields?.length ?? 0} fields`
      : (kind === 'trigger' ? triggers : actions).find(item => item.id === key)?.name ?? ''
    function editTitle(value: string) {
      if (kind === 'source') rename(value)
      if (kind === 'trigger') change({ triggers: triggers.map(t => t.id === key ? { ...t, name: value } : t) })
      if (kind === 'action') change({ actions: actions.map(a => a.id === key ? { ...a, name: value } : a) })
    }
    return {
      ...node, measured: measured[id], selected: selected.includes(id), deletable: editable && node.deletable,
      data: {
        component, title, collapsed, readOnly,
        placeholder: key || 'Source name',
        editTitle: readOnly || kind === 'mapping' || (kind === 'source' && locked) ? undefined : editTitle,
        fields: kind === 'source' ? sourceFields : kind === 'mapping' ? mappingFields
          : kind === 'trigger' ? <Triggers {...editor} only={key} /> : <Actions {...editor} only={key} />,
        toggle: () => {
          if (readOnly) setCollapsedOverrides(previous => ({ ...previous, [id]: !collapsed }))
          else change({ layout: { nodes: { ...layout, [id]: { ...position, collapsed: !collapsed } } } })
        },
        duplicate: !readOnly && key ? () => add(component, undefined, key) : undefined,
        remove: !readOnly && key ? () => change(removeItems(draft, [id], [])) : undefined,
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
      {!readOnly && <Palette add={add} locked={locked ? draft.source_type : undefined} />}
      <div className="flow-stage" inert={disabled}
        onDragOver={event => {
          if (editable && event.dataTransfer.types.includes(componentType)) {
            event.preventDefault()
            event.dataTransfer.dropEffect = 'copy'
          }
        }}
        onDrop={event => {
          event.preventDefault()
          if (!editable) return
          const key = event.dataTransfer.getData(componentType)
          if (Object.hasOwn(components, key)) {
            add(key as ComponentKey, screenToFlowPosition({ x: event.clientX, y: event.clientY }))
          }
        }}>
        <ReactFlow<Card>
          nodes={cards} edges={edges.map(e => ({ ...e, selected: selected.includes(e.id), deletable: editable && e.deletable }))}
          nodesDraggable={editable} nodesConnectable={editable} edgesReconnectable={editable}
          nodeTypes={nodeTypes} fitView fitViewOptions={fitOptions}
          minZoom={0.2} maxZoom={1.5} deleteKeyCode={editable ? ['Backspace', 'Delete'] : null}
          onNodesChange={changes => {
            select(changes.getByType('select'))
            const sizes = changes.getByType('dimensions')
            if (sizes.length) {
              setMeasured(previous => ({
                ...previous, ...Object.fromEntries(sizes.map(c => [c.id, c.dimensions])),
              }))
            }
            const positions = changes.getByType('position')
            if (!editable || !positions.length) return
            const moved = { ...layout }
            for (const c of positions) {
              if (c.position) moved[c.id] = { ...layout[c.id], ...c.position }
            }
            change({ layout: { nodes: moved } })
          }}
          onEdgesChange={changes => select(changes.getByType('select'))}
          onDelete={({ nodes, edges }) => {
            if (editable) change(removeItems(draft, nodes.map(n => n.id), edges))
            setSelected([])
          }}
          isValidConnection={link => editable && canConnect(draft, link)}
          onConnect={link => { if (editable) change(connect(draft, link)) }}>
          <Background gap={20} size={1} color="var(--edge)" />
          <Controls showInteractive={false} />
        </ReactFlow>
      </div>
    </section>
  )
}
