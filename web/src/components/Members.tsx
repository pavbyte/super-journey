import { NativeSelect, TextInput } from '@mantine/core'
import { useEffect, useState } from 'react'
import { api, request, type ProjectRole as Role, type User } from '../api'
import { Logo } from '../pages/Public'
import { ThemeToggle } from './ThemeToggle'
import { DangerAction, Table } from './Shared'
import { useTask } from './helpers'

const roles: Record<Role, string> = { viewer: 'Viewer', operator: 'Operator', admin: 'Admin' }
type Member = { id: string; email: string; role: Role }
type Invitation = Member & { expires_at: string }
type Directory = { members: Member[]; invitations: Invitation[] }
type MembersProps = { projectID: string; refresh: () => void }

function RoleOptions() {
  return Object.entries(roles).map(([value, label]) => (
    <option key={value} value={value}>{label}</option>
  ))
}

export function Members(props: MembersProps) {
  return <ProjectMembers key={props.projectID} {...props} />
}

function ProjectMembers({ projectID, refresh }: MembersProps) {
  const root = `projects/${projectID}/`
  const [directory, setDirectory] = useState<Directory>()
  const [loadError, setLoadError] = useState('')
  const [revision, setRevision] = useState(0)
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const [link, setLink] = useState<{ email: string; url: string }>()
  const { run, busy, feedback } = useTask()

  useEffect(() => {
    let active = true
    request<Directory>(root + 'members').then(
      data => { if (active) setDirectory(data) },
      error => { if (active) setLoadError(error instanceof Error ? error.message : 'Could not load members.') },
    )
    return () => { active = false }
  }, [root, revision])

  function reload() {
    setLoadError('')
    setDirectory(undefined)
    setRevision(n => n + 1)
  }

  const members = directory?.members ?? []
  const invitations = directory?.invitations ?? []
  const admins = members.filter(member => member.role === 'admin').length
  const disabled = busy || !directory

  function changeMember(member: Member, next?: Role) {
    if (next && (member.role === 'admin' || next === 'admin')) {
      if (!confirm(`Change ${member.email} from ${roles[member.role]} to ${roles[next]} for this project?`)) return
    }
    run(async () => {
      const path = root + 'members/' + member.id
      if (next) await request(path, { role: next }, 'PATCH')
      else await request(path, undefined, 'DELETE')
      reload()
      refresh()
      return next ? `Updated ${member.email} to ${roles[next]}.` : `Removed ${member.email}.`
    })
  }

  function grant(address: string, access: Role, invite: boolean, fromForm = false) {
    const replacing = invite && invitations.some(i => i.email.toLowerCase() === address.toLowerCase())
    if (replacing || access === 'admin') {
      const action = invite ? 'Invite' : 'Add'
      const warning = replacing ? ' The previous link will stop working.' : ''
      if (!confirm(`${action} ${address} as ${roles[access]} for this project?${warning}`)) return
    }
    run(async () => {
      const body = { email: address, role: access }
      if (invite) {
        const { token } = await request<{ token: string }>(root + 'invitations', body)
        setLink({ email: address, url: `${window.location.origin}/invite#${token}` })
      } else {
        await request(root + 'members', body)
        if (link?.email.toLowerCase() === address.toLowerCase()) setLink(undefined)
        refresh()
      }
      if (fromForm) {
        setEmail('')
        setRole('viewer')
      }
      reload()
      return invite ? `Link ready for ${address}.` : `Added ${address} as ${roles[access]}.`
    })
  }

  function revoke(invite: Invitation) {
    run(async () => {
      await request(root + 'invitations/' + invite.id, undefined, 'DELETE')
      if (link?.email.toLowerCase() === invite.email.toLowerCase()) setLink(undefined)
      reload()
      return `Revoked the invitation for ${invite.email}.`
    })
  }

  return (
    <div className="stack">
      <section className="panel stack">
        <h2>Give project access</h2>
        <p>Viewers can read project data. Operators can also configure sources and retry deliveries.
          Admins can manage members, infrastructure and deletions.</p>
        <form className="line" onSubmit={event => {
          event.preventDefault()
          const submitter = (event.nativeEvent as SubmitEvent).submitter
          grant(email.trim(), role, submitter?.getAttribute('value') !== 'add', true)
        }}>
          <label className="wide">Email
            <TextInput type="email" required value={email} onChange={e => setEmail(e.target.value)} disabled={disabled} />
          </label>
          <label>Project role
            <NativeSelect value={role} onChange={e => setRole(e.target.value as Role)} disabled={disabled}>
              <RoleOptions />
            </NativeSelect>
          </label>
          <button disabled={disabled}>Create invite link</button>
          <button disabled={disabled} className="ghost" value="add">Add existing account</button>
        </form>
        <p>Share the single-use link yourself. It expires in 7 days. No email is sent.</p>
        {link && (
          <div className="nested stack">
            <p>Copy this link now. Once hidden, you’ll need to reissue it.</p>
            <div className="line">
              <label className="wide">Invitation for {link.email}
                <TextInput readOnly value={link.url} onFocus={e => e.currentTarget.select()} />
              </label>
              <button disabled={busy} onClick={() => run(async () => {
                try {
                  await navigator.clipboard.writeText(link.url)
                  return 'Link copied.'
                } catch {
                  throw Error('Select the link and copy it manually.')
                }
              })}>Copy link</button>
              <button className="ghost" disabled={busy} onClick={() => setLink(undefined)}>Hide</button>
            </div>
          </div>
        )}
        {feedback}
        {loadError ? <div className="row"><p role="alert">{loadError}</p><button onClick={reload}>Retry</button></div>
          : !directory && <p role="status">Loading members…</p>}
      </section>
      {directory && <>
        <section className="panel stack">
          <h2>Project members</h2>
          {admins === 1 && <p>Promote another member before changing or removing the last Admin.</p>}
          <Table columns={['Email', 'Project role', 'Actions']} empty="No members."
            rows={members.map(member => {
              const locked = disabled || (member.role === 'admin' && admins === 1)
              return {
                id: member.id, status: member.role,
                cells: [
                  member.email,
                  <NativeSelect key="role" aria-label={`Role for ${member.email}`} value={member.role} disabled={locked}
                    onChange={e => changeMember(member, e.target.value as Role)}>
                    <RoleOptions />
                  </NativeSelect>,
                  <DangerAction key="remove" action="Remove" subject={member.email} disabled={locked}
                    message="This removes their access to this project. Their account will remain active."
                    onConfirm={() => changeMember(member)} />,
                ],
              }
            })} />
        </section>
        <section className="panel stack">
          <h2>Pending invitations</h2>
          <Table columns={['Email', 'Project role', 'Expires', 'Actions']} empty="No pending invitations."
            rows={invitations.map(invite => ({
              id: invite.id, status: invite.role,
              cells: [
                invite.email, roles[invite.role],
                <time key="expiry" dateTime={invite.expires_at}>{new Date(invite.expires_at).toLocaleString()}</time>,
                <div key="actions" className="row">
                  <button className="link" disabled={disabled} onClick={() => grant(invite.email, invite.role, true)}>Reissue</button>
                  <DangerAction action="Revoke" subject={invite.email} disabled={disabled}
                    message="The invitation link will stop working." onConfirm={() => revoke(invite)} />
                </div>,
              ],
            }))} />
        </section>
      </>}
    </div>
  )
}

