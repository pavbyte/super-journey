import type { ReactNode } from 'react'
import { Handle, Position, type Node, type NodeProps } from '@xyflow/react'
import { components, type ComponentKey } from './components'

export type Card = Node<{
  component: ComponentKey
  title: string
  placeholder: string
  editTitle?: (name: string) => void
  collapsed: boolean
  fields: ReactNode
  toggle: () => void
  duplicate?: () => void
  remove?: () => void
}>

export function ComponentNode({ data }: NodeProps<Card>) {
  const { component, collapsed, title, fields, toggle, duplicate, remove } = data
  const [group, label, icon] = components[component]
  return (
    <article className="flow-card" data-component={component} aria-label={label}>
      {group !== 'Ingress' && (
        <Handle type="target" position={Position.Left} isConnectable={component === 'action'}
          title={component === 'action' ? 'Run' : component === 'mapping' ? 'Events' : 'Mapped records'} />
      )}
      <div className="component-grip">
        <b>{icon}</b>
        <div>
          <small>{label}</small>
          {component === 'mapping' ? <h3>{title}</h3> : (
            <input className="nodrag" required readOnly={!data.editTitle}
              aria-label={group === 'Ingress' ? 'Source name' : `${label} name`}
              placeholder={data.placeholder} value={title} onChange={e => data.editTitle?.(e.target.value)} />
          )}
        </div>
        <div className="nodrag component-actions">
          {duplicate && <button type="button" title="Duplicate" onClick={duplicate}>⧉</button>}
          {remove && <button type="button" title="Delete component" onClick={remove}>×</button>}
          <button type="button" aria-expanded={!collapsed} title={collapsed ? 'Expand' : 'Collapse'}
            onClick={toggle}>{collapsed ? '+' : '−'}</button>
        </div>
      </div>
      <div hidden={collapsed} className="nodrag nopan nowheel flow-fields" onInvalidCapture={event => {
        if (collapsed) {
          event.preventDefault()
          toggle()
        }
      }}>
        <div className="stack">{fields}</div>
      </div>
      {component !== 'action' && (
        <Handle type="source" position={Position.Right} isConnectable={component === 'trigger'}
          title={component === 'trigger' ? 'Fire' : component === 'mapping' ? 'Mapped records' : 'Events'} />
      )}
    </article>
  )
}
