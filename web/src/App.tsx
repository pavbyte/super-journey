import { NativeSelect, TextInput } from '@mantine/core'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, projectApi, type Project, type User } from './api'
import { ThemeToggle } from './components/ThemeToggle'
import { Badge, DangerAction, Table } from './components/Shared'
import { useTask } from './components/helpers'
import { Infrastructure } from './components/Infrastructure'
import { Resources } from './components/Resources'
import { Builder } from './components/Builder'
import { InvitePage, Members } from './components/Members'
import type { Source } from './model'
import { AuthPage, Landing, Logo } from './pages/Public'
import { useRoute } from './router'
import './App.css'
import './workspace.css'

const sections = [
  { label: 'Project activity', items: ['Overview', 'Events', 'Delivery jobs'] },
  { label: 'Project setup', items: ['Sources', 'Credentials', 'Proxies', 'Infrastructure', 'Members'] },
] as const
type Tab = (typeof sections)[number]['items'][number]

const tabIcons: Record<Tab, string> = {
  Members: 'M15 21v-2a6 6 0 0 0-12 0v2M9 3a4 4 0 1 0 .01 0M16 4a4 4 0 0 1 0 8m1 2a6 6 0 0 1 5 6',
  Overview: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  Sources: 'M12 2v12m-5-5 5 5 5-5M4 11l-2 5v5h20v-5l-2-5M2 16h6l2 2h4l2-2h6',
  Credentials: 'M12 3l8 4v5c0 5-3.5 8.5-8 10-4.5-1.5-8-5-8-10V7l8-4z',
  Proxies: 'M3 7h18l-4-4M21 17H3l4 4',
  Events: 'M2 12h5l3-9 4 18 3-9h5',
  'Delivery jobs': 'M4 7h16v10H4zM8 7V5h8v2M9 12h6',
  Infrastructure: 'M4 6h16v4H4zM4 14h16v4H4z',
}

