import type {
  Check,
  Comment,
  CreateWorkItemInput,
  Detail,
  Inbox,
  Link,
  LinkKind,
  Me,
  OnCallStatus,
  OnCallSyncResult,
  Project,
  State,
  Vote,
  VoteDecision,
  WorkItem,
} from './types'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export function principal(): string {
  return localStorage.getItem('kestrel.principal') || 'dev'
}

export function setPrincipal(value: string) {
  localStorage.setItem('kestrel.principal', value.trim() || 'dev')
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Content-Type', 'application/json')
  headers.set('X-Kestrel-Principal', principal())
  const res = await fetch(`/api/v1${path}`, { ...init, headers })
  if (!res.ok) {
    let message = res.statusText
    try {
      const body = await res.json()
      message = body?.error?.message || message
    } catch {
      /* ignore */
    }
    if (res.status === 401) {
      const returnTo = encodeURIComponent(window.location.pathname + window.location.search)
      window.location.href = `/auth/login?return_to=${returnTo}`
    }
    throw new ApiError(res.status, message)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

function json(body: unknown): RequestInit {
  return { body: JSON.stringify(body) }
}

export const api = {
  me: () => request<Me>('/me'),
  projects: {
    list: () => request<Project[]>('/projects'),
    create: (inp: { key: string; name: string; description?: string }) =>
      request<Project>('/projects', { method: 'POST', ...json(inp) }),
  },
  issues: {
    list: (key: string, state?: State) =>
      request<WorkItem[]>(
        `/projects/${key}/issues${state ? `?state=${state}` : ''}`,
      ),
    create: (key: string, inp: CreateWorkItemInput) =>
      request<WorkItem>(`/projects/${key}/issues`, { method: 'POST', ...json(inp) }),
    update: (ref: string, patch: Record<string, unknown>) =>
      request<WorkItem>(`/issues/${ref}`, { method: 'PATCH', ...json(patch) }),
  },
  reviews: {
    list: (key: string, reviewKind?: string) =>
      request<WorkItem[]>(
        `/projects/${key}/reviews${reviewKind ? `?reviewKind=${reviewKind}` : ''}`,
      ),
    create: (key: string, inp: CreateWorkItemInput) =>
      request<WorkItem>(`/projects/${key}/reviews`, { method: 'POST', ...json(inp) }),
    update: (ref: string, patch: Record<string, unknown>) =>
      request<WorkItem>(`/reviews/${ref}`, { method: 'PATCH', ...json(patch) }),
    decide: (ref: string, decision: VoteDecision, comment: string) =>
      request<WorkItem>(`/reviews/${ref}/decision`, {
        method: 'POST',
        ...json({ decision, comment }),
      }),
    checks: (ref: string) => request<Check[]>(`/reviews/${ref}/checks`),
    addCheck: (ref: string, inp: { name: string; status: string; detail?: string }) =>
      request<Check>(`/reviews/${ref}/checks`, { method: 'POST', ...json(inp) }),
  },
  items: {
    detail: (kind: 'issues' | 'reviews', ref: string) =>
      request<Detail>(`/${kind}/${ref}`),
    comment: (kind: 'issues' | 'reviews', ref: string, body: string, anchor = '') =>
      request<Comment>(`/${kind}/${ref}/comments`, {
        method: 'POST',
        ...json({ body, anchor }),
      }),
    link: (
      kind: 'issues' | 'reviews',
      ref: string,
      inp: { kind: LinkKind; ref: string; label?: string },
    ) => request<Link>(`/${kind}/${ref}/links`, { method: 'POST', ...json(inp) }),
  },
  inbox: () => request<Inbox>('/inbox'),
  oncall: {
    status: () => request<OnCallStatus>('/oncall'),
    sync: () => request<OnCallSyncResult>('/oncall/sync', { method: 'POST' }),
  },
  events: (limit = 50) => request<unknown[]>(`/events?limit=${limit}`),
  votes: (ref: string) => request<Vote[]>(`/reviews/${ref}/votes`),
}
