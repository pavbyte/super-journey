import type { Draft } from '../../model'

import { components, componentType, type ComponentKey } from './components'

export function Palette({ add, locked }: { add: (key: ComponentKey) => void; locked?: Draft['source_type'] }) {
  return (
    <nav className="flow-palette" aria-label="Components">
      <h3>Components</h3>
      {Object.entries(components).map(([key, [group, label, icon]]) => {
        const kind = key as ComponentKey
        const disabled = group === 'Ingress' && !!locked && locked !== kind
        return (
          <div key={key}>
            {kind !== 'webhook' && <small>{group}</small>}
            <button type="button" className="ghost" disabled={disabled} draggable={!disabled}
              onClick={() => add(kind)}
              onDragStart={event => {
                event.dataTransfer.setData(componentType, kind)
                event.dataTransfer.effectAllowed = 'copy'
              }}>
              <b aria-hidden="true" data-component={kind}>{icon}</b>{label}
            </button>
          </div>
        )
      })}
      <p>Drag or click to add. Ingress and mapping are unique. Connect a trigger to one or more actions.</p>
    </nav>
  )
}
