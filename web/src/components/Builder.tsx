import { TextField, Button, IconButton } from '@radix-ui/themes'
import { fieldLabel, nativeControl, fieldGrid, formRow } from './layout'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { Client } from '../api'
import {
  initialDraft,
  sourcePublishIssue,
  type Action,
  type Catalog,
  type Draft,
  type Infra,
  type Resource,
  type Sample,
  type Source,
  type Trigger,
} from '../model'
import { Badge, Check, Choice } from './Shared'
import { methods, useTask } from './helpers'
import { Request } from './Request'
import { MappingEditor } from './Mapping'
import { ActionEditor, TriggerEditor } from './Rules'
import { FlowCanvas } from './FlowCanvas'
import {
  actionCard, canConnect, changeLink, flowCards, flowLinks, layoutCards, newAction, newTrigger,
  readPositions, removeAction, savePositions, triggerCard, type Card, type Link, type Point, type Positions,
} from './flowModel'
import { FlowIcon } from './ComponentLibrary'
import * as Dialog from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { PollCardFields } from './PollCardFields'

type Props = {
  client: Client
  projectID: string
  initial: Source | null
  catalog: Catalog
  infra?: Infra
  refresh: () => void
  onSaved: (source: Source) => void
  libraryOpen: boolean
  onTitle: (name: string) => void
  onChooseComponent: () => void
  close: () => void
}
type FocusRequest = { section: string; field?: string }
type FormControl = HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement
const controlSelector = 'input, select, textarea, button, [tabindex]'

function InspectorSection({ id, selected, title, remove, children }: {
  id: string
  selected: string
  title: string
  remove?: () => void
  children: ReactNode
}) {
  return (
    <section className="grid min-w-0 content-start gap-4 [&[hidden]]:hidden" data-inspector={id} hidden={selected !== id} aria-label={title}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold" tabIndex={-1} data-inspector-heading>{title}</h2>
        {remove && <Button variant="ghost" size="2" color="red" type="button" className="nodrag" onClick={remove}>Remove card</Button>}
      </div>
      {children}
    </section>
  )
}

