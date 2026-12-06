import type { ReactNode } from 'react'
import type { Link, Priority, State, WorkItem } from './types'

export function Badge({
  tone = 'neutral',
  children,
}: {
  tone?: 'neutral' | 'ok' | 'warn' | 'bad' | 'info' | 'ai'
  children: ReactNode
}) {
  return <span className={`badge badge-${tone}`}>{children}</span>
}

export function StateBadge({ state }: { state: State }) {
  const tone =
    state === 'open'
      ? 'info'
      : state === 'approved' || state === 'merged'
        ? 'ok'
        : state === 'rejected'
          ? 'bad'
          : 'neutral'
  return <Badge tone={tone}>{state}</Badge>
}

export function PriorityBadge({ priority }: { priority: Priority }) {
  const tone =
    priority === 'urgent'
      ? 'bad'
      : priority === 'high'
        ? 'warn'
        : priority === 'low'
          ? 'neutral'
          : 'info'
  return <Badge tone={tone}>{priority}</Badge>
}

export function KindBadge({ item }: { item: WorkItem }) {
  if (item.kind === 'issue') return <Badge tone="neutral">issue</Badge>
  return <Badge tone="ai">{item.reviewKind || 'review'}</Badge>
}

export function timeAgo(iso: string): string {
  const then = new Date(iso).getTime()
  if (!Number.isFinite(then)) return ''
  const diff = Math.max(0, Date.now() - then)
  const mins = Math.floor(diff / 60000)
  if (mins < 1) return 'just now'
  if (mins < 60) return `${mins}m ago`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours}h ago`
  const days = Math.floor(hours / 24)
  if (days < 30) return `${days}d ago`
  return new Date(iso).toLocaleDateString()
}

export function fmtDate(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleString()
}

export function Empty({ title, hint }: { title: string; hint?: string }) {
  return (
    <div className="empty">
      <strong>{title}</strong>
      {hint && <span>{hint}</span>}
    </div>
  )
}

export function Spinner() {
  return <div className="spinner" aria-label="loading" />
}

const linkTone: Record<string, string> = {
  monofs: 'link-monofs',
  guardian: 'link-guardian',
  deploy: 'link-deploy',
  trace: 'link-trace',
  incident: 'link-incident',
  repo: 'link-repo',
  doc: 'link-doc',
  url: 'link-url',
}

export function LinkCard({ link }: { link: Link }) {
  return (
    <div className={`link-card ${linkTone[link.kind] || ''}`}>
      <span className="link-kind">{link.kind}</span>
      <span className="link-label">{link.label || link.ref}</span>
      <code className="link-ref">{link.ref}</code>
    </div>
  )
}

export function WorkRow({
  item,
  onOpen,
}: {
  item: WorkItem
  onOpen: (item: WorkItem) => void
}) {
  return (
    <button className="work-row" onClick={() => onOpen(item)}>
      <span className="work-ref">{item.ref}</span>
      <span className="work-title">{item.title}</span>
      <span className="work-meta">
        <KindBadge item={item} />
        <StateBadge state={item.state} />
        <PriorityBadge priority={item.priority} />
      </span>
      <span className="work-time">{timeAgo(item.updatedAt)}</span>
    </button>
  )
}