export function InvitePage({ user, token, onJoined }: {
  user: User | null
  token: string
  onJoined: (user: User, projectID: string) => void
}) {
  const [account, setAccount] = useState(user)
  const [signup, setSignup] = useState(false)
  const [joined, setJoined] = useState('')
  const { busy, run, feedback, clear } = useTask()

  async function accept(credentials?: { email: string; password: string }) {
    const { project_id } = await request<{ project_id: string }>('invitations/accept', { token, ...credentials })
    // If refreshing the session fails, retry only that step, never the single-use token.
    setJoined(project_id)
    onJoined(await api.me(), project_id)
  }

  return (
    <main className="auth">
      <aside className="auth-side">
        <Logo />
        <h2>Join your team on Ingestra</h2>
        <small>Invitation links work once and expire after 7 days.</small>
      </aside>
      <section className="auth-main">
        <ThemeToggle />
        <div className="auth-card">
          <Logo />
          <h1>Project invitation</h1>
          {!token ? <p role="alert">This link is incomplete. Ask the project Admin for a new link.</p>
            : joined ? <>
              <p>Invitation accepted.</p>
              <button disabled={busy} onClick={() => run(async () => onJoined(await api.me(), joined))}>Open project</button>
            </> : account ? <>
              <p>Signed in as <strong>{account.email}</strong>. Accept if this is the invited email.</p>
              <button disabled={busy} onClick={() => run(() => accept())}>Accept invitation</button>
              <button className="link" disabled={busy} onClick={() => run(async () => {
                await api.logout()
                setAccount(null)
              })}>Sign out and switch accounts</button>
            </> : <>
              <p>{signup ? 'Create an account with the invited email to join this project.' : 'Sign in with the invited email, then accept the invitation.'}</p>
              <form className="stack" key={signup ? 'signup' : 'login'} onSubmit={event => {
                event.preventDefault()
                const data = new FormData(event.currentTarget)
                const email = String(data.get('email')).trim()
                const password = String(data.get('password'))
                run(async () => {
                  if (!signup) {
                    setAccount((await api.login(email, password)).user)
                    return
                  }
                  if (password !== data.get('confirm')) throw Error('Passwords do not match.')
                  await accept({ email, password })
                })
              }}>
                <label>Email<TextInput name="email" type="email" autoComplete="email" required /></label>
                <label>Password
                  <TextInput name="password" type="password" required minLength={signup ? 8 : undefined}
                    maxLength={72} autoComplete={signup ? 'new-password' : 'current-password'} />
                </label>
                {signup && <label>Confirm password<TextInput name="confirm" type="password" autoComplete="new-password" required /></label>}
                <button disabled={busy}>{signup ? 'Create account and accept' : 'Sign in'}</button>
              </form>
              <button className="link" disabled={busy} onClick={() => { clear(); setSignup(!signup) }}>
                {signup ? 'Sign in instead' : 'Create an account'}
              </button>
            </>}
          {feedback}
          <a className="switch" href="/">Back to Ingestra</a>
        </div>
      </section>
    </main>
  )
}
