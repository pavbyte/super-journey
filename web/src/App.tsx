import { TextField, Popover, Avatar, Button } from '@radix-ui/themes'
import { fieldLabel, formRow, panelStack } from './components/layout'
import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, projectApi, type Project, type User } from './api'
import { Badge, Table } from './components/Shared'
import { useTask } from './components/helpers'
import { Infrastructure } from './components/Infrastructure'
import { Resources } from './components/Resources'
import type { Source } from './model'
import { AuthPage, Landing, Logo } from './pages/Public'
import { Navigate, Route, Routes, useLocation, useNavigate, useParams } from 'react-router-dom'
import { Navigation } from './components/Navigation'
import { navigation, type Tab } from './navigation'
import { Copy, RefreshCw, Search, Timer, CircleAlert, Workflow } from 'lucide-react'
const Builder = lazy(() => import('./components/Builder').then(({ Builder }) => ({ default: Builder })))

const tabIcons = Object.fromEntries(navigation.map(item => [item.tab, item.icon])) as Record<Tab, typeof Workflow>
const pages: Record<Tab, { title: string; hint: string; description: string }> = {
  Overview: {
    title: 'Overview', hint: 'Project health at a glance',
    description: 'See which sources are active, what arrived recently and how many deliveries need attention.',
  },
  Sources: {
    title: 'Event sources', hint: 'Webhooks, APIs and rules',
    description: 'Open a source to choose what data to receive, which fields to use and when to send a request.',
  },
  Credentials: {
    title: 'Credentials', hint: 'API keys, tokens and passwords',
    description: 'Save a secret once, then select it by name when you set up a source, action or proxy.',
  },
  Proxies: {
    title: 'Proxies', hint: 'Network routes for requests',
    description: 'Requests go directly to their destination by default. Add a proxy only if your network requires one.',
  },
  Events: {
    title: 'Incoming events', hint: 'What your sources received',
    description: 'Check whether an event arrived. To find the requests it triggered, search Outgoing deliveries for its correlation ID.',
  },
  'Delivery jobs': {
    title: 'Outgoing deliveries', hint: 'Attempts, retries and failures',
    description: 'Each row tracks one action. Attempts shows how many times Ingestra tried to send it out of the maximum allowed.',
  },
  Infrastructure: {
    title: 'Data storage', hint: 'Postgres and Kafka settings',
    description: 'Use the default Postgres database and Kafka broker, or connect your own for this project.',
  },
}

function NavIcon({ d: Icon }: { d: typeof Workflow }) {
  return <Icon size={17} className="inline-block shrink-0 align-text-bottom" aria-hidden="true" />
}

