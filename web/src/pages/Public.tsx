import { TextField, Button } from '@radix-ui/themes'
import { Inbox, Braces, Workflow, Activity, Send, Database } from 'lucide-react'
import { fieldLabel, formRow } from '../components/layout'
import { useState, type ReactNode } from 'react'
import { api, type User } from '../api'
import { useTask } from '../components/helpers'
import { Link } from 'react-router-dom'

export function Logo({ go }: { go?: (to: string) => void }) {
  const mark = (
    <>
      <img className="size-6" src="/favicon.svg" width="28" height="27" alt="" />
      Ingestra
    </>
  )
  return go ? (
    <Link to="/" className="inline-flex shrink-0 items-center gap-2 font-bold">
      {mark}
    </Link>
  ) : (
    <span className="inline-flex shrink-0 items-center gap-2 font-bold">{mark}</span>
  )
}

const year = new Date().getFullYear()
const features = [
  ['Event sources', 'Let another app send events to a webhook, or have Ingestra check an API on a schedule.', Inbox],
  ['Field mapping', 'Select fields from a sample response and preview the values your rules will use.', Braces],
  ['Triggers and actions', 'Choose when to contact another app. For example, request a shipment when an order changes to paid.', Workflow],
  ['Incoming events', 'See when each event arrived, which source received it and how Ingestra processed it.', Activity],
  ['Outgoing deliveries', 'Check which requests succeeded, which failed and how many attempts each took.', Send],
  ['Data storage', 'Use the default storage or connect your own Postgres database and Kafka broker.', Database],
] as const
const steps = [
  ['Connect an event source', 'Choose a webhook or API and provide a sample of the data you expect.'],
  ['Set a rule', 'Select the fields to check, choose a destination and decide when to send a request.'],
  ['Publish and verify', 'Check Incoming events to see what arrived and Outgoing deliveries to see what was sent.'],
]

export function Landing({ go }: { go: (to: string) => void }) {
  return (
    <div className="min-h-dvh bg-stone-50 text-slate-900">
      <header className="border-b border-stone-200 bg-white py-3">
        <div className="mx-auto w-[min(1120px,92%)] flex flex-wrap items-center justify-between gap-3">
          <Logo go={go} />
          <nav className="hidden gap-5 md:flex" aria-label="Site">
            <a href="#features">Features</a>
            <a href="#how">How it works</a>
          </nav>
          <div className={formRow}>
            <Link to="/login" className="inline-flex items-center justify-center rounded-md bg-neutral-800 px-4 py-2 font-semibold text-white !bg-stone-200 !text-zinc-900">
              Sign in
            </Link>
            <Link to="/signup" className="inline-flex items-center justify-center rounded-md bg-neutral-800 px-4 py-2 font-semibold text-white">
              Create account
            </Link>
          </div>
        </div>
      </header>
      <section className="grid justify-items-center gap-5 py-16 text-center [&>h1]:text-5xl [&>p]:max-w-xl mx-auto w-[min(1120px,92%)]">
        <span className="rounded-full bg-neutral-100 px-3 py-1 text-xs font-semibold text-neutral-900">Self-hosted automation</span>
        <h1 className="text-2xl font-semibold">Connect your apps.<br /><em>Decide when they act.</em></h1>
        <p>
          Ingestra receives data from webhooks and APIs. You choose which events should send a request to another app.
        </p>
        <div className={formRow}>
          <Link to="/signup" className="inline-flex items-center justify-center rounded-md bg-neutral-800 px-4 py-2 font-semibold text-white">
            Create account
          </Link>
          <a href="#how" className="inline-flex items-center justify-center rounded-md bg-neutral-800 px-4 py-2 font-semibold text-white !bg-stone-200 !text-zinc-900">How it works ↓</a>
        </div>
        <div className="mt-4 grid w-full max-w-3xl gap-3 text-left sm:grid-cols-3 [&>div]:grid [&>div]:gap-2 [&>div]:rounded-lg [&>div]:border [&>div]:bg-white [&>div]:p-4" aria-label="Example order pipeline">
          <div><small>01 / Webhook</small><strong>Order received</strong><code>POST /orders</code></div>
          <div><small>02 / Rule</small><strong>Payment confirmed</strong><code>status = "paid"</code></div>
          <div><small>03 / Delivery</small><strong>Request shipment</strong><code>POST /shipments</code></div>
        </div>
      </section>
      <section id="features" className="mx-auto w-[min(1120px,92%)] py-10">
        <h2 className="text-lg font-semibold">What you can do in a project</h2>
        <div className="mt-5 grid gap-4 sm:grid-cols-3">
          {features.map(([t, d, Icon]) => (
            <article key={t} className="grid content-start gap-3 rounded-lg border border-stone-200 bg-white p-5">
              <span className="inline-grid size-8 place-items-center rounded bg-neutral-900 text-neutral-200" aria-hidden="true">
                <Icon size={18} />
              </span>
              <h3 className="font-semibold">{t}</h3>
              <p>{d}</p>
            </article>
          ))}
        </div>
      </section>
      <section id="how" className="mx-auto w-[min(1120px,92%)] py-10">
        <h2 className="text-lg font-semibold">How to automate a request</h2>
        <div className="mt-5 grid gap-4 sm:grid-cols-3">
          {steps.map(([t, d], i) => (
            <article key={t} className="grid content-start gap-3 rounded-lg border border-stone-200 bg-white p-5">
              <span className="font-mono text-neutral-700">{i + 1}</span>
              <h3 className="font-semibold">{t}</h3>
              <p>{d}</p>
            </article>
          ))}
        </div>
      </section>
      <section className="mx-auto w-[min(1120px,92%)]">
        <div className="my-6 space-y-3 rounded-xl bg-zinc-900 p-8 text-white">
          <h2 className="text-lg font-semibold">Connect your first webhook or API</h2>
          <p>Start with a draft. Publish when you’re ready to receive live events.</p>
          <Link to="/signup" className="inline-flex items-center justify-center rounded-md bg-neutral-800 px-4 py-2 font-semibold text-white">
            Create account
          </Link>
        </div>
      </section>
      <footer className="mx-auto w-[min(1120px,92%)] flex flex-wrap items-center justify-between gap-3 border-t py-5 text-sm">
        <Logo />
        <span>© {year} Ingestra</span>
      </footer>
    </div>
  )
}

