import type { Binding, Draft, Infra, Mapping, Proxy, Resource, Sample, Source, Trigger } from './model'

export type User = { email: string; role: string }
export type ProjectRole = 'admin' | 'operator' | 'viewer'
export type Project = { id: string; name: string; role: ProjectRole }
export type EventRow = {
  event_id: string
  source_id: string
  status: string
  received_at: string
  correlation_id: string
}
export type Job = {
  id: string
  binding_or_action_id: string
  status: string
  attempt_count: number
  max_attempts: number
  correlation_id: string
}
export type Overview = { events_total: number; polls_1h: number; jobs_pending: number; jobs_failed: number }
export type Preview = {
  Records: Record<string, unknown>[]
  Errors: { index: number; field?: string; message: string }[] | null
}
export type Match = { TriggerID: string; Matched: boolean; Reason: string }

export async function request<T>(
  path: string,
  body?: unknown,
  method = body === undefined ? 'GET' : 'POST',
): Promise<T> {
  const res = await fetch('/api/v1/' + path, {
    credentials: 'include',
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  const data = await res.json().catch(() => null)
  if (res.status === 403 && path.startsWith('projects/') && typeof window !== 'undefined') {
    window.dispatchEvent(new Event('project-access-changed'))
  }
  if (!res.ok) throw Error(data?.message || res.statusText || `Request failed (${res.status})`)
  if (!data) throw Error('Expected a JSON response from the server.')
  return data
}
export const api = {
  me: () => request<User>('auth/me'),
  login: (email: string, password: string) => request<{ user: User }>('auth/login', { email, password }),
  signup: (email: string, password: string, workspace: string) =>
    request<{ user: User }>('auth/signup', { email, password, workspace }),
  logout: () => request('auth/logout', {}),
  projects: () => request<{ projects: Project[] }>('projects'),
  createProject: (name: string) => request<Project>('projects', { name }),
}
export function projectApi(id: string) {
  const root = `projects/${id}/`
  const source = (s: string) => root + 'sources/' + s
  return {
    infra: () => request<Infra>(root + 'infra'),
    connect: (operation: 'test' | 'apply', config: Binding) =>
      request<{ ok: boolean }>(root + 'infra/' + operation, config),
    overview: () => request<Overview>(root + 'overview'),
    events: () => request<{ events: EventRow[] }>(root + 'events'),
    jobs: () => request<{ jobs: Job[] }>(root + 'delivery-jobs'),
    retry: (job: string) => request(root + `delivery-jobs/${job}/retry`, {}),
    proxies: () => request<{ proxies: Proxy[] }>(root + 'proxies'),
    credentials: () => request<{ credentials: Resource[] }>(root + 'credentials'),
    deleteCredential: (id: string) => request(root + `credentials/${id}`, undefined, 'DELETE'),
    deleteProxy: (id: string) => request(root + `proxies/${id}`, undefined, 'DELETE'),
    createCredential: (body: { name: string; kind: string; secret: string; username?: string }) =>
      request<Resource>(root + 'credentials', body),
    createProxy: (body: Omit<Proxy, 'id' | 'enabled'>) => request<Proxy>(root + 'proxies', body),
    testProxy: (id: string, url: string) =>
      request<{ ok: boolean; http_status?: number; duration_ms: number; error?: string }>(
        root + `proxies/${id}/test`,
        { url },
      ),
    sources: () => request<{ sources: Source[] }>(root + 'sources'),
    archived: () => request<{ sources: Source[] }>(root + 'sources?archived=true'),
    archive: (s: string) => request(source(s), undefined, 'DELETE'),
    getSource: (s: string) => request<Source>(source(s)),
    save: (s: string, name: string, draft: Draft) =>
      s
        ? request<Source>(source(s), { draft }, 'PATCH')
        : request<Source>(root + 'sources', { name, source_type: draft.source_type, draft }),
    test: (s: string) => request<Sample>(source(s) + '/test', {}),
    capture: (s: string, payload: unknown) =>
      request<{ id: string; expires_at: string }>(source(s) + '/capture', { payload }),
    samples: (s: string) =>
      request<{ samples: { id: string; payload: unknown; created_at: string }[] | null }>(
        source(s) + '/samples',
      ),
    publish: (s: string) => request<{ version: number; status: string }>(source(s) + '/publish', {}),
    status: (s: string, action: 'pause' | 'resume') =>
      request<{ status: string }>(source(s) + '/' + action, {}),
    preview: (s: string, payload: unknown, mapping: Mapping) =>
      request<Preview>(source(s) + '/mapping/preview', { payload, mapping }),
    evaluate: (
      s: string,
      mapped: Record<string, unknown>,
      old_fields: Record<string, unknown>,
      first_seen: boolean,
      triggers: Trigger[],
    ) =>
      request<{ results: Match[] }>(source(s) + '/triggers/preview', {
        mapped,
        old_fields,
        first_seen,
        triggers,
      }),
  }
}
export type Client = ReturnType<typeof projectApi>
