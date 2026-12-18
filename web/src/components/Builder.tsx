import { NativeSelect, TextInput } from '@mantine/core'
import { lazy, Suspense, useState } from 'react'
import type { Client, ProjectRole } from '../api'
import {
  initialDraft,
  publishIssue,
  type Catalog,
  type Draft,
  type Infra,
  type Resource,
  type Sample,
  type Source,
} from '../model'
import { Badge, Check } from './Shared'
import { useTask } from './helpers'
import { Request } from './Request'
import { MappingEditor } from './Mapping'
import { Actions, Triggers } from './Rules'

const VisualBuilder = lazy(() => import('./flow/VisualBuilder'))

type Props = {
  client: Client
  role: ProjectRole
  initial: Source | null
  catalog: Catalog
  infra?: Infra
  refresh: () => void
  close: () => void
}
function useSourceEditor({ client, role, initial, catalog, infra, refresh }: Props) {
  const [source, setSource] = useState(initial)
  const archived = initial?.status === 'archived' || source?.status === 'archived'
  const readOnly = archived || (role !== 'admin' && role !== 'operator')
  const [name, setName] = useState(initial?.name ?? '')
  const [draft, setDraft] = useState<Draft>(() =>
    initial
      ? { ...initialDraft(initial.source_type), ...initial.draft, source_type: initial.source_type }
      : initialDraft('api_poll'),
  )
  const [sample, setSample] = useState<Sample>()
  const [importing, setImporting] = useState(false)
  const [created, setCreated] = useState<Resource[]>([])
  const [confirmed, setConfirmed] = useState(false)
  const [dirty, setDirty] = useState(false)
  const { run, feedback, busy, clear } = useTask()
  const poll = draft.source_type === 'api_poll'
  const change = (patch: Partial<Draft>) => {
    if (readOnly) return
    if ('url' in patch) setSample(undefined)
    clear()
    setConfirmed(false)
    setDirty(true)
    setDraft({ ...draft, ...patch })
  }
  const props = {
    draft, change, client, setImporting, readOnly,
    catalog: {
      ...catalog,
      credentials: [...catalog.credentials, ...created.filter(c => !catalog.credentials.some(item => item.id === c.id))],
    },
    onCredential: (credential: Resource) => {
      setCreated(items => [...items, credential])
      refresh()
    },
  }
  const issue = publishIssue(draft)
  const ready = infra?.status === 'ready'
  async function submit(action: string) {
    if (!name.trim()) throw Error('Name your source first.')
    if (action === 'publish' && (!confirmed || issue || !ready))
      throw Error(issue || 'Check that Data storage shows “Ready”, then confirm you want to publish.')
    if (action === 'test' && !draft.url.trim()) throw Error('Enter a request URL.')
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
    setDraft(payload)
    setSource(saved)
    setName(saved.name)
    setDirty(false)
    setConfirmed(false)
    refresh()
    if (action === 'test') {
      setSample(undefined)
      const result = await client.test(saved.id)
      setSample(result)
      document.getElementById('mapping')?.scrollIntoView()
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
  function switchType(type: Draft['source_type'], layout = draft.layout) {
    if (readOnly || source || draft.source_type === type) return
    setDraft({
      ...initialDraft(type),
      mapping: draft.mapping, triggers: draft.triggers, actions: draft.actions,
      raw_retention: draft.raw_retention, layout,
    })
    clear()
    setConfirmed(false)
    setDirty(true)
    setSample(undefined)
  }
  return { source, setSource, name, setName, draft, change, props, switchType, sample, setSample, archived,
    confirmed, setConfirmed, dirty, run, feedback, busy, importing, poll, issue, ready, submit }
}

export function Builder(options: Props) {
  const { client, initial, infra, refresh, close } = options
  const [mode, setMode] = useState<'form' | 'visual' | 'choose'>(initial ? 'form' : 'choose')
  const { source, setSource, name, setName, draft, change, props, switchType, sample, setSample, archived,
    confirmed, setConfirmed, dirty, run, feedback, busy, importing, poll, issue, ready, submit } = useSourceEditor(options)
  const { readOnly } = props
  if (readOnly && !source) return (
    <section className="stack">
      <div><button className="link" onClick={close}>← Back to event sources</button></div>
      <p>Only project admins and operators can create event sources.</p>
    </section>
  )
  if (mode === 'choose') return (
    <section className="stack">
      <div><button className="link" onClick={close}>← Back to event sources</button></div>
      <h2>How would you like to build your event source?</h2>
      <div className="grid">
        <button className="panel stack builder-choice" onClick={() => setMode('form')}>
          <strong>Form builder</strong><span>Follow five steps from connection to publication.</span>
        </button>
        <button className="panel stack builder-choice" onClick={() => setMode('visual')}>
          <strong>Visual builder</strong><span>Arrange components, edit settings inline and connect triggers to actions.</span>
        </button>
      </div>
    </section>
  )
  function rename(value: string) {
    if (readOnly) return
    setName(value)
    change({})
  }
  const sourceFields = (
    <>
      <div className="grid">
        {mode === 'form' && <label>
          Source name
          <TextInput required readOnly={!!source} value={name} placeholder="Production alerts"
            onChange={e => rename(e.target.value)} />
        </label>}
        <label>
          Source type
          <NativeSelect disabled={!!source} value={draft.source_type}
            onChange={e => switchType(e.target.value as Draft['source_type'])}>
            <option value="api_poll">API poll — fetch data on a schedule</option>
            <option value="webhook">Webhook — receive data from another app</option>
          </NativeSelect>
        </label>
      </div>
      <Request {...props} base={infra?.webhook_base_url ?? ''} />
      {!readOnly && poll && (
        <div className="line">
          <button className="ghost" value="test" formNoValidate>Save draft and test API</button>
          <p>This sends a real request to the API but won’t run your delivery actions.</p>
        </div>
      )}
    </>
  )
  const mappingFields = (
    <MappingEditor {...props} sourceID={source?.id} sample={sample} setSample={setSample} />
  )
  return (
    <form
      onKeyDown={(e) => {
        if (e.key === 'Enter' && e.target instanceof HTMLInputElement) e.preventDefault()
      }}
      onSubmit={(e) => {
        e.preventDefault()
        if (readOnly) return
        const action = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('value') || 'save'
        run(() => submit(action))
      }}
    >
      <fieldset disabled={busy || importing} className="stack">
        <div className="row">
          <button className="link" type="button" onClick={close}>
            ← Back to event sources
          </button>
          <div className="line">
            <div className="visibility-tabs" role="group" aria-label="Builder view">
              <button type="button" aria-pressed={mode === 'form'} onClick={() => setMode('form')}>Form builder</button>
              <button type="button" aria-pressed={mode === 'visual'} onClick={() => setMode('visual')}>Visual builder</button>
            </div>
            {source && <Badge status={archived ? 'archived' : source.status} />}
            {source?.active_version && <span>v{source.active_version}</span>}
            {!readOnly && source && ['active', 'paused'].includes(source.status) && (
              <button
                type="button"
                className="ghost"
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
              </button>
            )}
          </div>
        </div>
        {readOnly && <p>{archived ? 'Archived sources are read-only.' : 'You have read-only access to this source.'}</p>}
        {mode === 'visual' ? (
          <Suspense fallback={<p>Loading canvas…</p>}>
            <VisualBuilder editor={props} name={name} rename={rename} locked={!!source} disabled={busy || importing}
              switchType={switchType} sourceFields={sourceFields} mappingFields={mappingFields} />
          </Suspense>
        ) : <fieldset className="stack" disabled={readOnly}>
        <section className="panel stack">
          <h2>01 · Connect a webhook or API</h2>
          <p>{poll ? 'Ingestra will request data from this API on the schedule you set.' : 'After you publish, give the webhook URL to the app that sends you events.'}</p>
          {sourceFields}
        </section>
        <section className="panel stack" id="mapping">
          <h2>02 · Map incoming fields</h2>
          {mappingFields}
        </section>
        <section className="panel stack">
          <h2>03 · Choose where to send data</h2>
          <p>An action sends an HTTP request to another app. Add one for each destination, then link it to a trigger in step 4.</p>
          <Actions {...props} />
        </section>
        <section className="panel stack">
          <h2>04 · Set triggers for your actions</h2>
          <p>A trigger decides when to run an action. For example, notify the shipping team when an order’s status changes to “paid”.</p>
          <Triggers {...props} />
        </section>
        </fieldset>}
        <section className="panel stack">
          <h2>{mode === 'form' && '05 · '}{readOnly ? 'Source settings' : 'Review & publish'}</h2>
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
            <summary>View source settings as JSON</summary>
            <pre>{JSON.stringify(draft, null, 2)}</pre>
          </details>
          {!readOnly && issue && <p className="warn">{mode === 'visual'
            ? issue.replace('step 1', 'the source').replace('step 2', 'field mapping') : issue}</p>}
          {!readOnly && !ready && <p className="warn">You can save a draft now. To publish, wait until Data storage shows “Ready”.</p>}
          {!readOnly && !issue && ready && (
            <Check
              label="I understand that publishing activates this version and can send real requests."
              checked={confirmed}
              onChange={setConfirmed}
            />
          )}
          {!readOnly && <div>
            <button value="publish" disabled={!confirmed || !!issue || !ready}>
              Publish source
            </button>
          </div>}
        </section>
        {!readOnly && <div className="panel row dock">
          <div>
            {feedback ?? <span>{dirty ? 'Unsaved changes' : source ? 'Saved draft' : 'New draft'}</span>}
          </div>
          <button value="save" formNoValidate>
            Save draft
          </button>
        </div>}
      </fieldset>
    </form>
  )
}