export function AuthPage({
  mode,
  go,
  onAuthed,
}: {
  mode: 'login' | 'signup'
  go: (to: string) => void
  onAuthed: (u: User) => void
}) {
  const { run, busy, feedback } = useTask()
  const [password, setPassword] = useState('')
  const signup = mode === 'signup'
  const strength = Math.min(4, +(password.length >= 8) + +(password.length >= 12) + +/\d/.test(password) + +/[^\w\s]/.test(password))
  return (
    <main className="grid min-h-dvh bg-stone-50 text-slate-900 md:grid-cols-2">
      <aside className="hidden flex-col justify-between bg-zinc-900 p-12 text-white md:flex [&_ul]:mt-5 [&_ul]:space-y-2">
        <Logo go={go} />
        <div>
          <h2 className="text-lg font-semibold">{signup ? 'Set up your first project' : 'Welcome back'}</h2>
          <ul>
            <li>Connect webhooks and APIs in Event sources.</li>
            <li>Check what arrived in Incoming events.</li>
            <li>Track requests in Outgoing deliveries.</li>
          </ul>
        </div>
        <small>Ingestra encrypts saved credentials.</small>
      </aside>
      <section className="grid place-items-center p-6">
        <form
          className="grid w-full max-w-sm gap-4 rounded-xl border bg-white p-7 shadow-sm [&_input]:!bg-white [&_input]:!text-zinc-900"
          onSubmit={(e) => {
            e.preventDefault()
            const d = new FormData(e.currentTarget)
            const email = String(d.get('email')).trim()
            const pw = String(d.get('password'))
            run(async () => {
              if (signup && pw !== String(d.get('confirm'))) throw Error('Passwords do not match.')
              const r = signup ? await api.signup(email, pw, String(d.get('workspace'))) : await api.login(email, pw)
              onAuthed(r.user)
            })
          }}
        >
          <Logo go={go} />
          <h1 className="text-2xl font-semibold">{signup ? 'Create your account' : 'Sign in to Ingestra'}</h1>
          <p>
            {signup ? 'Your first project will hold your event sources, credentials and delivery history.' : 'Sign in to open your projects and check recent activity.'}
          </p>
          {signup && (
            <Field label="First project name">
              <TextField.Root className="nodrag min-w-0" name="workspace" required maxLength={60} placeholder="Acme Inc." autoComplete="organization" />
            </Field>
          )}
          <Field label={signup ? 'Work email' : 'Email or username'}>
            <TextField.Root className="nodrag min-w-0"
              name="email"
              required
              type={signup ? 'email' : 'text'}
              autoComplete={signup ? 'email' : 'username'}
              placeholder={signup ? 'you@company.com' : undefined}
            />
          </Field>
          <Field label="Password">
            <TextField.Root className="nodrag min-w-0"
              name="password"
              type="password"
              required
              minLength={signup ? 8 : undefined}
              maxLength={72}
              autoComplete={signup ? 'new-password' : 'current-password'}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          {signup && (
            <>
              <div className="flex gap-1 [&>i]:h-1 [&>i]:flex-1 [&>i]:rounded [&>i]:bg-stone-200 data-[level=1]:[&>i:first-child]:bg-orange-400 data-[level=2]:[&>i:nth-child(-n+2)]:bg-amber-400 data-[level=3]:[&>i:nth-child(-n+3)]:bg-neutral-500 data-[level=4]:[&>i]:bg-neutral-500" data-level={password ? strength : 0} aria-hidden="true">
                <i />
                <i />
                <i />
                <i />
              </div>
              <small className="text-xs text-zinc-500">At least 8 characters. Longer is stronger.</small>
              <Field label="Confirm password">
                <TextField.Root className="nodrag min-w-0" name="confirm" type="password" required autoComplete="new-password" />
              </Field>
            </>
          )}
          {feedback}
          <Button variant="solid" size="2" type="submit" className="nodrag" disabled={busy}>
            {busy ? (signup ? 'Creating account…' : 'Signing in…') : signup ? 'Create account' : 'Sign in'}
          </Button>
          <p className="text-center text-sm [&>a]:text-neutral-700">
            {signup ? 'Already have an account? ' : 'New to Ingestra? '}
            <Link to={signup ? '/login' : '/signup'}>
              {signup ? 'Sign in' : 'Create an account'}
            </Link>
          </p>
        </form>
      </section>
    </main>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className={fieldLabel}>
      {label}
      {children}
    </label>
  )
}
