import { useCallback, useEffect, useMemo, useState } from 'react'
import { api, principal as storedPrincipal, setPrincipal } from './api'
import type { Inbox, OnCallStatus, Priority, Project, ReviewKind, State, WorkItem } from './types'
import {
  Avatar,
  Empty,
  PageHeader,
  ReviewCard,
  ReviewRow,
  Spinner,
  WorkRow,
  eventLabel,
  fmtDate,
  isIssueDone,
  stateLabel,
  timeAgo,
} from './components'
import {
  ArrowLeftIcon,
  CheckCircleIcon,
  ChevronRightIcon,
  InboxIcon,
  ListIcon,
  MenuIcon,
  PlusIcon,
  ReviewIcon,
  SearchIcon,
  XIcon,
} from './icons'
import IssueDetail from './IssueDetail'
import ReviewDetail from './ReviewDetail'
import CommandPalette from './CommandPalette'
import { CreateItemModal, ProjectForm, ProjectModal } from './CreateModals'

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
  const [principalId, setPrincipalId] = useState(storedPrincipal())
  const [authMode, setAuthMode] = useState<'dev' | 'token' | 'oidc'>('dev')
  const [items, setItems] = useState<WorkItem[]>([])
  const [itemsLoading, setItemsLoading] = useState(false)
  const [inbox, setInbox] = useState<Inbox | null>(null)
  const [inboxLoading, setInboxLoading] = useState(false)
  const [createMode, setCreateMode] = useState<null | 'issue' | 'review' | 'project'>(null)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [oncall, setOncall] = useState<OnCallStatus | null>(null)
  const [oncallSyncing, setOncallSyncing] = useState(false)
  const [syncNote, setSyncNote] = useState('')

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

  useEffect(() => {
    if (!projectKey) {
      setItems([])
      return
    }
    let cancelled = false
    setItemsLoading(true)
    Promise.all([api.issues.list(projectKey), api.reviews.list(projectKey)])
      .then(([issues, reviews]) => {
        if (!cancelled) setItems([...issues, ...reviews])
      })
      .catch((e: Error) => {
        if (!cancelled) setError(e.message)
      })
      .finally(() => {
        if (!cancelled) setItemsLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [projectKey, refresh])

  useEffect(() => {
    let cancelled = false
    api
      .oncall.status()
      .then((status) => {
        if (!cancelled) setOncall(status)
      })
      .catch(() => {
        if (!cancelled) setOncall(null)
      })
    return () => {
      cancelled = true
    }
  }, [refresh])

  useEffect(() => {
    let cancelled = false
    setInboxLoading(true)
    api
      .inbox()
      .then((data) => {
        if (!cancelled) setInbox(data)
      })
      .catch((e: Error) => {
        if (!cancelled) setError(e.message)
      })
      .finally(() => {
        if (!cancelled) setInboxLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [refresh, principalId])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen(true)
        return
      }
      if (e.key === '/') {
        const target = e.target as HTMLElement | null
        const tag = target?.tagName
        const editable =
          target?.isContentEditable || tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
        if (!editable) {
          e.preventDefault()
          setPaletteOpen(true)
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const changed = useCallback(() => setRefresh((r) => r + 1), [])

  const open = useCallback((item: WorkItem) => {
    setSelection({ kind: item.kind === 'review' ? 'review' : 'issue', ref: item.ref })
    setSidebarOpen(false)
  }, [])

  const chooseView = useCallback((next: View) => {
    setView(next)
    setSelection(null)
    setSidebarOpen(false)
  }, [])

  const choosePrincipal = (value: string) => {
    setPrincipal(value)
    setPrincipalId(value.trim() || 'dev')
    setRefresh((r) => r + 1)
  }

  const chooseProject = (key: string) => {
    setProjectKey(key)
    setSelection(null)
  }

  const project = projects.find((p) => p.key === projectKey)
  const issueItems = useMemo(() => items.filter((i) => i.kind === 'issue'), [items])
  const reviewItems = useMemo(() => items.filter((i) => i.kind === 'review'), [items])
  const openIssues = issueItems.filter((i) => !isIssueDone(i.state)).length
  const openReviews = reviewItems.filter((i) => i.state === 'open').length
  const inboxCount = inbox
    ? new Set([
        ...inbox.assigned.map((i) => i.id),
        ...inbox.reviewQueue.map((i) => i.id),
      ]).size
    : 0
  const assigneeOptions = useMemo(() => {
    const set = new Set<string>()
    for (const item of items) {
      if (item.assignee) set.add(item.assignee)
      if (item.createdBy) set.add(item.createdBy)
    }
    if (principalId) set.add(principalId)
    if (oncall?.assignee) set.add(oncall.assignee)
    return Array.from(set).sort((a, b) => a.localeCompare(b))
  }, [items, principalId, oncall])

  const syncOncall = useCallback(async () => {
    setOncallSyncing(true)
    try {
      const res = await api.oncall.sync()
      setSyncNote(res.updated > 0 ? `${res.updated} reassigned to ${res.assignee}` : `Up to date · ${res.assignee}`)
      changed()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setOncallSyncing(false)
    }
  }, [changed])

  return (
    <>
      {error && (
        <div className="banner" role="alert">
          <span>{error}</span>
          <button onClick={() => setError('')} aria-label="Dismiss">
            <XIcon size={14} />
          </button>
        </div>
      )}

      {!booted ? (
        <div className="boot">
          <Spinner />
        </div>
      ) : projects.length === 0 ? (
        <Onboarding
          onCreated={async (p) => {
            setProjects([p])
            setProjectKey(p.key)
          }}
          onError={(m) => setError(m)}
        />
      ) : (
        <div className="app-shell">
          <datalist id="kestrel-assignees">
            {assigneeOptions.map((name) => (
              <option key={name} value={name} />
            ))}
          </datalist>
          <Sidebar
            open={sidebarOpen}
            projects={projects}
            projectKey={projectKey}
            onProject={chooseProject}
            view={view}
            onView={chooseView}
            issueCount={openIssues}
            reviewCount={openReviews}
            inboxCount={inboxCount}
            principalId={principalId}
            authMode={authMode}
            onPrincipal={choosePrincipal}
            onNewProject={() => {
              setCreateMode('project')
              setSidebarOpen(false)
            }}
            onNew={(kind) => {
              setCreateMode(kind)
              setSidebarOpen(false)
            }}
            onPalette={() => {
              setPaletteOpen(true)
              setSidebarOpen(false)
            }}
            oncall={oncall}
            oncallSyncing={oncallSyncing}
            syncNote={syncNote}
            onSyncOncall={() => void syncOncall()}
          />

          {sidebarOpen && (
            <div className="sidebar-backdrop" onClick={() => setSidebarOpen(false)} />
          )}

          <div className="app-main">
            <TopBar
              project={project}
              onOpenPalette={() => setPaletteOpen(true)}
              onMenu={() => setSidebarOpen(true)}
            />

            <main className="content">
              {selection ? (
                <div className="detail-shell">
                  <button className="back-link" onClick={() => setSelection(null)}>
                    <ArrowLeftIcon size={14} />
                    Back
                  </button>
                  {selection.kind === 'issue' ? (
                    <IssueDetail ref_={selection.ref} refresh={refresh} onChanged={changed} onError={setError} />
                  ) : (
                    <ReviewDetail ref_={selection.ref} refresh={refresh} onChanged={changed} onError={setError} />
                  )}
                </div>
              ) : view === 'inbox' ? (
                <InboxView
                  inbox={inbox}
                  loading={inboxLoading}
                  onOpen={open}
                  onNavigate={chooseView}
                  onNewIssue={() => setCreateMode('issue')}
                />
              ) : view === 'issues' ? (
                <TrackView
                  items={issueItems}
                  loading={itemsLoading}
                  projectName={project?.name || projectKey}
                  onOpen={open}
                  onNewIssue={() => setCreateMode('issue')}
                />
              ) : (
                <ReviewBoard
                  items={reviewItems}
                  loading={itemsLoading}
                  projectName={project?.name || projectKey}
                  onOpen={open}
                  onNewReview={() => setCreateMode('review')}
                />
              )}
            </main>
          </div>

          {paletteOpen && (
            <CommandPalette
              items={items}
              projects={projects}
              currentProjectKey={projectKey}
              onClose={() => setPaletteOpen(false)}
              onNavigate={chooseView}
              onOpen={open}
              onNew={(kind) => setCreateMode(kind)}
              onSwitchProject={chooseProject}
            />
          )}

          {createMode === 'issue' && projectKey && (
            <CreateItemModal
              kind="issue"
              projectKey={projectKey}
              projectName={project?.name}
              onClose={() => setCreateMode(null)}
              onCreated={async (item) => {
                setCreateMode(null)
                changed()
                open(item)
              }}
              onError={(m) => setError(m)}
            />
          )}

          {createMode === 'review' && projectKey && (
            <CreateItemModal
              kind="review"
              projectKey={projectKey}
              projectName={project?.name}
              onClose={() => setCreateMode(null)}
              onCreated={async (item) => {
                setCreateMode(null)
                changed()
                open(item)
              }}
              onError={(m) => setError(m)}
            />
          )}

          {createMode === 'project' && (
            <ProjectModal
              onClose={() => setCreateMode(null)}
              onCreated={async (p) => {
                const ps = await api.projects.list()
                setProjects(ps)
                setProjectKey(p.key)
                setSelection(null)
                setCreateMode(null)
              }}
              onError={(m) => setError(m)}
            />
          )}
        </div>
      )}
    </>
  )
}

function Onboarding({
  onCreated,
  onError,
}: {
  onCreated: (p: Project) => void | Promise<void>
  onError: (message: string) => void
}) {
  return (
    <div className="setup">
      <div className="setup-card">
        <div className="setup-brand">
          <span className="brand-mark">K</span>
          <div>
            <strong>Kestrel</strong>
            <span>Decide with evidence</span>
          </div>
        </div>
        <h1>Set up your first project</h1>
        <p className="muted">
          A project groups issues and reviews. Create one to start tracking work and decisions.
        </p>
        <ProjectForm onCreated={onCreated} onError={onError} />
      </div>
    </div>
  )
}

function Sidebar({
  open,
  projects,
  projectKey,
  onProject,
  view,
  onView,
  issueCount,
  reviewCount,
  inboxCount,
  principalId,
  authMode,
  onPrincipal,
  onNewProject,
  onNew,
  onPalette,
  oncall,
  oncallSyncing,
  syncNote,
  onSyncOncall,
}: {
  open: boolean
  projects: Project[]
  projectKey: string
  onProject: (key: string) => void
  view: View
  onView: (view: View) => void
  issueCount: number
  reviewCount: number
  inboxCount: number
  principalId: string
  authMode: 'dev' | 'token' | 'oidc'
  onPrincipal: (value: string) => void
  onNewProject: () => void
  onNew: (kind: 'issue' | 'review') => void
  onPalette: () => void
  oncall: OnCallStatus | null
  oncallSyncing: boolean
  syncNote: string
  onSyncOncall: () => void
}) {
  const oncallSame =
    !!oncall?.configured && !!oncall.assignee && oncall.assignee === principalId && !oncall.error

  return (
    <aside className={`sidebar ${open ? 'open' : ''}`}>
      <div className="sidebar-brand">
        <span className="brand-mark">K</span>
        <div>
          <strong>Kestrel</strong>
          <span>Decide with evidence</span>
        </div>
      </div>

      <div className="project-switch">
        <label htmlFor="project-select">Project</label>
        <select
          id="project-select"
          value={projectKey}
          onChange={(e) => onProject(e.target.value)}
          aria-label="Project"
        >
          {projects.map((p) => (
            <option key={p.key} value={p.key}>
              {p.key.toUpperCase()} · {p.name}
            </option>
          ))}
        </select>
      </div>

      <div className="sidebar-section-label">Workspace</div>
      <nav className="nav-list">
        <button
          className={`nav-item ${view === 'inbox' ? 'active' : ''}`}
          onClick={() => onView('inbox')}
          aria-current={view === 'inbox' ? 'page' : undefined}
        >
          <InboxIcon size={16} />
          <span>Inbox</span>
          {inboxCount > 0 && <span className="nav-count highlight">{inboxCount}</span>}
        </button>
        <button
          className={`nav-item ${view === 'issues' ? 'active' : ''}`}
          onClick={() => onView('issues')}
          aria-current={view === 'issues' ? 'page' : undefined}
        >
          <ListIcon size={16} />
          <span>Track</span>
          {issueCount > 0 && <span className="nav-count">{issueCount}</span>}
        </button>
        <button
          className={`nav-item ${view === 'reviews' ? 'active' : ''}`}
          onClick={() => onView('reviews')}
          aria-current={view === 'reviews' ? 'page' : undefined}
        >
          <ReviewIcon size={16} />
          <span>Review</span>
          {reviewCount > 0 && <span className="nav-count">{reviewCount}</span>}
        </button>
      </nav>

      <div className="sidebar-section-label">Create</div>
      <div className="nav-list">
        <button className="nav-item" onClick={() => onNew('issue')}>
          <PlusIcon size={16} />
          <span>New issue</span>
        </button>
        <button className="nav-item" onClick={() => onNew('review')}>
          <PlusIcon size={16} />
          <span>New review</span>
        </button>
      </div>

      <div className="sidebar-spacer" />

      <button className="nav-item sidebar-search" onClick={onPalette}>
        <SearchIcon size={15} />
        <span>Search</span>
        <span className="kbd">⌘K</span>
      </button>

      <div className="sidebar-footer">
        {oncall?.configured && !oncallSame && (
          <div className="oncall-card">
            <div className="oncall-head">
              <span className="oncall-dot" aria-hidden />
              <span>Current on-call</span>
            </div>
            <div className="oncall-row">
              <Avatar name={oncall.assignee || 'oncall'} size="sm" />
              <div className="oncall-info">
                <strong>{oncall.assignee || (oncall.error ? 'Unavailable' : 'Unknown')}</strong>
                <span>{oncall.error ? 'Provider error' : syncNote || oncall.source || 'Auto-assign enabled'}</span>
              </div>
              <button
                className="link-btn"
                onClick={onSyncOncall}
                disabled={oncallSyncing}
                title="Reassign active oncall-labelled issues to the current on-call engineer"
              >
                {oncallSyncing ? 'Syncing…' : 'Sync'}
              </button>
            </div>
          </div>
        )}
        {authMode === 'dev' ? (
          <div className="principal-switch">
            <Avatar name={principalId} size="md" />
            <div className="principal-fields">
              <div className="principal-head">
                <label htmlFor="principal-input">Acting as</label>
                {oncallSame && (
                  <button
                    type="button"
                    className="link-btn"
                    onClick={onSyncOncall}
                    disabled={oncallSyncing}
                    title="Reassign active oncall-labelled issues to the current on-call engineer"
                  >
                    {oncallSyncing ? 'Syncing…' : 'Sync'}
                  </button>
                )}
              </div>
              <input
                id="principal-input"
                key={principalId}
                defaultValue={principalId}
                onBlur={(e) => {
                  if (e.target.value.trim() !== principalId) onPrincipal(e.target.value)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') e.currentTarget.blur()
                }}
                aria-label="Principal"
              />
            </div>
          </div>
        ) : (
          <div className="principal-signed">
            <Avatar name={principalId} size="md" />
            <div>
              <strong>{principalId}</strong>
              <a href="/auth/logout">Sign out</a>
            </div>
          </div>
        )}
        <div className="sidebar-footer-links">
          <button className="link-btn" onClick={onNewProject}>
            <PlusIcon size={12} /> New project
          </button>
          <span className="version">v0.1</span>
        </div>
      </div>
    </aside>
  )
}

function TopBar({
  project,
  onOpenPalette,
  onMenu,
}: {
  project?: Project
  onOpenPalette: () => void
  onMenu: () => void
}) {
  return (
    <header className="topbar">
      <button className="btn btn-ghost btn-icon menu-btn" onClick={onMenu} aria-label="Open navigation">
        <MenuIcon size={18} />
      </button>
      <div className="breadcrumb">
        <span className="breadcrumb-project">{project?.key.toUpperCase() || 'KESTREL'}</span>
        <ChevronRightIcon size={13} />
        <span>{project?.name || 'Workspace'}</span>
      </div>
      <button className="topbar-search" onClick={onOpenPalette} type="button">
        <SearchIcon size={14} />
        <span>Search or jump to…</span>
        <span className="kbd">⌘K</span>
      </button>
    </header>
  )
}

function InboxView({
  inbox,
  loading,
  onOpen,
  onNavigate,
  onNewIssue,
}: {
  inbox: Inbox | null
  loading: boolean
  onOpen: (item: WorkItem) => void
  onNavigate: (view: View) => void
  onNewIssue: () => void
}) {
  if (loading && !inbox) return <Spinner />
  if (!inbox) return <Empty title="No inbox data" />

  const assigned = inbox.assigned ?? []
  const reviewQueue = inbox.reviewQueue ?? []
  const failingChecks = inbox.failingChecks ?? []
  const recentActivity = inbox.recentActivity ?? []
  const allClear = assigned.length === 0 && reviewQueue.length === 0 && failingChecks.length === 0

  return (
    <div className="page">
      <PageHeader
        title="Inbox"
        subtitle={`What needs your attention, ${inbox.principal}`}
        actions={
          <button className="btn btn-primary" onClick={onNewIssue}>
            <PlusIcon size={14} /> New issue
          </button>
        }
      />

      <div className="stat-strip">
        <button className="stat-card stat-review" onClick={() => onNavigate('reviews')}>
          <span className="stat-icon">
            <ReviewIcon size={16} />
          </span>
          <span className="stat-body">
            <strong>{reviewQueue.length}</strong>
            <span>Reviews waiting</span>
          </span>
        </button>
        <button className="stat-card stat-issue" onClick={() => onNavigate('issues')}>
          <span className="stat-icon">
            <ListIcon size={16} />
          </span>
          <span className="stat-body">
            <strong>{assigned.length}</strong>
            <span>Assigned to you</span>
          </span>
        </button>
        <button
          className={`stat-card ${failingChecks.length > 0 ? 'stat-bad' : 'stat-ok'}`}
          onClick={() => onNavigate('reviews')}
        >
          <span className="stat-icon">
            <CheckCircleIcon size={16} />
          </span>
          <span className="stat-body">
            <strong>{failingChecks.length}</strong>
            <span>Failing checks</span>
          </span>
        </button>
      </div>

      {allClear && (
        <div className="all-clear">
          <CheckCircleIcon size={16} />
          <span>You're all caught up.</span>
          <button className="link-btn" onClick={() => onNavigate('issues')}>
            Browse issues
          </button>
        </div>
      )}

      <div className="inbox-grid">
        <div className="inbox-main">
          <section className="panel panel-flush">
            <div className="panel-head panel-head-padded">
              <h2>Reviews awaiting decision</h2>
              <span className="panel-count">{reviewQueue.length}</span>
              <span className="panel-hint">Open reviews across projects</span>
            </div>
            {reviewQueue.length === 0 ? (
              <div className="panel-empty">
                <Empty title="No reviews waiting" hint="Nothing is blocked on a decision." />
              </div>
            ) : (
              <div className="list">
                {reviewQueue.map((item) => (
                  <ReviewRow key={item.id} item={item} onOpen={onOpen} />
                ))}
              </div>
            )}
          </section>

          <section className="panel panel-flush">
            <div className="panel-head panel-head-padded">
              <h2>Assigned to {inbox.principal}</h2>
              <span className="panel-count">{assigned.length}</span>
            </div>
            {assigned.length === 0 ? (
              <div className="panel-empty">
                <Empty title="Nothing assigned" hint="You are clear." />
              </div>
            ) : (
              <div className="list">
                {assigned.map((item) => (
                  <WorkRow key={item.id} item={item} onOpen={onOpen} />
                ))}
              </div>
            )}
          </section>

          <section className="panel panel-flush">
            <div className="panel-head panel-head-padded">
              <h2>Failing checks</h2>
              <span className="panel-count">{failingChecks.length}</span>
            </div>
            {failingChecks.length === 0 ? (
              <div className="panel-empty">
                <Empty title="All checks green" />
              </div>
            ) : (
              <div className="list">
                {failingChecks.map((item) => (
                  <ReviewRow key={item.id} item={item} onOpen={onOpen} />
                ))}
              </div>
            )}
          </section>
        </div>

        <aside className="inbox-rail">
          <section className="panel">
            <div className="panel-head">
              <h2>Recent activity</h2>
            </div>
            {recentActivity.length === 0 ? (
              <Empty title="No activity yet" />
            ) : (
              <div className="activity-feed">
                {recentActivity.slice(0, 12).map((e) => (
                  <div className="activity-event" key={e.id}>
                    <span className="event-dot" aria-hidden />
                    <span className="activity-event-text">
                      <strong>{e.actor}</strong> {eventLabel(e)}
                    </span>
                    <span className="activity-event-time" title={fmtDate(e.createdAt)}>
                      {timeAgo(e.createdAt)}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </section>
        </aside>
      </div>
    </div>
  )
}

const priorityValues: Priority[] = ['low', 'medium', 'high', 'urgent']

function TrackView({
  items,
  loading,
  projectName,
  onOpen,
  onNewIssue,
}: {
  items: WorkItem[]
  loading: boolean
  projectName: string
  onOpen: (item: WorkItem) => void
  onNewIssue: () => void
}) {
  const [stateFilter, setStateFilter] = useState<'active' | 'closed' | 'all'>('active')
  const [statusFilter, setStatusFilter] = useState<'all' | State>('all')
  const [priorityFilter, setPriorityFilter] = useState<'all' | Priority>('all')
  const [query, setQuery] = useState('')

  const counts = useMemo(
    () => ({
      active: items.filter((i) => !isIssueDone(i.state)).length,
      closed: items.filter((i) => isIssueDone(i.state)).length,
      all: items.length,
    }),
    [items],
  )

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return items
      .filter(
        (i) =>
          (stateFilter === 'all' ||
            (stateFilter === 'active' ? !isIssueDone(i.state) : isIssueDone(i.state))) &&
          (statusFilter === 'all' || i.state === statusFilter) &&
          (priorityFilter === 'all' || i.priority === priorityFilter) &&
          (!q ||
            [i.ref, i.title, i.assignee, ...(i.labels || [])].join(' ').toLowerCase().includes(q)),
      )
      .sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime())
  }, [items, stateFilter, statusFilter, priorityFilter, query])

  const hasFilters =
    stateFilter !== 'active' || statusFilter !== 'all' || priorityFilter !== 'all' || query.trim() !== ''
  const clearFilters = () => {
    setStateFilter('active')
    setStatusFilter('all')
    setPriorityFilter('all')
    setQuery('')
  }

  return (
    <div className="page">
      <PageHeader
        title="Track"
        subtitle={`Issues in ${projectName}`}
        actions={
          <button className="btn btn-primary" onClick={onNewIssue}>
            <PlusIcon size={14} /> New issue
          </button>
        }
      />

      <div className="toolbar">
        <div className="segmented" role="tablist" aria-label="Issue state">
          {(['active', 'closed', 'all'] as const).map((s) => (
            <button
              key={s}
              role="tab"
              aria-selected={stateFilter === s}
              className={stateFilter === s ? 'active' : ''}
              onClick={() => setStateFilter(s)}
            >
              {s.charAt(0).toUpperCase() + s.slice(1)}
              <span className="seg-count">{counts[s]}</span>
            </button>
          ))}
        </div>
        <div className="toolbar-spacer" />
        <div className="search-field">
          <SearchIcon size={14} />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter issues…"
            aria-label="Filter issues"
          />
        </div>
        <select
          className="toolbar-select"
          value={statusFilter}
          onChange={(e) => {
            const next = e.target.value as 'all' | State
            setStatusFilter(next)
            if (next !== 'all') setStateFilter('all')
          }}
          aria-label="Status filter"
        >
          <option value="all">Any status</option>
          {(['open', 'in_progress', 'in_review', 'blocked', 'closed', 'wont_fix', 'duplicate'] as State[]).map((state) => (
            <option key={state} value={state}>
              {stateLabel(state)}
            </option>
          ))}
        </select>
        <select
          className="toolbar-select"
          value={priorityFilter}
          onChange={(e) => setPriorityFilter(e.target.value as 'all' | Priority)}
          aria-label="Priority filter"
        >
          <option value="all">Any priority</option>
          {priorityValues.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>
      </div>

      <div className="track-layout">
      <section className="panel panel-flush">
        {loading ? (
          <Spinner />
        ) : filtered.length === 0 ? (
          <div className="panel-empty">
            {items.length === 0 ? (
              <Empty
                title="No issues yet"
                hint="Track bugs, tasks, and follow-ups here."
                action={
                  <button className="btn btn-primary btn-sm" onClick={onNewIssue}>
                    <PlusIcon size={13} /> New issue
                  </button>
                }
              />
            ) : (
              <Empty
                title="No matching issues"
                hint="Try a different search or clear your filters."
                action={
                  hasFilters ? (
                    <button className="btn btn-ghost btn-sm" onClick={clearFilters}>
                      Clear filters
                    </button>
                  ) : undefined
                }
              />
            )}
          </div>
        ) : (
          <>
            <div className="list-head work-row">
              <span />
              <span>ID</span>
              <span>Title</span>
              <span />
              <span>Assignee</span>
              <span />
              <span>Updated</span>
            </div>
            <div className="list">
              {filtered.map((item) => (
                <WorkRow key={item.id} item={item} onOpen={onOpen} />
              ))}
            </div>
          </>
        )}
      </section>
      <aside className="panel track-side">
        <div className="panel-head"><h2>Issue overview</h2></div>
        <div className="track-side-body">
          <div className="track-stat-grid">
            <div><span>Open</span><strong>{items.filter((i) => i.state === 'open').length}</strong></div>
            <div><span>In progress</span><strong>{items.filter((i) => i.state === 'in_progress').length}</strong></div>
            <div><span>Blocked</span><strong>{items.filter((i) => i.state === 'blocked').length}</strong></div>
            <div><span>Urgent</span><strong>{items.filter((i) => i.priority === 'urgent').length}</strong></div>
          </div>
          <h3>Recently updated</h3>
          <ul className="track-recent">
            {[...items]
              .sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime())
              .slice(0, 5)
              .map((item) => (
                <li key={item.id}>
                  <button type="button" className="link-btn" onClick={() => onOpen(item)}>
                    {item.ref} · {item.title}
                  </button>
                </li>
              ))}
            {items.length === 0 && <li className="faint">No issues yet.</li>}
          </ul>
        </div>
      </aside>
      </div>
    </div>
  )
}

const reviewKindValues: ReviewKind[] = ['code', 'deploy', 'incident', 'design']

function ReviewBoard({
  items,
  loading,
  projectName,
  onOpen,
  onNewReview,
}: {
  items: WorkItem[]
  loading: boolean
  projectName: string
  onOpen: (item: WorkItem) => void
  onNewReview: () => void
}) {
  const [kindFilter, setKindFilter] = useState<'all' | ReviewKind>('all')
  const [riskFilter, setRiskFilter] = useState<'all' | 'low' | 'medium' | 'high'>('all')
  const [query, setQuery] = useState('')

  const kindCounts = useMemo(() => {
    const map: Record<string, number> = { all: items.length }
    for (const k of reviewKindValues) map[k] = items.filter((i) => i.reviewKind === k).length
    return map
  }, [items])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return items.filter(
      (i) =>
        (kindFilter === 'all' || i.reviewKind === kindFilter) &&
        (riskFilter === 'all' || i.risk === riskFilter) &&
        (!q ||
          [i.ref, i.title, i.subjectRef || '', ...(i.labels || [])]
            .join(' ')
            .toLowerCase()
            .includes(q)),
    )
  }, [items, kindFilter, riskFilter, query])

  const columns: { state: State; label: string }[] = [
    { state: 'open', label: 'Waiting' },
    { state: 'approved', label: 'Approved' },
    { state: 'rejected', label: 'Rejected' },
    { state: 'merged', label: 'Merged' },
  ]

  const hasFilters = kindFilter !== 'all' || riskFilter !== 'all' || query.trim() !== ''

  return (
    <div className="page">
      <PageHeader
        title="Review"
        subtitle={`Decisions on code, deploys, incidents, and designs in ${projectName}`}
        actions={
          <button className="btn btn-primary" onClick={onNewReview}>
            <PlusIcon size={14} /> New review
          </button>
        }
      />

      <div className="toolbar">
        <div className="segmented" role="tablist" aria-label="Review kind">
          <button
            role="tab"
            aria-selected={kindFilter === 'all'}
            className={kindFilter === 'all' ? 'active' : ''}
            onClick={() => setKindFilter('all')}
          >
            All <span className="seg-count">{kindCounts.all}</span>
          </button>
          {reviewKindValues.map((k) => (
            <button
              key={k}
              role="tab"
              aria-selected={kindFilter === k}
              className={kindFilter === k ? 'active' : ''}
              onClick={() => setKindFilter(k)}
            >
              {k.charAt(0).toUpperCase() + k.slice(1)}
              <span className="seg-count">{kindCounts[k] || 0}</span>
            </button>
          ))}
        </div>
        <div className="toolbar-spacer" />
        <div className="search-field">
          <SearchIcon size={14} />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter reviews…"
            aria-label="Filter reviews"
          />
        </div>
        <select
          className="toolbar-select"
          value={riskFilter}
          onChange={(e) => setRiskFilter(e.target.value as 'all' | 'low' | 'medium' | 'high')}
          aria-label="Risk filter"
        >
          <option value="all">Any risk</option>
          <option value="low">Low risk</option>
          <option value="medium">Medium risk</option>
          <option value="high">High risk</option>
        </select>
      </div>

      {loading ? (
        <Spinner />
      ) : items.length === 0 ? (
        <div className="panel panel-flush">
          <div className="panel-empty">
            <Empty
              title="No reviews yet"
              hint="Request a decision on a deploy, code change, incident, or design."
              action={
                <button className="btn btn-primary btn-sm" onClick={onNewReview}>
                  <PlusIcon size={13} /> New review
                </button>
              }
            />
          </div>
        </div>
      ) : filtered.length === 0 ? (
        <div className="panel panel-flush">
          <div className="panel-empty">
            <Empty
              title="No reviews match these filters"
              hint="Try a different kind, risk, or search."
              action={
                hasFilters ? (
                  <button
                    className="btn btn-ghost btn-sm"
                    onClick={() => {
                      setKindFilter('all')
                      setRiskFilter('all')
                      setQuery('')
                    }}
                  >
                    Clear filters
                  </button>
                ) : undefined
              }
            />
          </div>
        </div>
      ) : (
        <div className="board">
          {columns.map((col) => {
            const rows = filtered.filter((i) => i.state === col.state)
            return (
              <div className="column" key={col.state}>
                <div className="column-head">
                  <span className={`column-dot column-dot-${col.state}`} aria-hidden />
                  <span>{col.label}</span>
                  <span className="count">{rows.length}</span>
                </div>
                {rows.map((item) => (
                  <ReviewCard key={item.id} item={item} onOpen={onOpen} />
                ))}
                {rows.length === 0 && <div className="column-empty">Nothing here</div>}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