const pages: Record<Tab, { title: string; hint: string; description: string }> = {
  Members: {
    title: 'Members', hint: 'Project access and invitations',
    description: 'Invite people and manage their access to this project.',
  },
  Overview: {
    title: 'Overview', hint: 'Project health at a glance',
    description: 'See which sources are active, what arrived recently and how many deliveries need attention.',
  },
  Sources: {
    title: 'Event sources', hint: 'Webhooks, APIs and rules',
    description: 'Manage webhooks, scheduled API requests and their delivery rules.',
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

function NavIcon({ d }: { d: string }) {
  return (
    <svg width="17" height="17" className="nav-ico" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d={d} stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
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
  const [joined, setJoined] = useState('')
  const { path, go } = useRoute()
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
  const authed = !!user
  const target =
    user === undefined || path === '/invite'
      ? undefined
      : authed
        ? path === '/app' ? undefined : '/app'
        : path === '/' || path === '/login' || path === '/signup' ? undefined : '/login'
  useEffect(() => {
    if (target) go(target, true)
  }, [target, go])
  if (user === undefined || target) return <div className="boot"><Logo /></div>
  if (path === '/invite') return <InvitePage user={user} token={window.location.hash.slice(1)}
    onJoined={(account, projectID) => { setJoined(projectID); setUser(account); go('/app', true) }} />
  if (user) return <Workspace user={user} initialProject={joined} logout={() => { setJoined(''); setUser(null); go('/', true) }} />
  if (path === '/login' || path === '/signup')
    return <AuthPage key={path} mode={path === '/login' ? 'login' : 'signup'} go={go} onAuthed={(u) => { setUser(u); go('/app', true) }} />
  return <Landing go={go} />
}

function Shell({ top, nav, tools, children }: { top: ReactNode; nav?: ReactNode; tools?: ReactNode; children: ReactNode }) {
  const [collapsed, setCollapsed] = useState(() => window.matchMedia('(max-width: 860px)').matches)
  useEffect(() => {
    const smallScreen = window.matchMedia('(max-width: 860px)')
    const update = () => setCollapsed(smallScreen.matches)
    smallScreen.addEventListener('change', update)
    return () => smallScreen.removeEventListener('change', update)
  }, [])
  return (
    <div className="shell" data-collapsed={collapsed}>
      <header className="workspace-bar">
        {nav && <button className="icon-button" aria-label="Toggle navigation" title="Toggle navigation" aria-expanded={!collapsed}
          aria-controls="project-nav" onClick={() => setCollapsed(!collapsed)}>
          <NavIcon d="M3 4h18v16H3zM9 4v16" />
        </button>}
        <Logo />
        <div className="bar-spacer" />
        {tools}
        <ThemeToggle />
        {top}
      </header>
      {nav && <aside id="project-nav" className="side" onClick={event => {
        if (window.matchMedia('(max-width: 860px)').matches && (event.target as Element).closest('button'))
          setCollapsed(true)
      }}>{nav}</aside>}
      <main className="content">{children}</main>
    </div>
  )
}

function Workspace({ user, initialProject, logout }: { user: User; initialProject: string; logout: () => void }) {
  const [projects, setProjects] = useState<Project[]>()
  const [id, setID] = useState(initialProject)
  const [revision, setRevision] = useState(0)
  const reload = () => setRevision(n => n + 1)
  const [creating, setCreating] = useState(false)
  const [copyStatus, setCopyStatus] = useState('')
  const [error, setError] = useState('')
  const { run, busy, feedback, clear } = useTask()
  const canCreate = user.role !== 'viewer'
  useEffect(() => {
    let live = true
    let generation = 0
    async function update() {
      const seq = ++generation
      try {
        const { projects } = await api.projects()
        if (!live || generation !== seq) return
        setError('')
        setProjects(projects ?? [])
        setID(previous => projects?.some(p => p.id === previous) ? previous : projects?.[0]?.id ?? '')
      } catch (e) {
        if (live && generation === seq) setError((e as Error).message)
      }
    }
    void update()
    const timer = window.setInterval(update, 10000)
    window.addEventListener('project-access-changed', update)
    window.addEventListener('focus', update)
    return () => {
      live = false
      window.clearInterval(timer)
      window.removeEventListener('project-access-changed', update)
      window.removeEventListener('focus', update)
    }
  }, [revision])
  const current = projects?.find((p) => p.id === id)
  const top = (
    <>
      {!!projects?.length && (
        <label className="switcher">
          <NativeSelect
            aria-label="Current project"
            value={id}
            disabled={busy}
            onChange={(e) => {
              setID(e.target.value)
              reload()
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
          </NativeSelect>
        </label>
      )}
      <button className="avatar" popoverTarget="account" aria-label={`Account: ${user.email}`}
        title={user.email} onClick={() => setCopyStatus('')}>
        {user.email.slice(0, 1).toUpperCase()}
      </button>
      <section popover="auto" id="account" aria-label="Account details">
        <div className="account-block">
          <strong>{user.email}</strong>
          {user.role === 'admin' && <p>Platform admin</p>}
        </div>
        {current && <div className="account-block">
          <strong>{current.name}</strong>
          <p>Project role: {current.role}</p>
          <div className="project-id">
            <span>Project ID: <code>{id}</code></span>
            <button className="icon-button" title="Copy project ID" aria-label="Copy project ID"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(id)
                  setCopyStatus('Project ID copied')
                } catch { setCopyStatus('Select the ID above to copy it manually.') }
              }}>
              <NavIcon d="M8 8h12v13H8zM4 16H3V3h12v2" />
            </button>
          </div>
          <p role="status">{copyStatus}</p>
        </div>}
        {projects && canCreate && (
          <button disabled={busy} popoverTarget="account" popoverTargetAction="hide"
            onClick={() => { clear(); setCreating(!creating) }}>
            {creating ? 'Cancel new project' : 'New project'}
          </button>
        )}
        <button disabled={busy} popoverTarget="account" popoverTargetAction="hide"
          onClick={() => run(async () => { await api.logout(); logout() })}>
          Sign out
        </button>
      </section>
    </>
  )
  const lead = (
    <>
      {error && <p role="alert">{error}</p>}
      {creating && (
        <form
          className="panel line"
          onSubmit={(e) => {
            e.preventDefault()
            const name = String(new FormData(e.currentTarget).get('name')).trim()
            run(async () => {
              if (!name) throw Error('Enter a project name.')
              const project = await api.createProject(name)
              setProjects([...(projects ?? []), project])
              setID(project.id)
              reload()
              setCreating(false)
            })
          }}
        >
          <label>
            Project name
            <TextInput name="name" required autoFocus placeholder="Production" />
          </label>
          <button disabled={busy}>Create project</button>
          <button className="ghost" type="button" onClick={() => setCreating(false)}>Cancel</button>
        </form>
      )}
      {feedback}
    </>
  )
  if (current) return <Dashboard key={`${id}:${current.role}`} id={id} role={current.role} reload={reload} top={top} lead={lead} />
  return (
    <Shell top={top}>
      {lead}
      {!projects && !error && <p className="muted">Loading your projects…</p>}
      {projects && !creating && (
        <div className="panel empty-hero">
          <div className="empty-visual" aria-hidden="true">
            <img src="/favicon.svg" width="40" height="38" alt="" />
          </div>
          <h2>Welcome to Ingestra</h2>
          <p>
            {canCreate
              ? 'A project keeps your event sources, credentials and delivery history together. Create one to connect your first webhook or API.'
              : 'Ask an administrator to add you to a project.'}
          </p>
          {canCreate && <button onClick={() => setCreating(true)}>Create a project</button>}
        </div>
      )}
    </Shell>
  )
}

function Dashboard({
  id,
  role,
  reload,
  top,
  lead,
}: {
  id: string
  role: Project['role']
  reload: () => void
  top: ReactNode
  lead: ReactNode
}) {
  const client = useMemo(() => projectApi(id), [id])
  const admin = role === 'admin'
  const canEdit = admin || role === 'operator'
  const accessible = (page: Tab) => page !== 'Members' || admin
  const [tab, setTab] = useState<Tab>('Overview')
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('All sources')
  const [revision, setRevision] = useState(0)
  const refresh = () => setRevision((n) => n + 1)
  const [editing, setEditing] = useState<Source | null>()
  const { run, feedback, busy, clear } = useTask()
  const infra = useData(client.infra, revision, true, true, true)
  const live = tab === 'Overview' || tab === 'Sources'
  const resources = tab === 'Credentials' || tab === 'Proxies' || tab === 'Sources'
  const overview = useData(client.overview, revision, tab === 'Overview', true)
  const archived = tab === 'Sources' && filter === 'archived'
  const sources = useData(archived ? client.archived : client.sources, revision, live || tab === 'Events', true)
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
    setQuery('')
    setFilter('All sources')
    window.scrollTo(0, 0)
    setTab(next)
    setEditing(undefined)
    clear()
    refresh()
  }
  function newSource() {
    if (!canEdit) return
    navigate('Sources')
    setEditing(null)
  }
  function openSource(sourceID: string) {
    run(async () => {
      const src = await client.getSource(sourceID)
      if (tab !== 'Sources') navigate('Sources')
      else window.scrollTo(0, 0)
      setEditing(src)
    })
  }
  const term = query.trim().toLowerCase()
  const matches = term ? (Object.keys(pages) as Tab[]).filter(t =>
    accessible(t) && `${pages[t].title} ${pages[t].hint}`.toLowerCase().includes(term)) : []
  const visible = tab === 'Overview' ? list.filter(s =>
    (!term || `${s.name} ${s.id}`.toLowerCase().includes(term)) &&
    (filter === 'All sources' || filter === s.status || filter === s.source_type)) : list
  const nav = (
    <nav aria-label="Project">
      {canEdit && <button className="new-source" onClick={newSource} disabled={busy || editing !== undefined}>
        <NavIcon d="M12 4v16M4 12h16" /> New event source
      </button>}
      {sections.map(group => (
        <div key={group.label}>
          <span>{group.label}</span>
          {group.items.filter(accessible).map(t => (
            <button key={t} title={pages[t].hint} disabled={busy} aria-current={tab === t ? 'page' : undefined} onClick={() => navigate(t)}>
              <NavIcon d={tabIcons[t]} />
              {pages[t].title}
            </button>
          ))}
        </div>
      ))}
    </nav>
  )
  return (
    <Shell top={top} nav={nav} tools={
        <div className="workspace-tools">
          <Badge status={role} />
          {infra.data && (
            <button className="storage-link" onClick={() => navigate('Infrastructure')}>
              {infra.data.mode === 'platform' ? 'Default storage' : 'Custom storage'} <Badge status={infra.data.status} />
            </button>
          )}
          <button className="icon-button" aria-label="Refresh data" title="Refresh data" onClick={() => { refresh(); reload() }}>
            <NavIcon d="M20 10a8 8 0 1 0-1 7M20 4v6h-6" />
          </button>
        </div>
    }>
      {lead}
      {tab !== 'Overview' && <div className="page-head">
        <div>
          <h1>{editing === undefined ? pages[tab].title : editing?.name || 'New event source'}</h1>
          <p>{editing === undefined ? pages[tab].description : !canEdit || editing?.status === 'archived'
            ? 'Read-only event source.' : 'Save a draft as you work. Publish when you’re ready to use these settings for live events.'}</p>
        </div>
        {canEdit && live && editing === undefined && (
          <button disabled={busy} onClick={newSource}>
            <NavIcon d="M12 4v16M4 12h16" /> New event source
          </button>
        )}
      </div>}
      {infra.data?.mode === 'byo' && infra.data.status === 'ready' && (
        <p className="success">Pipeline data stored in your Kafka and Postgres</p>
      )}
      {error && <p role="alert">{error}</p>}
      {feedback}
      {admin && tab === 'Members' && <Members projectID={id} refresh={reload} />}
      {tab === 'Infrastructure' && infra.data && (
        <Infrastructure role={role} client={client} infra={infra.data} refresh={refresh} />
      )}
      {tab === 'Overview' && (
        <>
          <section className="welcome">
            <h1>Welcome to Ingestra</h1>
            <form className="finder" role="search" onSubmit={e => {
              e.preventDefault()
              if (!term || busy) return
              if (visible.length) openSource(visible[0].id)
              else if (matches.length) navigate(matches[0])
            }}>
              <NavIcon d="M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0M15 15l6 6" />
              <TextInput type="search" value={query} aria-label="Search project"
                placeholder="Search event sources or jump to a page…"
                onChange={e => { setQuery(e.target.value); setFilter('All sources') }} />
              {term && <button disabled={busy || (!visible.length && !matches.length)}>Open first result</button>}
            </form>
            {term && <div className="find-results">
              {visible.slice(0, 5).map(s => <button disabled={busy} key={s.id} onClick={() => openSource(s.id)}>
                <NavIcon d={tabIcons.Sources} />{s.name}</button>)}
              {matches.map(t => <button key={t} onClick={() => navigate(t)}><NavIcon d={tabIcons[t]} />{pages[t].title}</button>)}
              {!visible.length && !matches.length && <p>No matching sources or pages.</p>}
            </div>}
          </section>
          <button className="activity-strip" onClick={() => navigate('Delivery jobs')}>
            <NavIcon d={tabIcons['Delivery jobs']} />
            <span><strong>Delivery activity</strong> · {stats?.jobs_pending ?? '—'} pending and {stats?.jobs_failed ?? '—'} failed</span>
            <span>View deliveries →</span>
          </button>
          <div className="tiles" aria-label="Quick actions">
            {[
              { title: 'Connect an event source', hint: 'Receive a webhook or poll an API. Paste a curl command to fill in the request.', tab: 'Sources' as Tab, edit: true, d: tabIcons.Sources, cta: 'Create source' },
              { title: 'Explore incoming events', hint: 'Find mapped records and follow an event through your pipeline using its correlation ID.', tab: 'Events' as Tab, d: tabIcons.Events, cta: 'Explore events' },
              { title: 'Configure data storage', hint: 'Check where your project stores data or connect your own Kafka and Postgres.', tab: 'Infrastructure' as Tab, d: tabIcons.Infrastructure, cta: 'Manage storage' },
            ].filter(t => (!t.edit || canEdit) && (t.tab !== 'Infrastructure' || admin)).map((t) => (
              <button
                key={t.title}
                type="button"
                className="tile"
                disabled={busy}
                onClick={() => {
                  navigate(t.tab)
                  if (t.edit) setEditing(null)
                }}
              >
                <span className="tile-ico" aria-hidden="true">
                  <NavIcon d={t.d} />
                </span>
                <strong>{t.title}</strong>
                <span>{t.hint}</span>
                <span className="tile-action">{t.cta} ↗</span>
              </button>
            ))}
          </div>
          <div className="stats">
            {[
              ['Events received', stats?.events_total],
              ['API polls in the last hour', stats?.polls_1h],
              ['Pending deliveries', stats?.jobs_pending],
              ['Failed deliveries', stats?.jobs_failed],
            ].map(([label, count], i) => (
              <div key={label} className="stat">
                <span>
                  <NavIcon
                    d={
                      [
                        tabIcons.Events,
                        'M12 3a9 9 0 1 0 .01 0M12 7v5l4 2',
                        tabIcons['Delivery jobs'],
                        'M12 3a9 9 0 1 0 .01 0M12 8v5m0 3v.1',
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
      {canEdit && tab === 'Overview' && sources.data && list.length === 0 && (
        <section className="panel onboard">
          <h2>Connect your first event source</h2>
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
          <div className="line">
            <button
              onClick={() => {
                navigate('Sources')
                setEditing(null)
              }}
            >
              Create your first source
            </button>
            <button className="ghost" onClick={() => navigate('Credentials')}>
              Open credentials
            </button>
          </div>
        </section>
      )}
      {tab === 'Overview' && !!list.length && (
        <div className="source-filters" role="group" aria-label="Filter event sources">
          {Object.entries({'All sources':'All sources', active:'Active', paused:'Paused', draft:'Draft', api_poll:'API polls', webhook:'Webhooks'}).map(([key, label]) =>
            <button key={key} aria-pressed={filter === key} onClick={() => setFilter(key)}>{label}</button>)}
        </div>
      )}
      {live && editing === undefined && (tab === 'Sources' || !!list.length) && (
        <section className="panel stack">
          <div className="row">
            {tab === 'Overview' ? <h2>Event sources · {visible.length}</h2> : (
              <div className="visibility-tabs" role="group" aria-label="Source visibility">
                {['Current', 'Archived'].map(label => {
                  const selected = archived === (label === 'Archived')
                  return <button key={label} aria-pressed={selected} onClick={() => {
                    if (selected) return
                    setFilter(archived ? 'All sources' : 'archived')
                    clear()
                    refresh()
                  }}>{label}</button>
                })}
              </div>
            )}
            {sources.data && !archived && <span>{visible.filter(s => s.status === 'active').length} active</span>}
          </div>
          {!sources.data ? !sources.error && <p role="status">Loading event sources…</p> : (
            <Table
              columns={['Source name', 'Source type', 'Status', 'Published version', ...(admin && !archived ? ['Actions'] : [])]}
              search={tab === 'Sources' ? 'Search sources' : undefined}
              rows={visible.map((s) => ({ id: s.id, name: s.name, status: s.status, cells: [
                <button
                  key={s.id}
                  disabled={busy}
                  className="link"
                  onClick={() => openSource(s.id)}
                >
                  {s.name}
                </button>,
                s.source_type === 'webhook' ? 'Webhook' : 'API poll',
                <Badge key="status" status={s.status} />,
                s.active_version ? `v${s.active_version}` : '—',
                ...(admin && !archived ? [
                  <DangerAction key="archive" action="Archive" subject={s.name} disabled={busy}
                    message="Polling and webhooks will stop. History is preserved and accepted work can finish. This cannot be undone."
                    onConfirm={() => run(async () => {
                      await client.archive(s.id)
                      refresh()
                      return `Archived ${s.name}.`
                    })} />,
                ] : []),
              ] }))}
              empty={list.length ? 'No sources match your search and filters.' : archived ? 'No archived sources.' : 'No event sources yet.'}
            />
          )}
        </section>
      )}
      {tab === 'Sources' && editing !== undefined && (
        <Builder
          role={role}
          key={editing?.id ?? 'new'}
          client={client}
          initial={editing}
          catalog={catalog}
          infra={infra.data}
          refresh={refresh}
          close={() => {
            setEditing(undefined)
            clear()
            refresh()
            window.scrollTo(0, 0)
          }}
        />
      )}
      {(tab === 'Credentials' || tab === 'Proxies') && (
        <Resources role={role} key={tab} client={client} catalog={catalog} proxy={tab === 'Proxies'} refresh={refresh} />
      )}
      {(tab === 'Overview' || tab === 'Events') && events.data && (
        <section className="panel stack">
          <div className="row">
            <h2>Recently received events</h2>
            {tab === 'Overview' && (
              <button className="link" onClick={() => navigate('Events')}>
                View incoming events →
              </button>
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
        <section className="panel stack">
          <div className="row">
            <h2>Recent deliveries</h2>
          </div>
          <Table
            columns={['Delivery ID', 'Action ID', 'Status', 'Attempts', 'Correlation ID', ...(canEdit ? ['Actions'] : [])]}
            mono={[0, 1, 4]}
            search="Search by delivery, action or correlation ID"
            rows={(jobs.data.jobs ?? []).map((j) => ({ id: j.id, status: j.status, cells: [
              j.id,
              j.binding_or_action_id,
              <Badge key="status" status={j.status} />,
              `${j.attempt_count}/${j.max_attempts}`,
              j.correlation_id,
              ...(canEdit ? [['failed','dead_letter','retry_wait'].includes(j.status)
                ? <button key="retry" disabled={busy} className="ghost" onClick={() => {
                  if (window.confirm(`Retry delivery ${j.id}? This can send a real request.`))
                    run(async () => { await client.retry(j.id); refresh(); return 'Delivery queued.' })
                }}>Retry</button> : '—'] : []),
            ] }))}
            empty="No deliveries yet. A delivery appears when an incoming event matches a trigger linked to an action."
          />
        </section>
      )}
    </Shell>
  )
}
