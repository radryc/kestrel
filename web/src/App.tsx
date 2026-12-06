import { useCallback, useEffect, useState } from 'react'
import { api, principal as storedPrincipal, setPrincipal } from './api'
import type { Inbox, Project, ReviewKind, WorkItem } from './types'
import {
  Badge,
  Empty,
  KindBadge,
  PriorityBadge,
  Spinner,
  StateBadge,
  timeAgo,
  WorkRow,
} from './components'
import IssueDetail from './IssueDetail'
import ReviewDetail from './ReviewDetail'

type View = 'inbox' | 'issues' | 'reviews'
type Selection = { kind: 'issue' | 'review'; ref: string } | null

export default function App() {
  const [projects, setProjects] = useState<Project[]>([])
  const [projectKey, setProjectKey] = useState('')
  const [view, setView] = useState<View>('inbox')
  const [selection, setSelection] = useState<Selection>(null)
  const [refresh, setRefresh] = useState(0)
  const [error, setError] = useState('')
  const [booted, setBooted] = useState(false)
  const [showProjectForm, setShowProjectForm] = useState(false)
  const [principalId, setPrincipalId] = useState(storedPrincipal())
  const [authMode, setAuthMode] = useState<'dev' | 'token' | 'oidc'>('dev')

  const loadProjects = useCallback(async () => {
    const ps = await api.projects.list()
    setProjects(ps)
    setProjectKey((prev) => prev || ps[0]?.key || '')
  }, [])

  useEffect(() => {
    Promise.all([api.me(), api.projects.list()])
      .then(([me, ps]) => {
        setAuthMode(me.authMode)
        setPrincipalId(me.authMode === 'dev' ? storedPrincipal() : me.principal)
        setProjects(ps)
        setProjectKey((prev) => prev || ps[0]?.key || '')
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setBooted(true))
  }, [])

  const changed = useCallback(() => setRefresh((r) => r + 1), [])

  const open = useCallback((item: WorkItem) => {
    setSelection({ kind: item.kind === 'review' ? 'review' : 'issue', ref: item.ref })
  }, [])

  const choosePrincipal = (value: string) => {
    setPrincipal(value)
    setPrincipalId(value.trim() || 'dev')
    setRefresh((r) => r + 1)
  }

  const project = projects.find((p) => p.key === projectKey)

  return (
    <div className="app">
      <TopBar
        projects={projects}
        projectKey={projectKey}
        onProject={setProjectKey}
        view={view}
        onView={(next) => {
          setView(next)
          setSelection(null)
        }}
        principalId={principalId}
        authMode={authMode}
        onPrincipal={choosePrincipal}
        onNewProject={() => setShowProjectForm(true)}
      />

      {error && (
        <div className="banner" role="alert">
          <span>{error}</span>
          <button onClick={() => setError('')} aria-label="dismiss">×</button>
        </div>
      )}

      <main className="main">
        {!booted ? (
          <Spinner />
        ) : showProjectForm || projects.length === 0 ? (
          <ProjectCreator
            canCancel={projects.length > 0}
            onCancel={() => setShowProjectForm(false)}
            onCreated={async (p) => {
              await loadProjects()
              setProjectKey(p.key)
              setShowProjectForm(false)
            }}
            onError={(e) => setError(e.message)}
          />
        ) : selection ? (
          <div className="detail-shell">
            <button className="back" onClick={() => setSelection(null)}>
              ← back
            </button>
            {selection.kind === 'issue' ? (
              <IssueDetail
                ref_={selection.ref}
                onChanged={changed}
                onError={setError}
              />
            ) : (
              <ReviewDetail
                ref_={selection.ref}
                onChanged={changed}
                onError={setError}
              />
            )}
          </div>
        ) : view === 'inbox' ? (
          <InboxView refresh={refresh} principalId={principalId} onOpen={open} onError={setError} />
        ) : view === 'issues' ? (
          <IssueList
            projectKey={projectKey}
            refresh={refresh}
            onOpen={open}
            onChanged={changed}
            onError={setError}
          />
        ) : (
          <ReviewBoard
            projectKey={projectKey}
            refresh={refresh}
            onOpen={open}
            onChanged={changed}
            onError={setError}
          />
        )}
      </main>

      <footer className="footer">
        <span>Kestrel · {project?.name || 'standalone'}</span>
        <span>v0.1 · API /api/v1</span>
      </footer>
    </div>
  )
}

function TopBar({
  projects,
  projectKey,
  onProject,
  view,
  onView,
  principalId,
  authMode,
  onPrincipal,
  onNewProject,
}: {
  projects: Project[]
  projectKey: string
  onProject: (key: string) => void
  view: View
  onView: (view: View) => void
  principalId: string
  authMode: 'dev' | 'token' | 'oidc'
  onPrincipal: (value: string) => void
  onNewProject: () => void
}) {
  return (
    <header className="topbar">
      <div className="brand">
        <span className="brand-mark">K</span>
        <span>
          <strong>Kestrel</strong>
          <span className="brand-sub">decide with evidence</span>
        </span>
      </div>

      <div className="topbar-controls">
        <select
          className="select"
          value={projectKey}
          onChange={(e) => onProject(e.target.value)}
          aria-label="project"
        >
          {projects.map((p) => (
            <option key={p.key} value={p.key}>
              {p.key} · {p.name}
            </option>
          ))}
        </select>
        <button className="ghost" onClick={onNewProject}>+ project</button>
        {authMode === 'dev' ? (
          <label className="principal">
            <span>as</span>
            <input
              defaultValue={principalId}
              onBlur={(e) => {
                if (e.target.value.trim() !== principalId) onPrincipal(e.target.value)
              }}
              aria-label="principal"
            />
          </label>
        ) : (
          <span className="principal signed-in">
            signed in as <strong>{principalId}</strong>
            <a href="/auth/logout">sign out</a>
          </span>
        )}
      </div>

      <nav className="tabs">
        <button className={view === 'inbox' ? 'active' : ''} onClick={() => onView('inbox')}>
          Inbox
        </button>
        <button className={view === 'issues' ? 'active' : ''} onClick={() => onView('issues')}>
          Track
        </button>
        <button className={view === 'reviews' ? 'active' : ''} onClick={() => onView('reviews')}>
          Review
        </button>
      </nav>
    </header>
  )
}

function ProjectCreator({
  canCancel,
  onCancel,
  onCreated,
  onError,
}: {
  canCancel: boolean
  onCancel: () => void
  onCreated: (p: Project) => void | Promise<void>
  onError: (e: Error) => void
}) {
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    setBusy(true)
    try {
      const p = await api.projects.create({ key, name, description })
      await onCreated(p)
    } catch (e) {
      onError(e as Error)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="panel narrow">
      <h1>Create a project</h1>
      <p className="muted">
        A project is the workspace for issues and reviews. The key becomes the
        reference prefix, for example <code>kes-42</code>.
      </p>
      <div className="form">
        <label>
          Key
          <input value={key} onChange={(e) => setKey(e.target.value)} placeholder="kes" />
        </label>
        <label>
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Kestrel" />
        </label>
        <label>
          Description
          <textarea
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            rows={3}
            placeholder="Optional"
          />
        </label>
        <div className="row">
          <button className="primary" disabled={busy} onClick={() => void submit()}>
            {busy ? 'Creating…' : 'Create project'}
          </button>
          {canCancel && (
            <button className="ghost" onClick={onCancel}>
              Cancel
            </button>
          )}
        </div>
      </div>
    </section>
  )
}

function InboxView({
  refresh,
  principalId,
  onOpen,
  onError,
}: {
  refresh: number
  principalId: string
  onOpen: (item: WorkItem) => void
  onError: (message: string) => void
}) {
  const [inbox, setInbox] = useState<Inbox | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    setLoading(true)
    api
      .inbox()
      .then(setInbox)
      .catch((e: Error) => onError(e.message))
      .finally(() => setLoading(false))
  }, [refresh, principalId, onError])

  if (loading && !inbox) return <Spinner />
  if (!inbox) return <Empty title="No inbox data" />

  const assigned = inbox.assigned ?? []
  const reviewQueue = inbox.reviewQueue ?? []
  const failingChecks = inbox.failingChecks ?? []
  const recentActivity = inbox.recentActivity ?? []

  return (
    <div className="grid-2">
      <section className="panel">
        <h2>Reviews waiting</h2>
        {reviewQueue.length === 0 ? (
          <Empty title="No open reviews" hint="Nothing is waiting on a decision." />
        ) : (
          <div className="stack">
            {reviewQueue.map((item) => (
              <ReviewCard key={item.id} item={item} onOpen={onOpen} />
            ))}
          </div>
        )}
      </section>

      <section className="panel">
        <h2>Assigned to {inbox.principal}</h2>
        {assigned.length === 0 ? (
          <Empty title="Nothing assigned" hint="You are clear." />
        ) : (
          <div className="stack">
            {assigned.map((item) => (
              <WorkRow key={item.id} item={item} onOpen={onOpen} />
            ))}
          </div>
        )}
      </section>

      <section className="panel">
        <h2>Failing checks</h2>
        {failingChecks.length === 0 ? (
          <Empty title="All checks green" />
        ) : (
          <div className="stack">
            {failingChecks.map((item) => (
              <ReviewCard key={item.id} item={item} onOpen={onOpen} />
            ))}
          </div>
        )}
      </section>

      <section className="panel">
        <h2>Recent activity</h2>
        <div className="timeline compact">
          {recentActivity.map((e) => (
            <div key={e.id} className="timeline-row">
              <span className="dot" />
              <span className="timeline-type">{e.type}</span>
              <span className="muted">by {e.actor}</span>
              <span className="timeline-time">{timeAgo(e.createdAt)}</span>
            </div>
          ))}
        </div>
      </section>
    </div>
  )
}