function useData<T>(load: () => Promise<T>, revision: number, enabled = true, poll = false, retain = false) {
  const [result, setResult] = useState<{ data: T; revision: number }>()
  const [error, setError] = useState('')
  useEffect(() => {
    if (!enabled) return
    let stopped = false
    let timer: number | undefined
    async function refresh() {
      try {
        const result = await load()
        if (!stopped) {
          setResult({ data: result, revision })
          setError('')
        }
      } catch (e) {
        if (!stopped) setError(e instanceof Error ? e.message : 'Could not load data.')
      } finally {
        if (!stopped && poll) timer = window.setTimeout(refresh, 5000)
      }
    }
    refresh()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [load, revision, enabled, poll])
  return { data: retain || result?.revision === revision ? result?.data : undefined, error }
}

export default function App() {
  const [user, setUser] = useState<User | null>()
  const go = useNavigate()
  const location = useLocation()
  useEffect(() => {
    let live = true
    api
      .me()
      .then((u) => {
        if (live) setUser(u)
      })
      .catch(() => {
        if (live) setUser(null)
      })
    return () => {
      live = false
    }
  }, [])
  if (user === undefined) return <div className="grid min-h-dvh place-items-center"><Logo /></div>
  const returnTo = location.state?.from
  const entry = typeof returnTo === 'string' && returnTo.startsWith('/app/') ? returnTo : '/app'
  const authPage = (mode: 'login' | 'signup') => user ? <Navigate replace to={entry} /> :
    <AuthPage key={mode} mode={mode} go={go} onAuthed={setUser} />
  return <Routes>
    <Route path="/" element={user ? <Navigate replace to="/app" /> : <Landing go={go} />} />
    <Route path="/login" element={authPage('login')} />
    <Route path="/signup" element={authPage('signup')} />
    <Route path="/app/:projectID?/:page?/:sourceID?" element={user ?
      <Workspace user={user} logout={() => { setUser(null); go('/', { replace: true }) }} /> :
      <Navigate to="/login" replace state={{ from: location.pathname }} />} />
    <Route path="*" element={<Navigate replace to={user ? '/app' : '/'} />} />
  </Routes>
}

function Shell({ top, project, title, nav, tools, editor, children }: {
  top: ReactNode; project?: ReactNode; title?: string; nav?: ReactNode; tools?: ReactNode; editor?: boolean; children: ReactNode
}) {
  return <div className="flex h-dvh flex-col overflow-hidden bg-zinc-950 text-sm text-zinc-100">
    <header className="relative flex h-[52px] shrink-0 items-center justify-between gap-2 border-b border-zinc-700 bg-zinc-900 px-3">
      <Logo />
      {title && <div className="absolute left-1/2 flex max-w-[48%] -translate-x-1/2 items-center gap-2">
        {project}<span className="text-zinc-500">/</span><Workflow size={21} className="shrink-0 rounded bg-neutral-200 p-0.5 text-zinc-900" />
        <strong className="truncate">{title}</strong></div>}
      <div className="flex items-center gap-2">{tools}{top}</div>
    </header>
    <div className="relative flex min-h-0 flex-1">{nav}
      <main className={editor ? 'relative flex min-w-0 flex-1 flex-col' : 'min-w-0 flex-1 overflow-auto p-4 sm:p-7'}>
        {editor ? children : <div className="mx-auto grid max-w-6xl gap-5">{children}</div>}
      </main>
    </div>
  </div>
}

function Workspace({ user, logout }: { user: User; logout: () => void }) {
  const [projects, setProjects] = useState<Project[]>()
  const { projectID: id = '', page, sourceID } = useParams()
  const go = useNavigate()
  const selectedPage = navigation.find(item => item.slug === page)
  const projectPath = (projectID: string) => '/app/' + encodeURIComponent(projectID) + '/' + (selectedPage?.slug ?? 'overview')
  const [creating, setCreating] = useState(false)
  const [copyStatus, setCopyStatus] = useState('')
  const [error, setError] = useState('')
  const { run, busy, feedback, clear } = useTask()
  const canCreate = user.role !== 'viewer'
  useEffect(() => {
    let live = true
    api
      .projects()
      .then((r) => {
        if (live) {
          setProjects(r.projects ?? [])
        }
      })
      .catch((e) => {
        if (live) setError(e.message)
      })
    return () => {
      live = false
    }
  }, [])
  const current = projects?.find((p) => p.id === id)
  const project = !!projects?.length && (
        <label className="min-w-0 max-w-[22vw]">
          <select className="max-w-full truncate rounded bg-transparent text-zinc-300"
            aria-label="Current project"
            value={id}
            disabled={busy}
            onChange={(e) => {
              go(projectPath(e.target.value))
              setCopyStatus('')
              setCreating(false)
              clear()
            }}
          >
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )
  const top = (
    <Popover.Root>
      <Popover.Trigger>
        <button type="button" className="rounded-full" aria-label={`Account: ${user.email}`} onClick={() => setCopyStatus('')}>
          <Avatar size="1" radius="full" fallback={user.email.slice(0, 1).toUpperCase()} />
        </button>
      </Popover.Trigger>
      <Popover.Content align="end" aria-label="Account details" className="w-72 max-w-[95vw] space-y-2">
        <div className="grid gap-1 border-b border-zinc-700 p-3">
          <strong>{user.email}</strong>
          <p>{user.role === 'admin' ? 'Platform admin' : user.role}</p>
        </div>
        {current && <div className="grid gap-1 border-b border-zinc-700 p-3">
          <strong>{current.name}</strong>
          <div className="flex items-center gap-2 text-xs text-zinc-300">
            <span>Project ID: <code>{id}</code></span>
            <Button variant="ghost" size="2" color="gray" type="submit" className="nodrag" title="Copy project ID" aria-label="Copy project ID"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(id)
                  setCopyStatus('Project ID copied')
                } catch { setCopyStatus('Select the ID above to copy it manually.') }
              }}>
              <NavIcon d={Copy} />
            </Button>
          </div>
          <p role="status">{copyStatus}</p>
        </div>}
        {projects && canCreate && (
          <Popover.Close><Button type="button" disabled={busy}
            onClick={() => { clear(); setCreating(!creating) }}>
            {creating ? 'Cancel new project' : 'New project'}
          </Button></Popover.Close>
        )}
        <Popover.Close><Button type="button" variant="soft" color="gray" disabled={busy}
          onClick={() => run(async () => { await api.logout(); logout() })}>
          Sign out
        </Button></Popover.Close>
      </Popover.Content>
    </Popover.Root>
  )
  const lead = (
    <>
      {error && <p role="alert">{error}</p>}
      {creating && (
        <form
          className="rounded-xl border border-zinc-700 bg-zinc-900 p-5 flex flex-wrap items-end gap-3 [&>label]:grow"
          onSubmit={(e) => {
            e.preventDefault()
            const name = String(new FormData(e.currentTarget).get('name')).trim()
            run(async () => {
              if (!name) throw Error('Enter a project name.')
              const project = await api.createProject(name)
              setProjects([...(projects ?? []), project])
              go(projectPath(project.id))
              setCreating(false)
            })
          }}
        >
          <label className={fieldLabel}>
            Project name
            <TextField.Root className="nodrag min-w-0" name="name" required autoFocus placeholder="Production" />
          </label>
          <Button variant="solid" size="2" type="submit" className="nodrag" disabled={busy}>Create project</Button>
          <Button variant="soft" size="2" color="gray" className="nodrag" type="button" onClick={() => setCreating(false)}>Cancel</Button>
        </form>
      )}
      {feedback}
    </>
  )
  if (projects?.length && !current) return <Navigate replace to={projectPath(projects[0].id)} />
  if (current && (!selectedPage || (sourceID && selectedPage.tab !== 'Sources'))) return <Navigate replace to={projectPath(id)} />
  if (current && selectedPage) return <Dashboard tab={selectedPage.tab} sourceID={sourceID} key={id} id={id} project={project} top={top} lead={lead} />
  return (
    <Shell top={top} project={project}>
      {lead}
      {!projects && !error && <p className="text-zinc-400">Loading your projects…</p>}
      {projects && !creating && (
        <div className="rounded-xl border border-zinc-700 bg-zinc-900 p-5 grid justify-items-center gap-4 text-center">
          <div className="empty-visual" aria-hidden="true">
            <img src="/favicon.svg" width="40" height="38" alt="" />
          </div>
          <h2 className="text-lg font-semibold">Welcome to Ingestra</h2>
          <p>
            {canCreate
              ? 'A project keeps your event sources, credentials and delivery history together. Create one to connect your first webhook or API.'
              : 'Ask an administrator to add you to a project.'}
          </p>
          {canCreate && <Button variant="solid" size="2" type="submit" className="nodrag" onClick={() => setCreating(true)}>Create a project</Button>}
        </div>
      )}
    </Shell>
  )
}

