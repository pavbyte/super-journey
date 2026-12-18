import { TextInput } from '@mantine/core'
import { useState, type ReactNode } from 'react'
import { api, type User } from '../api'
import { useTask } from '../components/helpers'
import { ThemeToggle } from '../components/ThemeToggle'
import { Link } from '../router'

export function Logo({ go }: { go?: (to: string) => void }) {
  const mark = (
    <>
      <img className="brand-mark" src="/favicon.svg" width="28" height="27" alt="" />
      Ingestra
    </>
  )
  return go ? (
    <Link to="/" go={go} className="brand">
      {mark}
    </Link>
  ) : (
    <span className="brand">{mark}</span>
  )
}

const year = new Date().getFullYear()
const features = [
  ['Event sources', 'Let another app send events to a webhook, or have Ingestra check an API on a schedule.', 'M12 2v12m-5-5 5 5 5-5M4 11l-2 5v5h20v-5l-2-5M2 16h6l2 2h4l2-2h6'],
  ['Field mapping', 'Select fields from a sample response and preview the values your rules will use.', 'M4 6h16M4 12h10M4 18h14'],
  ['Triggers and actions', 'Choose when to contact another app. For example, request a shipment when an order changes to paid.', 'M5 12h14M13 6l6 6-6 6'],
  ['Incoming events', 'See when each event arrived, which source received it and how Ingestra processed it.', 'M2 12h5l3-9 4 18 3-9h5'],
  ['Outgoing deliveries', 'Check which requests succeeded, which failed and how many attempts each took.', 'M4 7h16v10H4zM8 7V5h8v2M9 12h6'],
  ['Data storage', 'Use the default storage or connect your own Postgres database and Kafka broker.', 'M4 6h16v4H4zM4 14h16v4H4z'],
]
const steps = [
  ['Connect an event source', 'Choose a webhook or API and provide a sample of the data you expect.'],
  ['Set a rule', 'Select the fields to check, choose a destination and decide when to send a request.'],
  ['Publish and verify', 'Check Incoming events to see what arrived and Outgoing deliveries to see what was sent.'],
]

export function Landing({ go }: { go: (to: string) => void }) {
  return (
    <div className="landing">
      <header className="pub-nav">
        <div className="wrap row">
          <Logo go={go} />
          <nav className="pub-links" aria-label="Site">
            <a href="#features">Features</a>
            <a href="#how">How it works</a>
          </nav>
          <div className="line">
            <ThemeToggle />
            <Link to="/login" go={go} className="btn ghost">
              Sign in
            </Link>
            <Link to="/signup" go={go} className="btn">
              Create account
            </Link>
          </div>
        </div>
      </header>
      <section className="hero wrap">
        <span className="pill">Self-hosted automation</span>
        <h1>Connect your apps.<br /><em>Decide when they act.</em></h1>
        <p>
          Ingestra receives data from webhooks and APIs. You choose which events should send a request to another app.
        </p>
        <div className="line cta">
          <Link to="/signup" go={go} className="btn big">
            Create account
          </Link>
          <a href="#how" className="btn ghost big">How it works ↓</a>
        </div>
        <div className="pipeline" aria-label="Example order pipeline">
          <div><small>01 / Webhook</small><strong>Order received</strong><code>POST /orders</code></div>
          <div><small>02 / Rule</small><strong>Payment confirmed</strong><code>status = "paid"</code></div>
          <div><small>03 / Delivery</small><strong>Request shipment</strong><code>POST /shipments</code></div>
        </div>
      </section>
      <section id="features" className="wrap section">
        <h2>What you can do in a project</h2>
        <div className="cards">
          {features.map(([t, d, icon]) => (
            <article key={t} className="card">
              <span className="tile-ico" aria-hidden="true">
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
                  <path d={icon} stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </span>
              <h3>{t}</h3>
              <p>{d}</p>
            </article>
          ))}
        </div>
      </section>
      <section id="how" className="wrap section">
        <h2>How to automate a request</h2>
        <div className="cards three">
          {steps.map(([t, d], i) => (
            <article key={t} className="card">
              <span className="num">{i + 1}</span>
              <h3>{t}</h3>
              <p>{d}</p>
            </article>
          ))}
        </div>
      </section>
      <section className="wrap">
        <div className="banner">
          <h2>Connect your first webhook or API</h2>
          <p>Start with a draft. Publish when you’re ready to receive live events.</p>
          <Link to="/signup" go={go} className="btn big light">
            Create account
          </Link>
        </div>
      </section>
      <footer className="wrap row foot">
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
    <main className="auth">
      <aside className="auth-side">
        <Logo go={go} />
        <div>
          <h2>{signup ? 'Set up your first project' : 'Welcome back'}</h2>
          <ul>
            <li>Connect webhooks and APIs in Event sources.</li>
            <li>Check what arrived in Incoming events.</li>
            <li>Track requests in Outgoing deliveries.</li>
          </ul>
        </div>
        <small>Ingestra encrypts saved credentials.</small>
      </aside>
      <section className="auth-main">
        <ThemeToggle />
        <form
          className="auth-card"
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
          <h1>{signup ? 'Create your account' : 'Sign in to Ingestra'}</h1>
          <p>
            {signup ? 'Your first project will hold your event sources, credentials and delivery history.' : 'Sign in to open your projects and check recent activity.'}
          </p>
          {signup && (
            <Field label="First project name">
              <TextInput name="workspace" required maxLength={60} placeholder="Acme Inc." autoComplete="organization" />
            </Field>
          )}
          <Field label={signup ? 'Work email' : 'Email or username'}>
            <TextInput
              name="email"
              required
              type={signup ? 'email' : 'text'}
              autoComplete={signup ? 'email' : 'username'}
              placeholder={signup ? 'you@company.com' : undefined}
            />
          </Field>
          <Field label="Password">
            <TextInput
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
              <div className="meter" data-level={password ? strength : 0} aria-hidden="true">
                <i />
                <i />
                <i />
                <i />
              </div>
              <small className="hint">At least 8 characters. Longer is stronger.</small>
              <Field label="Confirm password">
                <TextInput name="confirm" type="password" required autoComplete="new-password" />
              </Field>
            </>
          )}
          {feedback}
          <button className="big" disabled={busy}>
            {busy ? (signup ? 'Creating account…' : 'Signing in…') : signup ? 'Create account' : 'Sign in'}
          </button>
          <p className="switch">
            {signup ? 'Already have an account? ' : 'New to Ingestra? '}
            <Link to={signup ? '/login' : '/signup'} go={go}>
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
    <label>
      {label}
      {children}
    </label>
  )
}