export function Builder({ client, projectID, initial, catalog, infra, refresh, close, onSaved, libraryOpen, onTitle, onChooseComponent }: Props) {
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const [source, setSource] = useState(initial)
  const [name, setName] = useState(initial?.name ?? '')
  const [draft, setDraft] = useState<Draft>(() =>
    initial
      ? { ...initialDraft(initial.source_type), ...initial.draft, source_type: initial.source_type }
      : initialDraft('api_poll'),
  )
  const [selected, setSelected] = useState('')
  const [inspectorOpen, setInspectorOpen] = useState(false)
  useEffect(() => onTitle(name), [onTitle, name])
  const [focusRequest, setFocusRequest] = useState<FocusRequest>()
  const formRef = useRef<HTMLFormElement>(null)
  const invalidRef = useRef<FormControl>(null)
  const [positions, setPositions] = useState(() => readPositions(projectID, initial?.id))
  const positionsRef = useRef(positions)
  const [sample, setSample] = useState<Sample>()
  const [importing, setImporting] = useState(false)
  const [created, setCreated] = useState<Resource[]>([])
  const [confirmed, setConfirmed] = useState(false)
  const [dirty, setDirty] = useState(false)
  const { run, feedback, busy, clear } = useTask()
  const poll = draft.source_type === 'api_poll'
  const change = (patch: Partial<Draft>) => {
    if ('url' in patch) setSample(undefined)
    clear()
    setConfirmed(false)
    setDirty(true)
    setDraft(current => ({ ...current, ...patch }))
  }
  const props = {
    draft, change, client, setImporting,
    catalog: {
      ...catalog,
      credentials: [...catalog.credentials, ...created.filter(c => !catalog.credentials.some(item => item.id === c.id))],
    },
    onCredential: (credential: Resource) => {
      setCreated(items => [...items, credential])
      refresh()
    },
  }
  const issue = sourcePublishIssue(draft)
  const ready = infra?.status === 'ready'
  const triggers = draft.triggers ?? []
  const actions = draft.actions ?? []
  const fields = draft.mapping?.fields ?? []
  const cards = flowCards(draft, name)
  const resolvedPositions = layoutCards(cards, positions)
  const missingSource = !name.trim() || (poll ? !draft.url.trim() : !draft.webhook?.path_suffix || !draft.webhook.credential_ref)
  const missingLink = triggers.some(trigger => !trigger.actions?.some(id => actions.some(action => action.id === id)))
  const incompleteAction = actions.some(action => !action.name.trim() || !action.url.trim())
  let nextStep = 'Review the flow, then publish to start processing events.'
  if (missingSource) nextStep = poll ? 'Set the source name and request URL. Test the API to get a sample.' : 'Set the source name, webhook path, and authentication in Source settings.'
  else if (!fields.length) nextStep = 'Open Mapping to choose fields from a JSON sample. For ingestion only, go straight to Review and publish.'
  else if (issue?.section === 'mapping') nextStep = issue.message
  else if (!triggers.length) nextStep = 'Add a trigger to decide when an HTTP action should run.'
  else if (!actions.length) nextStep = 'Add an HTTP action and enter its destination URL.'
  else if (incompleteAction) nextStep = 'Give each HTTP action a name and destination URL.'
  else if (missingLink) nextStep = 'Drag from “Trigger matched” on a trigger to the matching dot on an HTTP action.'
  else if (issue) nextStep = issue.message

  function inspect(section: string, field?: string) {
    invalidRef.current = null
    setSelected(section)
    setInspectorOpen(true)
    setFocusRequest({ section, field })
  }

  function select(section: string) {
    setSelected(section)
    setInspectorOpen(false)
  }

  useEffect(() => {
    if (!focusRequest) return
    const { section, field } = focusRequest
    const invalid = invalidRef.current
    const panel = Array.from(formRef.current?.querySelectorAll<HTMLElement>('[data-inspector]') ?? [])
      .find(element => element.dataset.inspector === section)
    const mark = field && panel?.querySelector<HTMLElement>(`[data-publish-field="${field}"]`)
    const control = invalid || (mark && (mark.matches(controlSelector) ? mark : mark.querySelector<HTMLElement>(controlSelector)))
    if (control) {
      for (let parent = control.parentElement; parent && parent !== panel; parent = parent.parentElement) {
        if (parent instanceof HTMLDetailsElement) parent.setAttribute('open', '')
      }
      control.focus()
      invalid?.reportValidity()
    } else {
      panel?.querySelector<HTMLElement>('[data-inspector-heading]')?.focus()
    }
  }, [focusRequest])

  function updatePositions(next: Positions, commit = true) {
    positionsRef.current = next
    setPositions(next)
    if (commit && source) savePositions(projectID, source.id, next)
  }

  function addCard(kind: 'trigger' | 'action', position?: Point) {
    let id: string
    if (kind === 'trigger') {
      const trigger = newTrigger(triggers)
      id = triggerCard(trigger.id)
      change({ triggers: [...triggers, trigger] })
    } else {
      const action = newAction(actions)
      id = actionCard(action.id)
      change({ actions: [...actions, action] })
    }
    if (position) updatePositions({ ...positionsRef.current, [id]: position })
    select(id)
    return id
  }

  function deleteCard(id: string, patch: Partial<Draft>) {
    change(patch)
    const next = { ...positionsRef.current }
    delete next[id]
    updatePositions(next)
    inspect('mapping')
  }

  function patchAction(id: string, value: Partial<Action>) {
    change({ actions: actions.map(action => action.id === id ? { ...action, ...value } : action) })
  }

  function patchTrigger(id: string, value: Partial<Trigger>) {
    change({ triggers: triggers.map(trigger => trigger.id === id ? { ...trigger, ...value } : trigger) })
  }

  function changeName(value: string) {
    setName(value)
    change({})
  }

  function cardFields(card: Card) {
    if (card.kind === 'source') {
      return (
        <>
          {poll ? <PollCardFields {...props} /> : (
            <label className={fieldLabel}>
              Webhook path
              <TextField.Root value={draft.webhook?.path_suffix ?? ''} placeholder="alerts/production" onChange={event => {
                if (draft.webhook) change({ webhook: { ...draft.webhook, path_suffix: event.target.value.replace(/^\/+/, '') } })
              }} />
            </label>
          )}
        </>
      )
    }
    if (card.kind === 'mapping') {
      return (
        <>
          <label className={fieldLabel}>Record selector
            <TextField.Root className="nodrag min-w-0" value={draft.mapping?.record_selector ?? '$'} onChange={e => change({ mapping: {
              fields: [], entity_key: [], ...draft.mapping, record_selector: e.target.value,
            } })} />
          </label>
          <label className={fieldLabel}>Mapped fields
            <Button variant="soft" size="2" color="gray" type="button" className="!justify-between nodrag" onClick={() => inspect(card.id)}>
              {fields.length ? card.detail : 'Choose fields…'}<FlowIcon name="list" />
            </Button>
          </label>

        </>
      )
    }
    if (card.kind === 'trigger') {
      const trigger = triggers.find(item => triggerCard(item.id) === card.id)
      if (!trigger) return null
      return (
        <>
          <label className={fieldLabel}>
            Name
            <TextField.Root className="nodrag min-w-0" value={trigger.name} placeholder="Alert starts firing" onChange={event => patchTrigger(trigger.id, { name: event.target.value })} />
          </label>
          <Button variant="soft" size="2" color="gray" type="button" className="nodrag" onClick={() => inspect(card.id)}>{trigger.conditions?.length ? `Edit conditions · ${card.detail}` : 'Add conditions'}</Button>
          {!trigger.conditions?.length && <p>Matches every record.</p>}
        </>
      )
    }
    const action = actions.find(item => actionCard(item.id) === card.id)
    if (!action) return null
    return (
      <>
        <label className={fieldLabel}>
          Name
          <TextField.Root className="nodrag min-w-0" value={action.name} placeholder="Notify the team" onChange={event => patchAction(action.id, { name: event.target.value })} />
        </label>
        <label className={fieldLabel}>
          Destination URL
          <TextField.Root className="nodrag min-w-0" value={action.url} type="url" placeholder="https://…" onChange={event => patchAction(action.id, { url: event.target.value })} />
        </label>
        <Choice label="Method" value={action.method || 'POST'} options={methods} onChange={method => patchAction(action.id, { method })} />
      </>
    )
  }

  function changeSourceType(type: string) {
    const next = initialDraft(type === 'webhook' ? 'webhook' : 'api_poll')
    setDraft({
      ...next,
      mapping: draft.mapping,
      triggers: draft.triggers,
      actions: draft.actions,
      raw_retention: draft.raw_retention,
    })
    clear()
    setConfirmed(false)
    setDirty(true)
    setSample(undefined)
  }

  function updateLinks(links: Pick<Link, 'source' | 'target'>[], connect: boolean) {
    const next = links.reduce((current, link) => changeLink(current, link.source, link.target, connect), draft)
    if (next !== draft) change({ triggers: next.triggers })
  }

  function publishFieldsAreValid(form: HTMLFormElement) {
    const invalid = form.querySelector<FormControl>(
      '[data-inspector] :is(input, select, textarea):invalid',
    )
    if (!invalid) return true
    const section = invalid.closest<HTMLElement>('[data-inspector]')?.dataset.inspector ?? 'source'
    invalidRef.current = invalid
    setSelected(section)
    setInspectorOpen(true)
    setFocusRequest({ section })
    return false
  }

  async function submit(action: string) {
    if (!name.trim()) {
      inspect('source', 'source-name')
      throw Error('Name your source first.')
    }
    if (action === 'publish' && (!confirmed || issue || !ready))
      throw Error(issue?.message || 'Check that Data storage shows “Ready”, then confirm you want to publish.')
    if (action === 'test' && !draft.url.trim()) {
      inspect('source', 'request-url')
      throw Error('Enter a request URL.')
    }
    const payload = draft.webhook
      ? {
          ...draft,
          webhook: {
            ...draft.webhook,
            path_suffix: draft.webhook.path_suffix.trim().replace(/^\/+|\/+$/g, ''),
          },
        }
      : draft
    const saved = await client.save(source?.id ?? '', name.trim(), payload)
    if (!source) savePositions(projectID, saved.id, positionsRef.current)
    setDraft(payload)
    setSource(saved)
    if (mounted.current) onSaved(saved)
    setName(saved.name)
    setDirty(false)
    setConfirmed(false)
    refresh()
    if (action === 'test') {
      setSample(undefined)
      const result = await client.test(saved.id)
      setSample(result)
      inspect('mapping')
      return `Draft saved. Test returned HTTP ${result.status}.`
    }
    if (action === 'publish') {
      const result = await client.publish(saved.id)
      setSource({ ...saved, status: result.status, active_version: result.version })
      refresh()
      return `Version ${result.version} published.`
    }
    return 'Draft saved.'
  }
  return (
    <form
      className="min-h-0 flex-1"
      ref={formRef}
      noValidate
      onKeyDown={(e) => {
        if (e.key === 'Enter' && e.target instanceof HTMLInputElement) e.preventDefault()
      }}
      onSubmit={(e) => {
        e.preventDefault()
        const action = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('value') || 'save'
        if (action === 'publish' && !publishFieldsAreValid(e.currentTarget)) return
        run(() => submit(action))
      }}
    >
      <fieldset disabled={busy || importing} className="h-full min-w-0">
        <div className="relative h-full">
          <FlowCanvas
            close={close} libraryOpen={libraryOpen} lockedType={source?.source_type}
            choose={kind => {
              onChooseComponent()
              if (kind === 'mapping') inspect('mapping')
              if (kind === 'api_poll' || kind === 'webhook') {
                if (kind !== draft.source_type && !source) changeSourceType(kind)
                inspect('source')
              }
            }}
            toolbar={<>
              <div className="absolute right-2 top-2 z-10 flex max-w-[95%] flex-wrap items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 p-1.5">
                {source && <Badge status={source.status} />}
                {source?.active_version && <span>v{source.active_version}</span>}
                {source && ['active', 'paused'].includes(source.status) && (
                  <Button variant="soft" size="2" color="gray"
                    type="button"
                    className="nodrag"
                    onClick={() =>
                      run(async () => {
                        const result = await client.status(
                          source.id,
                          source.status === 'active' ? 'pause' : 'resume',
                        )
                        setSource({ ...source, status: result.status })
                        refresh()
                      })
                    }
                  >
                    {source.status === 'active' ? 'Pause source' : 'Resume source'}
                  </Button>
                )}
                <Button variant="soft" size="2" color="gray" type="button" className="nodrag" onClick={() => inspect('review')}><FlowIcon name="play" /> Review</Button>
                <Button variant="solid" size="2" className="nodrag" type="submit" value="save">Save draft</Button>
              </div>
              {(feedback || dirty) && <div className="absolute bottom-14 left-3 z-10 rounded bg-zinc-800 px-2 py-1 text-xs">{feedback ?? <span role="status">Unsaved changes</span>}</div>}
            </>}
            cards={cards}
            links={flowLinks(draft)}
            positions={resolvedPositions}
            selected={selected}
            disabled={busy || importing}
            nextStep={nextStep}
            inspect={inspect}
            select={select}
            renderFields={cardFields}
            add={addCard}
            move={(moved, commit) => updatePositions({ ...positionsRef.current, ...moved }, commit)}
            canConnect={link => canConnect(draft, link.source, link.target)}
            connect={link => updateLinks([link], true)}
            disconnect={links => updateLinks(links, false)}
          />
          <Dialog.Root open={inspectorOpen} onOpenChange={setInspectorOpen}>
            <Dialog.Overlay className="fixed inset-0 z-30 bg-black/25" />
            <Dialog.Content aria-describedby={undefined} onOpenAutoFocus={event => event.preventDefault()}
              className="absolute inset-y-2 right-2 z-40 w-[min(430px,calc(100%-16px))] overflow-y-auto rounded-xl border border-zinc-700 bg-zinc-900 p-4 shadow-2xl">
              <Dialog.Title className="sr-only">Card settings</Dialog.Title>
              <div className="flex justify-end"><Dialog.Close asChild><IconButton type="button" variant="ghost" color="gray" aria-label="Close settings"><X size={18} /></IconButton></Dialog.Close></div>
            <InspectorSection id="source" selected={selected} title="Source settings">
              <div className={fieldGrid}>
                <label className={fieldLabel}>
                  Source name
                  <TextField.Root className="nodrag min-w-0"
                    required
                    data-publish-field="source-name"
                    readOnly={!!source}
                    value={name}
                    onChange={(e) => changeName(e.target.value)}
                    placeholder="Production alerts"
                  />
                </label>
                <label className={fieldLabel}>
                  Source type
                  <select className={nativeControl}
                    disabled={!!source}
                    value={draft.source_type}
                    onChange={(e) => changeSourceType(e.target.value)}
                  >
                    <option value="api_poll">API poll — fetch data on a schedule</option>
                    <option value="webhook">Webhook — receive data from another app</option>
                  </select>
                </label>
              </div>
              <Request {...props} base={infra?.webhook_base_url ?? ''} />
              {poll && (
                <div className={formRow}>
                  <Button variant="soft" size="2" color="gray" type="submit" className="nodrag" value="test">
                    Save draft and test API
                  </Button>
                  <p>This sends a real request to the API but won’t run your delivery actions.</p>
                </div>
              )}
            </InspectorSection>
            <InspectorSection id="mapping" selected={selected} title="Map incoming fields">
              <MappingEditor {...props} sourceID={source?.id} sample={sample} setSample={setSample} />
            </InspectorSection>
            {triggers.map(trigger => (
              <InspectorSection
                key={trigger.id}
                id={triggerCard(trigger.id)}
                selected={selected}
                title="Trigger settings"
                remove={() => deleteCard(triggerCard(trigger.id), { triggers: triggers.filter(item => item.id !== trigger.id) })}
              >
                <TriggerEditor trigger={trigger} fields={fields} actions={actions} patch={value => patchTrigger(trigger.id, value)} />
              </InspectorSection>
            ))}
            {actions.map(action => (
              <InspectorSection
                key={action.id}
                id={actionCard(action.id)}
                selected={selected}
                title="HTTP action settings"
                remove={() => deleteCard(actionCard(action.id), removeAction(draft, action.id))}
              >
                <ActionEditor {...props} action={action} fields={fields.map(field => field.name).filter(Boolean)} patch={value => patchAction(action.id, value)} />
              </InspectorSection>
            ))}
            <InspectorSection id="review" selected={selected} title="Review and publish">
              <strong>
                {name || 'Untitled'} ·{' '}
                {poll ? `Poll every ${draft.interval_sec}s` : `Webhook /${draft.webhook?.path_suffix}`} ·{' '}
                Keep original data for {draft.raw_retention || '7d'}
              </strong>
              <p>
                {draft.mapping?.fields?.length ?? 0} fields · {draft.actions?.length ?? 0} actions ·{' '}
                {draft.triggers?.length ?? 0} triggers
              </p>
              <details>
                <summary className="cursor-pointer font-medium text-neutral-300">View source settings as JSON</summary>
                <pre className="max-h-96 overflow-auto rounded bg-zinc-950 p-3 text-xs">{JSON.stringify(draft, null, 2)}</pre>
              </details>
              {issue && (
                <div className="rounded-md bg-amber-950 p-3 text-amber-200 grid min-w-0 content-start gap-4">
                  <p>{issue.message}</p>
                  <div>
                    <Button variant="ghost" size="2" color="gray" type="button" className="nodrag" onClick={() => inspect(
                      issue.section === 'trigger' ? triggerCard(issue.triggerID) : issue.section,
                      issue.field,
                    )}>Open settings</Button>
                  </div>
                </div>
              )}
              {!ready && <p className="rounded-md bg-amber-950 p-3 text-amber-200">You can save a draft now. To publish, wait until Data storage shows “Ready”.</p>}
              {!issue && ready && (
                <Check
                  label="I understand that publishing activates this version and can send real requests."
                  checked={confirmed}
                  onChange={setConfirmed}
                />
              )}
              <div>
                <Button variant="solid" size="2" className="nodrag" type="submit" value="publish" disabled={!confirmed || !!issue || !ready}>
                  Publish source
                </Button>
              </div>
            </InspectorSection>
            </Dialog.Content>
          </Dialog.Root>
        </div>
      </fieldset>
    </form>
  )
}