function Dashboard({
  tab, sourceID, project,
  id,
  top,
  lead,
}: {
  id: string
  tab: Tab
  sourceID?: string
  project: ReactNode
  top: ReactNode
  lead: ReactNode
}) {
  const client = useMemo(() => projectApi(id), [id])
  const go = useNavigate()
  const base = '/app/' + encodeURIComponent(id)
  const [expanded, setExpanded] = useState(() => {
    try { return localStorage.getItem('ingestra.nav.expanded') === 'true' } catch { return false }
  })
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('All sources')
  const [revision, setRevision] = useState(0)
  const refresh = () => setRevision((n) => n + 1)
  const location = useLocation()
  const editorKey: string = location.state?.editorKey ?? location.key
  const [loaded, setLoaded] = useState<{ key: string; source: Source }>()
  const [loadError, setLoadError] = useState<{ key: string; message: string }>()
  const editing = sourceID === 'new' ? null : loaded?.key === editorKey && loaded.source.id === sourceID ? loaded.source : undefined
  const editor = tab === 'Sources' && !!sourceID
  useEffect(() => {
    if (!sourceID || sourceID === 'new' || editing) return
    let active = true
    client.getSource(sourceID).then(src => { if (active) setLoaded({ key: editorKey, source: src }) })
      .catch(e => { if (active) setLoadError({ key: editorKey, message: e.message }) })
    return () => { active = false }
  }, [client, sourceID, editing, editorKey])
  const [libraryOpen, setLibraryOpen] = useState(() => window.innerWidth > 680)
  const [flowTitle, setFlowTitle] = useState('')
  const studio = tab === 'Sources'
  const infra = useData(client.infra, revision, true, true, true)
  const live = tab === 'Overview' || tab === 'Sources'
  const resources = tab === 'Credentials' || tab === 'Proxies' || tab === 'Sources'
  const overview = useData(client.overview, revision, tab === 'Overview', true)
  const sources = useData(client.sources, revision, live || tab === 'Events', true)
  const credentials = useData(client.credentials, revision, resources)
  const proxies = useData(client.proxies, revision, resources)
  const events = useData(client.events, revision, tab === 'Events' || tab === 'Overview', true)
  const jobs = useData(client.jobs, revision, tab === 'Delivery jobs', true)
  const catalog = { credentials: credentials.data?.credentials ?? [], proxies: proxies.data?.proxies ?? [] }
  const list = sources.data?.sources ?? []
  const stats = overview.data
  const error =
    infra.error ||
    (live && sources.error) ||
    (resources && (credentials.error || proxies.error)) ||
    (tab === 'Overview' && overview.error) ||
    ((tab === 'Overview' || tab === 'Events') && events.error) ||
    (tab === 'Delivery jobs' && jobs.error)
  function navigate(next: Tab) {
    go(base + '/' + navigation.find(item => item.tab === next)!.slug)
  }
  function newSource() { go(base + '/sources/new') }
  function openSource(id: string) { go(base + '/sources/' + encodeURIComponent(id)) }
  const term = query.trim().toLowerCase()
  const matches = term ? (Object.keys(pages) as Tab[]).filter(t =>
    `${pages[t].title} ${pages[t].hint}`.toLowerCase().includes(term)) : []
  const visible = tab === 'Overview' ? list.filter(s =>
    (!term || `${s.name} ${s.id}`.toLowerCase().includes(term)) &&
    (filter === 'All sources' || filter === s.status || filter === s.source_type)) : list
  const nav = <Navigation base={base} expanded={expanded} toggle={() => {
    setExpanded(!expanded)
    try { localStorage.setItem('ingestra.nav.expanded', String(!expanded)) } catch { /* Storage is optional. */ }
  }} libraryOpen={libraryOpen} toggleLibrary={editor ? () => {
    setLibraryOpen(!libraryOpen)
    if (window.innerWidth < 640) setExpanded(false)
  } : undefined} />
  return (
    <Shell top={top} project={project} title={editor ? flowTitle || editing?.name || 'New Flow' : pages[tab].title}
      editor={editor} nav={nav} tools={
        <div className="flex items-center gap-1">
          {infra.data && (
            <Button variant="ghost" color="gray" className="max-md:!hidden" onClick={() => navigate('Infrastructure')}>
              {infra.data.mode === 'platform' ? 'Default storage' : 'Custom storage'} <Badge status={infra.data.status} />
            </Button>
          )}
          <Button variant="ghost" color="gray"  aria-label="Refresh data" title="Refresh data" onClick={refresh}>
            <NavIcon d={RefreshCw} />
          </Button>
        </div>
    }>
      {lead}
      {tab !== 'Overview' && !studio && <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div><h1 className="text-2xl font-semibold">{pages[tab].title}</h1><p>{pages[tab].description}</p></div>
      </div>}
      {!studio && infra.data?.mode === 'byo' && infra.data.status === 'ready' && (
        <p className="rounded-md bg-emerald-950 p-3 text-emerald-200">Pipeline data stored in your Kafka and Postgres</p>
      )}
      {error && <p role="alert">{error}</p>}
      {tab === 'Infrastructure' && infra.data && (
        <Infrastructure client={client} infra={infra.data} refresh={refresh} />
      )}
      {tab === 'Overview' && (
        <>
          <section className="mx-auto grid w-full max-w-2xl gap-4 py-5 [&>h1]:text-center">
            <h1 className="text-2xl font-semibold">Welcome to Ingestra</h1>
            <form className="grid gap-3 rounded-2xl border border-zinc-700 bg-zinc-900 p-4" role="search" onSubmit={e => {
              e.preventDefault()
              if (!term) return
              if (visible.length) openSource(visible[0].id)
              else if (matches.length) navigate(matches[0])
            }}>
              <TextField.Root className="nodrag min-w-0" type="search" value={query} aria-label="Search project"
                placeholder="Search event sources or jump to a page…"
                onChange={e => { setQuery(e.target.value); setFilter('All sources') }} />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <span><NavIcon d={Search} /> Project search</span>
                <Button variant="solid" size="2" type="submit" className="nodrag" disabled={!term || (!visible.length && !matches.length)}>Open first result ↗</Button>
              </div>
            </form>
            {term && <div className="grid gap-1">
              {visible.slice(0, 5).map(s => <Button variant="solid" size="2" type="submit" className="nodrag"  key={s.id} onClick={() => openSource(s.id)}>
                <NavIcon d={tabIcons.Sources} />{s.name}</Button>)}
              {matches.map(t => <Button variant="solid" size="2" type="submit" className="nodrag" key={t} onClick={() => navigate(t)}><NavIcon d={tabIcons[t]} />{pages[t].title}</Button>)}
              {!visible.length && !matches.length && <p>No matching sources or pages.</p>}
            </div>}
          </section>
          <Button variant="solid" size="2" type="submit" className="!h-auto !flex-wrap !justify-between !whitespace-normal !p-3 nodrag" onClick={() => navigate('Delivery jobs')}>
            <NavIcon d={tabIcons['Delivery jobs']} />
            <span><strong>Delivery activity</strong> · {stats?.jobs_pending ?? '—'} pending and {stats?.jobs_failed ?? '—'} failed</span>
            <span>View deliveries →</span>
          </Button>
          <div className="grid gap-3 md:grid-cols-3" aria-label="Quick actions">
            {[
              { title: 'Connect an event source', hint: 'Receive a webhook or poll an API. Paste a curl command to fill in the request.', tab: 'Sources' as Tab, edit: true, d: tabIcons.Sources, cta: 'Create source' },
              { title: 'Explore incoming events', hint: 'Find mapped records and follow an event through your pipeline using its correlation ID.', tab: 'Events' as Tab, d: tabIcons.Events, cta: 'Explore events' },
              { title: 'Configure data storage', hint: 'Check where your project stores data or connect your own Kafka and Postgres.', tab: 'Infrastructure' as Tab, d: tabIcons.Infrastructure, cta: 'Manage storage' },
            ].map((t) => (
              <Button variant="soft" size="2" color="gray"
                key={t.title}
                type="button"
                className="!grid !h-auto !justify-items-start !gap-2 !whitespace-normal rounded-lg border border-zinc-700 !bg-zinc-900 !p-4 !text-left !text-zinc-100 nodrag"
                onClick={() => {
                  if (t.edit) newSource()
                  else navigate(t.tab)
                }}
              >
                <span className="inline-grid size-8 place-items-center rounded bg-neutral-900 text-neutral-200" aria-hidden="true">
                  <NavIcon d={t.d} />
                </span>
                <strong>{t.title}</strong>
                <span>{t.hint}</span>
                <span className="text-xs text-neutral-300">{t.cta} ↗</span>
              </Button>
            ))}
          </div>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {[
              ['Events received', stats?.events_total],
              ['API polls in the last hour', stats?.polls_1h],
              ['Pending deliveries', stats?.jobs_pending],
              ['Failed deliveries', stats?.jobs_failed],
            ].map(([label, count], i) => (
              <div key={label} className="grid gap-3 rounded-lg border border-zinc-700 bg-zinc-900 p-4 [&>strong]:text-2xl [&_svg]:mr-2">
                <span>
                  <NavIcon
                    d={
                      [
                        tabIcons.Events,
                        Timer,
                        tabIcons['Delivery jobs'],
                        CircleAlert,
                      ][i]
                    }
                  />
                  {label}
                </span>
                <strong>{count?.toLocaleString() ?? '—'}</strong>
              </div>
            ))}
          </div>
        </>
      )}
      {tab === 'Overview' && sources.data && list.length === 0 && (
        <section className="rounded-xl border border-zinc-700 bg-zinc-900 p-5 grid gap-3 [&_ol]:grid [&_ol]:gap-3 sm:[&_ol]:grid-cols-3 [&_li]:grid [&_li]:gap-1">
          <h2 className="text-lg font-semibold">Connect your first event source</h2>
          <p>If your source needs a key, token or password, save it in Credentials first.</p>
          <ol>
            <li>
              <strong>Create a source</strong>
              <span>Use a webhook if another app sends you data. Choose an API poll if Ingestra should fetch it on a schedule.</span>
            </li>
            <li>
              <strong>Choose what happens next</strong>
              <span>To send data to another app, pick fields from a sample, add an action and choose when it runs.</span>
            </li>
            <li>
              <strong>Publish and verify</strong>
              <span>Check Incoming events for new data and Outgoing deliveries for the requests it triggered.</span>
            </li>
          </ol>
          <div className={formRow}>
            <Button variant="solid" size="2" type="submit" className="nodrag"
              onClick={() => {
                newSource()
              }}
            >
              Create your first source
            </Button>
            <Button variant="soft" size="2" color="gray" type="submit" className="nodrag" onClick={() => navigate('Credentials')}>
              Open credentials
            </Button>
          </div>
        </section>
      )}
      {tab === 'Overview' && !!list.length && (
        <div className="flex flex-wrap gap-2 [&>[aria-pressed=true]]:ring-1 [&>[aria-pressed=true]]:ring-neutral-400" role="group" aria-label="Filter event sources">
          {Object.entries({'All sources':'All sources', active:'Active', paused:'Paused', draft:'Draft', api_poll:'API polls', webhook:'Webhooks'}).map(([key, label]) =>
            <Button variant="solid" size="2" type="submit" className="nodrag" key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>{label}</Button>)}
        </div>
      )}
      {live && !editor && (studio || !!list.length) && <div>
        <div className="grid gap-3">
          {studio && <div className="mb-3 flex flex-wrap items-center justify-between gap-3"><h1 className="text-2xl font-semibold">Event sources</h1><Button variant="solid" size="2" type="submit" className="nodrag" onClick={newSource}>+ Add event source</Button></div>}
          {sources.data && (
            <section className={panelStack}>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h2 className="text-lg font-semibold">Event sources · {visible.length}</h2>
                <span>{visible.filter((s) => s.status === 'active').length} active</span>
              </div>
              <Table
                columns={['Source name', 'Source type', 'Status', 'Published version']}
                search={tab === 'Sources' ? 'Search sources' : undefined}
                rows={visible.map((s) => ({ id: s.id, name: s.name, status: s.status, cells: [
                  <Button variant="ghost" color="gray"
                    key={s.id}

                    onClick={() => openSource(s.id)}
                  >
                    {s.name}
                  </Button>,
                  s.source_type === 'webhook' ? 'Webhook' : 'API poll',
                  <Badge key="status" status={s.status} />,
                  s.active_version ? `v${s.active_version}` : '—',
                ] }))}
                empty={list.length ? 'No sources match your search and filters.' : 'No event sources yet. Select “Add event source” to connect a webhook or API.'}
              />
            </section>
          )}
        </div>
      </div>}
      {editor && editing === undefined && <div className="p-5">{loadError?.key === editorKey ? loadError.message : 'Opening source…'}</div>}
      {editor && editing !== undefined && (
        <Suspense fallback={<p role="status">Opening flow…</p>}>
          <Builder key={editorKey}
            client={client}
            projectID={id}
            initial={editing}
            onSaved={src => {
              setLoaded({ key: editorKey, source: src })
              if (sourceID === 'new') go(base + '/sources/' + encodeURIComponent(src.id), { replace: true, state: { editorKey } })
            }}
            libraryOpen={libraryOpen}
            onChooseComponent={() => { if (window.innerWidth <= 680) setLibraryOpen(false) }}
            onTitle={setFlowTitle}
            catalog={catalog}
            infra={infra.data}
            refresh={refresh}
            close={() => navigate('Sources')}
          />
        </Suspense>
      )}
      {(tab === 'Credentials' || tab === 'Proxies') && (
        <Resources key={tab} client={client} catalog={catalog} proxy={tab === 'Proxies'} refresh={refresh} />
      )}
      {(tab === 'Overview' || tab === 'Events') && events.data && (
        <section className={panelStack}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-lg font-semibold">Recently received events</h2>
            {tab === 'Overview' && (
              <Button variant="ghost" size="2" color="gray" type="submit" className="nodrag" onClick={() => navigate('Events')}>
                View incoming events →
              </Button>
            )}
          </div>
          <Table
            columns={['Event ID', 'Source', 'Status', 'Received at', 'Correlation ID']}
            mono={[0, 4]}
            search={tab === 'Events' ? 'Search recent events' : undefined}
            rows={(events.data.events ?? [])
              .slice(0, tab === 'Overview' ? 5 : 100)
              .map((e) => ({ id: e.event_id, status: e.status, cells: [
                e.event_id,
                list.find((s) => s.id === e.source_id)?.name ?? e.source_id,
                <Badge key="status" status={e.status} />,
                new Date(e.received_at).toLocaleString(),
                e.correlation_id,
              ] }))}
            empty="No events received yet. In Event sources, check that your source is published and active."
          />
        </section>
      )}
      {tab === 'Delivery jobs' && jobs.data && (
        <section className={panelStack}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-lg font-semibold">Recent deliveries</h2>
          </div>
          <Table
            columns={['Delivery ID', 'Action ID', 'Status', 'Attempts', 'Correlation ID']}
            mono={[0, 1, 4]}
            search="Search by delivery, action or correlation ID"
            rows={(jobs.data.jobs ?? []).map((j) => ({ id: j.id, status: j.status, cells: [
              j.id,
              j.binding_or_action_id,
              <Badge key="status" status={j.status} />,
              `${j.attempt_count}/${j.max_attempts}`,
              j.correlation_id,
            ] }))}
            empty="No deliveries yet. A delivery appears when an incoming event matches a trigger linked to an action."
          />
        </section>
      )}
    </Shell>
  )
}
