import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import type { Project, WorkItem } from './types'
import { kindLabel } from './components'
import {
  InboxIcon,
  ListIcon,
  PlusIcon,
  ReviewIcon,
  SearchIcon,
} from './icons'

type View = 'inbox' | 'issues' | 'reviews'

type Action = {
  id: string
  group: 'nav' | 'action' | 'project' | 'item'
  label: string
  hint?: string
  icon: ReactNode
  run: () => void
}

export default function CommandPalette({
  items,
  projects,
  currentProjectKey,
  onClose,
  onNavigate,
  onOpen,
  onNew,
  onSwitchProject,
}: {
  items: WorkItem[]
  projects: Project[]
  currentProjectKey: string
  onClose: () => void
  onNavigate: (view: View) => void
  onOpen: (item: WorkItem) => void
  onNew: (kind: 'issue' | 'review' | 'project') => void
  onSwitchProject: (key: string) => void
}) {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    inputRef.current?.focus()
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  const actions = useMemo<Action[]>(() => {
    const close = (fn: () => void) => () => {
      fn()
      onClose()
    }
    const base: Action[] = [
      {
        id: 'nav-inbox',
        group: 'nav',
        label: 'Go to Inbox',
        hint: 'What needs you',
        icon: <InboxIcon size={15} />,
        run: close(() => onNavigate('inbox')),
      },
      {
        id: 'nav-issues',
        group: 'nav',
        label: 'Go to Track',
        hint: 'Issues',
        icon: <ListIcon size={15} />,
        run: close(() => onNavigate('issues')),
      },
      {
        id: 'nav-reviews',
        group: 'nav',
        label: 'Go to Review board',
        hint: 'Decisions',
        icon: <ReviewIcon size={15} />,
        run: close(() => onNavigate('reviews')),
      },
      {
        id: 'new-issue',
        group: 'action',
        label: 'New issue',
        hint: 'Create an issue',
        icon: <PlusIcon size={15} />,
        run: close(() => onNew('issue')),
      },
      {
        id: 'new-review',
        group: 'action',
        label: 'New review',
        hint: 'Request a decision',
        icon: <PlusIcon size={15} />,
        run: close(() => onNew('review')),
      },
      {
        id: 'new-project',
        group: 'action',
        label: 'New project',
        hint: 'Create a workspace',
        icon: <PlusIcon size={15} />,
        run: close(() => onNew('project')),
      },
    ]
    for (const p of projects) {
      if (p.key === currentProjectKey) continue
      base.push({
        id: `project-${p.key}`,
        group: 'project',
        label: `Switch to ${p.name}`,
        hint: p.key,
        icon: <span className="palette-project-key">{p.key.slice(0, 2).toUpperCase()}</span>,
        run: close(() => onSwitchProject(p.key)),
      })
    }
    return base
  }, [currentProjectKey, onClose, onNavigate, onNew, onSwitchProject, projects])

  const itemActions = useMemo<Action[]>(() => {
    return items.map((item) => ({
      id: `item-${item.id}`,
      group: 'item' as const,
      label: item.title,
      hint: `${item.ref} · ${kindLabel(item)}`,
      icon:
        item.kind === 'review' ? (
          <ReviewIcon size={15} />
        ) : (
          <span className={`palette-state palette-state-${item.state}`}>{item.ref.split('-')[0]}</span>
        ),
      run: () => {
        onOpen(item)
        onClose()
      },
    }))
  }, [items, onClose, onOpen])

  const { groups, flat } = useMemo(() => {
    const q = query.trim().toLowerCase()
    const matches = (a: Action) =>
      !q ||
      a.label.toLowerCase().includes(q) ||
      (a.hint || '').toLowerCase().includes(q)

    const matchedItems = itemActions
      .filter(
        (a) =>
          !q ||
          a.label.toLowerCase().includes(q) ||
          (a.hint || '').toLowerCase().includes(q),
      )
      .slice(0, 10)

    const matchedStatic = actions.filter(matches)

    const out: { label: string; actions: Action[] }[] = []
    if (q) {
      if (matchedItems.length > 0) out.push({ label: 'Work items', actions: matchedItems })
      if (matchedStatic.length > 0) out.push({ label: 'Actions', actions: matchedStatic })
    } else {
      const nav = matchedStatic.filter((a) => a.group === 'nav')
      const create = matchedStatic.filter((a) => a.group === 'action')
      const projectActions = matchedStatic.filter((a) => a.group === 'project')
      if (nav.length > 0) out.push({ label: 'Go to', actions: nav })
      if (create.length > 0) out.push({ label: 'Create', actions: create })
      if (matchedItems.length > 0) out.push({ label: 'Recent work', actions: matchedItems.slice(0, 5) })
      if (projectActions.length > 0) out.push({ label: 'Projects', actions: projectActions })
    }
    return { groups: out, flat: out.flatMap((g) => g.actions) }
  }, [actions, itemActions, query])

  useEffect(() => {
    setIndex(0)
  }, [query])

  useEffect(() => {
    if (index >= flat.length) setIndex(Math.max(0, flat.length - 1))
  }, [flat.length, index])

  let flatIndex = -1

  return (
    <div
      className="modal-backdrop palette-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div className="palette" role="dialog" aria-modal="true" aria-label="Command palette">
        <div className="palette-input">
          <SearchIcon size={17} />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setIndex(0)
            }}
            placeholder="Search work items or jump to…"
            aria-label="Search"
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') {
                e.preventDefault()
                setIndex((i) => (flat.length ? (i + 1) % flat.length : 0))
              } else if (e.key === 'ArrowUp') {
                e.preventDefault()
                setIndex((i) => (flat.length ? (i - 1 + flat.length) % flat.length : 0))
              } else if (e.key === 'Enter') {
                e.preventDefault()
                flat[index]?.run()
              }
            }}
          />
          <span className="kbd">esc</span>
        </div>
        <div className="palette-list">
          {flat.length === 0 ? (
            <div className="palette-empty">No matches for “{query}”</div>
          ) : (
            groups.map((group) => (
              <div key={group.label} className="palette-group">
                <div className="palette-group-label">{group.label}</div>
                {group.actions.map((action) => {
                  flatIndex += 1
                  const active = flatIndex === index
                  const thisIndex = flatIndex
                  return (
                    <button
                      key={action.id}
                      className={`palette-item ${active ? 'active' : ''}`}
                      onMouseEnter={() => setIndex(thisIndex)}
                      onClick={() => action.run()}
                      type="button"
                    >
                      <span className="palette-item-icon">{action.icon}</span>
                      <span className="palette-item-label">{action.label}</span>
                      {action.hint && <span className="palette-item-meta">{action.hint}</span>}
                    </button>
                  )
                })}
              </div>
            ))
          )}
        </div>
        <div className="palette-foot">
          <span>
            <span className="kbd">↑</span> <span className="kbd">↓</span> navigate
          </span>
          <span>
            <span className="kbd">↵</span> open
          </span>
          <span>
            <span className="kbd">esc</span> close
          </span>
        </div>
      </div>
    </div>
  )
}