function ReviewCard({ item, onOpen }: { item: WorkItem; onOpen: (item: WorkItem) => void }) {
  const failing = item.checks?.filter((c) => c.status === 'failing').length ?? 0
  return (
    <button className="review-card" onClick={() => onOpen(item)}>
      <div className="review-head">
        <span className="work-ref">{item.ref}</span>
        <KindBadge item={item} />
        <StateBadge state={item.state} />
        <PriorityBadge priority={item.priority} />
        {item.risk && <Badge tone={item.risk === 'high' ? 'bad' : item.risk === 'low' ? 'ok' : 'warn'}>{item.risk} risk</Badge>}
        {failing > 0 && <Badge tone="bad">{failing} failing</Badge>}
      </div>
      <div className="review-title">{item.title}</div>
      {item.subjectRef && <code className="subject">{item.subjectRef}</code>}
      <div className="review-foot">
        <span>{item.assignee ? `owner ${item.assignee}` : 'unassigned'}</span>
        <span>{timeAgo(item.updatedAt)}</span>
      </div>
    </button>
  )
}

function IssueList({
  projectKey,
  refresh,
  onOpen,
  onChanged,
  onError,
}: {
  projectKey: string
  refresh: number
  onOpen: (item: WorkItem) => void
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [items, setItems] = useState<WorkItem[]>([])
  const [state, setState] = useState<'all' | 'open' | 'closed'>('open')
  const [showForm, setShowForm] = useState(false)
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [priority, setPriority] = useState('medium')
  const [assignee, setAssignee] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    if (!projectKey) return
    setLoading(true)
    api.issues
      .list(projectKey, state === 'all' ? undefined : state)
      .then(setItems)
      .catch((e: Error) => onError(e.message))
      .finally(() => setLoading(false))
  }, [projectKey, state, refresh, onError])

  const submit = async () => {
    try {
      const created = await api.issues.create(projectKey, {
        title,
        body,
        priority: priority as 'low' | 'medium' | 'high' | 'urgent',
        assignee,
      })
      setTitle('')
      setBody('')
      setAssignee('')
      setShowForm(false)
      onChanged()
      onOpen(created)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Issues</h2>
        <div className="row">
          {(['open', 'closed', 'all'] as const).map((s) => (
            <button
              key={s}
              className={state === s ? 'chip active' : 'chip'}
              onClick={() => setState(s)}
            >
              {s}
            </button>
          ))}
          <button className="primary" onClick={() => setShowForm((v) => !v)}>
            New issue
          </button>
        </div>
      </div>

      {showForm && (
        <div className="form inline">
          <label>
            Title
            <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="What is broken?" />
          </label>
          <label>
            Details
            <textarea value={body} onChange={(e) => setBody(e.target.value)} rows={3} />
          </label>
          <div className="row">
            <label>
              Priority
              <select value={priority} onChange={(e) => setPriority(e.target.value)}>
                <option>low</option>
                <option>medium</option>
                <option>high</option>
                <option>urgent</option>
              </select>
            </label>
            <label>
              Assignee
              <input value={assignee} onChange={(e) => setAssignee(e.target.value)} placeholder="alice" />
            </label>
          </div>
          <button className="primary" disabled={!title.trim()} onClick={() => void submit()}>
            Create issue
          </button>
        </div>
      )}

      {loading ? (
        <Spinner />
      ) : items.length === 0 ? (
        <Empty title="No issues" hint="Create the first one." />
      ) : (
        <div className="stack">
          {items.map((item) => (
            <WorkRow key={item.id} item={item} onOpen={onOpen} />
          ))}
        </div>
      )}
    </section>
  )
}

