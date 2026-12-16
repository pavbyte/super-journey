import { IconButton } from '@radix-ui/themes'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import {
  Background, ConnectionLineType, Panel, useReactFlow, useViewport, Handle, Position, ReactFlow,
  type Connection, type Edge, type Node, type NodeProps, type ReactFlowInstance,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { componentLabels, componentDragType, type ComponentKind, type Card, type Link, type Point, type Positions } from './flowModel'
import { ComponentLibrary, FlowIcon } from './ComponentLibrary'

function cardLabel(card: Card) {
  return card.kind === 'source' ? (card.detail === 'Webhook' ? componentLabels.webhook : componentLabels.api_poll) : componentLabels[card.kind]
}
const cardDescriptions = {
  source: 'Make HTTP requests using a URL or cURL.',
  mapping: 'Extract fields from incoming JSON records.',
  trigger: 'Match records against your conditions.',
  action: 'Send a request when a trigger matches.',
}
const ports = {
  source: { output: { label: 'Incoming JSON', type: 'json' } },
  mapping: { input: { label: 'Incoming JSON', type: 'json' }, output: { label: 'Mapped record', type: 'record' } },
  trigger: { input: { label: 'Mapped record', type: 'record' }, output: { label: 'Trigger matched', type: 'match' } },
  action: { input: { label: 'Trigger matched', type: 'match' } },
} as const
type Port = { label: string; type: string }

const fitViewOptions = { padding: 0.18, maxZoom: 0.95 }
type AddKind = 'trigger' | 'action'
type FlowNode = Node<Card & {
  inspect: () => void
  fields: ReactNode
  state: 'linked' | 'unlinked'
}, 'card'>

function PortRow({ port, direction, connectable, linked }: {
  port: Port
  direction: 'input' | 'output'
  connectable: boolean
  linked: boolean
}) {
  const input = direction === 'input'
  return (
    <div className="relative flex items-center justify-between gap-2 px-5 py-3 text-sm font-medium data-[direction=output]:flex-row-reverse data-[direction=output]:rounded-b-xl data-[direction=output]:bg-zinc-800" data-direction={direction} data-port={port.type} data-linked={linked}>
      <Handle
        className={'!size-3.5 !border-[3px] ' + (port.type === 'json' ? '!border-red-500 !bg-red-300' : port.type === 'match' ? '!border-amber-500 !bg-amber-200' : '!border-indigo-500 !bg-indigo-300')}
        type={input ? 'target' : 'source'}
        position={input ? Position.Left : Position.Right}
        isConnectable={connectable}
        aria-label={`${port.label} ${direction}`}
        title={connectable ? `${port.label} ${direction}. Drag to connect.` : `${port.label} ${direction}`}
      />
      <span>{port.label}</span>
      {port.type === 'match' && !linked && <small>{input ? 'Connect a trigger' : 'Connect an HTTP action'}</small>}
    </div>
  )
}

function FlowCard({ data, selected, isConnectable }: NodeProps<FlowNode>) {
  const { input, output }: { input?: Port; output?: Port } = ports[data.kind]
  const linked = data.state === 'linked'
  return (
    <article className="flow-card w-80 cursor-grab rounded-xl border-[1.5px] border-zinc-700 bg-zinc-900 text-zinc-100 shadow-md active:cursor-grabbing data-[selected=true]:border-neutral-400" data-kind={data.kind} data-selected={selected}>
      <header className="flow-card-header border-b border-zinc-700 px-4 py-3.5 [&>p]:mt-3 [&>p]:text-[13px] [&>p]:text-zinc-300">
        <div className="flow-card-heading flex items-center gap-2.5 [&>strong]:flex-1 [&>strong]:text-base">
          <FlowIcon name={data.kind === 'source' ? (data.detail === 'Webhook' ? 'webhook' : 'api_poll') : data.kind} />
          <strong>{cardLabel(data)}</strong>
          {data.kind === 'source' && data.detail !== 'Webhook' && <IconButton variant="ghost" size="1" color="gray" type="submit" value="test" className="nodrag nopan"
            title="Save draft and test API" aria-label="Save draft and test API" onClick={e => e.stopPropagation()}><FlowIcon name="play" /></IconButton>}
          <IconButton variant="ghost" size="1" color="gray" type="button" className="nodrag nopan" aria-label={`Open ${cardLabel(data)} settings`} title="Open settings" onClick={event => {
            event.stopPropagation()
            data.inspect()
          }}>
            <FlowIcon name="settings" />
          </IconButton>
        </div>
        <p>{data.detail === 'Webhook' ? 'Receive JSON from incoming HTTP requests.' : cardDescriptions[data.kind]}</p>
      </header>
      <div className={data.kind === 'mapping' ? 'grid gap-4 py-3 [&_.flow-card-fields]:contents [&_label]:mx-5 [&_label:first-child]:row-start-1' : undefined}>
        {input && <PortRow port={input} direction="input" connectable={isConnectable && data.kind === 'action'} linked={input.type !== 'match' || linked} />}
        <div className="flow-card-fields nowheel grid gap-4 px-5 py-3">{data.fields}</div>
      </div>
      {output && <PortRow port={output} direction="output" connectable={isConnectable && data.kind === 'trigger'} linked={output.type !== 'match' || linked} />}
    </article>
  )
}

const nodeTypes = { card: FlowCard }
const edgeID = (link: Link) => JSON.stringify([link.source, link.target])

type Props = {
  cards: Card[]
  links: Link[]
  positions: Positions
  selected: string
  disabled: boolean
  libraryOpen: boolean
  lockedType?: 'api_poll' | 'webhook'
  choose: (kind: ComponentKind) => void
  close: () => void
  toolbar: ReactNode
  nextStep: string
  inspect: (id: string) => void
  select: (id: string) => void
  renderFields: (card: Card) => ReactNode
  add: (kind: AddKind, position?: Point) => string
  move: (positions: Positions, commit: boolean) => void
  canConnect: (link: Pick<Connection, 'source' | 'target'>) => boolean
  connect: (link: Connection) => void
  disconnect: (links: Link[]) => void
}

function CanvasDock({ cards, select, nextStep }: Pick<Props, 'cards' | 'select' | 'nextStep'>) {
  const flow = useReactFlow<FlowNode>()
  const { zoom } = useViewport()
  const [help, setHelp] = useState(false)
  return <Panel position="bottom-center" className="!mb-3 flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 p-1 text-zinc-300 [&>button]:rounded [&>button]:p-1.5 [&>button:hover]:bg-zinc-700">
    {help && <div className="absolute bottom-full left-1/2 mb-2 w-60 -translate-x-1/2 space-y-2 rounded-lg border border-zinc-700 bg-zinc-900 p-3"><strong>Next step</strong><p>{nextStep}</p><p>Drag any free space on a card to move it. Scroll to zoom. Drag the canvas to pan.</p></div>}
    <label className="relative rounded bg-zinc-800 p-1.5 [&>select]:absolute [&>select]:inset-0 [&>select]:opacity-0" title="Go to card"><FlowIcon name="list" /><select aria-label="Go to card" value="" onChange={e => {
      const id = e.target.value
      select(id)
      void flow.fitView({ nodes: [{ id }], padding: 0.2, maxZoom: 1, duration: 200 })
    }}><option value="" disabled>Go to card</option>{cards.map(c => <option key={c.id} value={c.id}>{c.title}</option>)}</select></label>
    <IconButton variant="ghost" size="1" color="gray" type="button" aria-label="Zoom out" title="Zoom out" onClick={() => void flow.zoomOut()}><FlowIcon name="minus" /></IconButton>
    <span>{Math.round(zoom * 100)}%</span>
    <IconButton variant="ghost" size="1" color="gray" type="button" aria-label="Zoom in" title="Zoom in" onClick={() => void flow.zoomIn()}><FlowIcon name="plus" /></IconButton>
    <IconButton variant="ghost" size="1" color="gray" type="button" aria-label="Fit to view" title="Fit to view" onClick={() => void flow.fitView({ ...fitViewOptions, duration: 200 })}><FlowIcon name="fit" /></IconButton>
    <IconButton variant="ghost" size="1" color="gray" type="button" aria-label="Canvas help" title="Canvas help" aria-expanded={help} onClick={() => setHelp(!help)}><FlowIcon name="help" /></IconButton>
  </Panel>
}

export function FlowCanvas({ cards, links, positions, selected, disabled, nextStep, libraryOpen, lockedType, choose, close, toolbar, inspect, select, renderFields, add, move, canConnect, connect, disconnect }: Props) {
  const [instance, setInstance] = useState<ReactFlowInstance<FlowNode, Edge>>()

  const [dimensions, setDimensions] = useState<Record<string, FlowNode['measured']>>({})
  const fitAfterAdd = useRef<string>(null)
  const [selectedEdges, setSelectedEdges] = useState<string[]>([])
  useEffect(() => {
    if (instance && fitAfterAdd.current && dimensions[fitAfterAdd.current]) {
      fitAfterAdd.current = null
      void instance.fitView(fitViewOptions)
    }
  }, [dimensions, instance])
  const nodes = cards.map((card): FlowNode => ({
    id: card.id,
    type: 'card',
    position: positions[card.id],
    measured: dimensions[card.id],
    data: {
      ...card,
      inspect: () => inspect(card.id),
      fields: renderFields(card),
      state: links.some(link => link.editable && (link.source === card.id || link.target === card.id)) ? 'linked' : 'unlinked',
    },
    selected: card.id === selected,
    deletable: false,
    connectable: card.kind === 'trigger' || card.kind === 'action',
    ariaLabel: `${cardLabel(card)}: ${card.title}`,
  }))
  const edges = links.map((link): Edge => ({
    source: link.source,
    target: link.target,
    id: edgeID(link),
    type: 'default',
    style: { stroke: selectedEdges.includes(edgeID(link)) ? '#fff' : link.editable ? '#fcd34d' : '#a1a1aa', strokeWidth: 2 },
    selectable: link.editable,
    focusable: link.editable,
    deletable: link.editable,
    reconnectable: false,
    selected: link.editable && selectedEdges.includes(edgeID(link)),
  }))

  function addCard(kind: AddKind, position?: Point) {
    const id = add(kind, position)
    fitAfterAdd.current = position ? null : id
    setDimensions(current => {
      if (!Object.hasOwn(current, id)) return current
      const next = { ...current }
      delete next[id]
      return next
    })
  }

  return (
    <section className="relative flex h-full overflow-hidden bg-black" aria-label="Source canvas">
      <ComponentLibrary open={libraryOpen} lockedType={lockedType} onBack={close} choose={kind => {
        if (kind === 'trigger' || kind === 'action') addCard(kind)
        choose(kind)
      }} />
      <div className="flow-stage relative min-w-0 flex-1 [&_.react-flow]:!bg-black">
        {toolbar}
        <ReactFlow
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          colorMode="dark"
          aria-label="Event source flow"
          fitView
          fitViewOptions={window.innerWidth <= 680 ? { ...fitViewOptions, nodes: [{ id: 'source' }] } : fitViewOptions}
          minZoom={0.2}
          maxZoom={2}
          connectionLineType={ConnectionLineType.Bezier}
          connectionLineStyle={{ stroke: '#b2a7fa', strokeWidth: 2 }}
          onInit={setInstance}
          nodesDraggable={!disabled}
          nodesConnectable={!disabled}
          elementsSelectable={!disabled}
          edgesReconnectable={false}
          deleteKeyCode={['Delete', 'Backspace']}
          onNodeDoubleClick={(event, node) => {
            if (!disabled && !(event.target as Element).closest('.nodrag, input, select, textarea, button')) inspect(node.id)
          }}
          onNodesChange={changes => {
            const measured = changes.flatMap(change => change.type === 'dimensions' && change.dimensions
              ? [[change.id, change.dimensions] as const]
              : [])
            if (measured.length) setDimensions(current => ({ ...current, ...Object.fromEntries(measured) }))
            if (disabled) return
            const moved = changes.flatMap(change => change.type === 'position' && change.position
              ? [[change.id, change.position] as const]
              : [])
            const committed = changes.some(change => change.type === 'position' && !change.dragging)
            if (moved.length || committed) move(Object.fromEntries(moved), committed)
          }}
          onNodeClick={(_, node) => { if (!disabled) select(node.id) }}
          onEdgesChange={changes => {
            setSelectedEdges(current => {
              const next = new Set(current)
              for (const change of changes) {
                if (change.type === 'remove' || (change.type === 'select' && !change.selected)) next.delete(change.id)
                if (change.type === 'select' && change.selected) next.add(change.id)
              }
              return [...next]
            })
          }}
          onEdgesDelete={deleted => {
            if (disabled) return
            const ids = new Set(deleted.map(edge => edge.id))
            disconnect(links.filter(link => link.editable && ids.has(edgeID(link))))
          }}
          isValidConnection={link => !disabled && canConnect(link)}
          onConnect={link => { if (!disabled) connect(link) }}
          onDragOver={event => {
            if (disabled || !instance || !event.dataTransfer.types.includes(componentDragType)) return
            event.preventDefault()
            event.dataTransfer.dropEffect = 'copy'
          }}
          onDrop={event => {
            if (disabled || !instance) return
            const kind = event.dataTransfer.getData(componentDragType)
            if (!Object.hasOwn(componentLabels, kind)) return
            event.preventDefault()
            const position = instance.screenToFlowPosition({ x: event.clientX, y: event.clientY })
            if (kind === 'trigger' || kind === 'action') addCard(kind, position)
            if (kind === 'mapping' || kind === 'api_poll' || kind === 'webhook') {
              if (kind !== 'mapping' && lockedType && kind !== lockedType) return
              move({ [kind === 'mapping' ? kind : 'source']: position }, true)
              choose(kind)
            }
          }}
        >
          <Background bgColor="#000" gap={20} size={1.8} color="#45454c" />
          <CanvasDock cards={cards} select={select} nextStep={nextStep} />
        </ReactFlow>
      </div>
    </section>
  )
}