function ReviewBoard({
  projectKey,
  refresh,
  onOpen,
  onChanged,
  onError,
}: {
  projectKey: string
  refresh: number
  onOpen: (item: WorkItem) => void
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [items, setItems] = useState<WorkItem[]>([])
  const [kind, setKind] = useState<'all' | ReviewKind>('all')
  const [showForm, setShowForm] = useState(false)
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [reviewKind, setReviewKind] = useState<ReviewKind>('code')
  const [subjectRef, setSubjectRef] = useState('')
  const [risk, setRisk] = useState('medium')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    if (!projectKey) return
    setLoading(true)
    api.reviews
      .list(projectKey, kind === 'all' ? undefined : kind)
      .then(setItems)
      .catch((e: Error) => onError(e.message))
      .finally(() => setLoading(false))
  }, [projectKey, kind, refresh, onError])

  const submit = async () => {
    try {
      const created = await api.reviews.create(projectKey, {
        title,
        body,
        reviewKind,
        subjectRef,
        risk,
        priority: risk === 'high' ? 'high' : 'medium',
      })
      setTitle('')
      setBody('')
      setSubjectRef('')
      setShowForm(false)
      onChanged()
      onOpen(created)
    } catch (e) {
      onError((e as Error).message)
    }
  }

  const columns: { state: string; label: string }[] = [
    { state: 'open', label: 'Waiting' },
    { state: 'approved', label: 'Approved' },
    { state: 'rejected', label: 'Rejected' },
    { state: 'merged', label: 'Merged' },
  ]

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Review board</h2>
        <div className="row">
          <select value={kind} onChange={(e) => setKind(e.target.value as 'all' | ReviewKind)}>
            <option value="all">all kinds</option>
            <option value="code">code</option>
            <option value="deploy">deploy</option>
            <option value="incident">incident</option>
            <option value="design">design</option>
          </select>
          <button className="primary" onClick={() => setShowForm((v) => !v)}>
            New review
          </button>
        </div>
      </div>

      {showForm && (
        <div className="form inline">
          <label>
            Title
            <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="What needs a decision?" />
          </label>
          <div className="row">
            <label>
              Kind
              <select value={reviewKind} onChange={(e) => setReviewKind(e.target.value as ReviewKind)}>
                <option value="code">code</option>
                <option value="deploy">deploy</option>
                <option value="incident">incident</option>
                <option value="design">design</option>
              </select>
            </label>
            <label>
              Risk
              <select value={risk} onChange={(e) => setRisk(e.target.value)}>
                <option value="low">low</option>
                <option value="medium">medium</option>
                <option value="high">high</option>
              </select>
            </label>
          </div>
          <label>
            Subject ref
            <input
              value={subjectRef}
              onChange={(e) => setSubjectRef(e.target.value)}
              placeholder="guardian://prod/payments or monofs://repo/path@commit"
            />
          </label>
          <label>
            Context
            <textarea value={body} onChange={(e) => setBody(e.target.value)} rows={3} />
          </label>
          <button className="primary" disabled={!title.trim()} onClick={() => void submit()}>
            Create review
          </button>
        </div>
      )}

      {loading ? (
        <Spinner />
      ) : (
        <div className="board">
          {columns.map((col) => {
            const rows = items.filter((i) => i.state === col.state)
            return (
              <div className="column" key={col.state}>
                <div className="column-head">
                  <span>{col.label}</span>
                  <span className="count">{rows.length}</span>
                </div>
                {rows.map((item) => (
                  <ReviewCard key={item.id} item={item} onOpen={onOpen} />
                ))}
                {rows.length === 0 && <div className="column-empty">empty</div>}
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
