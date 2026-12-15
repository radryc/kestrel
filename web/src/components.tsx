import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import type { Check, Event, IssueType, Link, LinkKind, Priority, State, WorkItem } from './types'
import type { Vote } from './types'
import {
  AlertTriangleIcon,
  CheckCircleIcon,
  CircleDotIcon,
  ClockIcon,
  CircleIcon,
  CopyIcon,
  FileTextIcon,
  GitMergeIcon,
  LinkIcon,
  MessageIcon,
  ReviewIcon,
  RocketIcon,
  ServerIcon,
  ShieldIcon,
  UserIcon,
  XCircleIcon,
  XIcon,
} from './icons'

export function Badge({
  tone = 'neutral',
  children,
  title,
}: {
  tone?: 'neutral' | 'ok' | 'warn' | 'bad' | 'info' | 'ai'
  children: ReactNode
  title?: string
}) {
  return (
    <span className={`badge badge-${tone}`} title={title}>
      {children}
    </span>
  )
}

const stateTone: Record<State, 'neutral' | 'ok' | 'warn' | 'bad' | 'info' | 'ai'> = {
  open: 'info',
  in_progress: 'info',
  in_review: 'ai',
  blocked: 'warn',
  closed: 'neutral',
  wont_fix: 'warn',
  duplicate: 'neutral',
  approved: 'ok',
  rejected: 'bad',
  merged: 'ai',
}

export function stateLabel(state: State): string {
  switch (state) {
    case 'in_progress': return 'In progress'
    case 'in_review': return 'In review'
    case 'wont_fix': return "Won't fix"
    case 'closed': return 'Closed'
    case 'duplicate': return 'Duplicate'
    case 'blocked': return 'Blocked'
    case 'approved': return 'Approved'
    case 'rejected': return 'Rejected'
    case 'merged': return 'Merged'
    default: return 'Open'
  }
}

export function isIssueDone(state: State): boolean {
  return state === 'closed' || state === 'wont_fix' || state === 'duplicate'
}

export function StateBadge({ state }: { state: State }) {
  return <Badge tone={stateTone[state]}>{stateLabel(state)}</Badge>
}

export function StateIcon({ state, size = 16 }: { state: State; size?: number }) {
  const label = stateLabel(state)
  if (state === 'approved') return <CheckCircleIcon size={size} className="state-icon state-approved" title={label} />
  if (state === 'rejected') return <XCircleIcon size={size} className="state-icon state-rejected" title={label} />
  if (state === 'merged') return <GitMergeIcon size={size} className="state-icon state-merged" title={label} />
  if (state === 'closed') return <CheckCircleIcon size={size} className="state-icon state-closed" title={label} />
  if (state === 'wont_fix') return <XCircleIcon size={size} className="state-icon state-wont_fix" title={label} />
  if (state === 'duplicate') return <CopyIcon size={size} className="state-icon state-duplicate" title={label} />
  if (state === 'blocked') return <AlertTriangleIcon size={size} className="state-icon state-blocked" title={label} />
  if (state === 'in_progress') return <ClockIcon size={size} className="state-icon state-in_progress" title={label} />
  if (state === 'in_review') return <ReviewIcon size={size} className="state-icon state-in_review" title={label} />
  return <CircleDotIcon size={size} className="state-icon state-open" title={label} />
}

export const issueTypes: IssueType[] = ['bug', 'feature', 'task', 'chore']

const issueTypeMeta: Record<IssueType, { label: string; tone: 'neutral' | 'ok' | 'warn' | 'bad' | 'info' | 'ai' }> = {
  bug: { label: 'Bug', tone: 'bad' },
  feature: { label: 'Feature', tone: 'ai' },
  task: { label: 'Task', tone: 'info' },
  chore: { label: 'Chore', tone: 'neutral' },
}

export function issueTypeLabel(type?: IssueType | string): string {
  const key = (type || 'task') as IssueType
  return issueTypeMeta[key]?.label || 'Task'
}

export function IssueTypeBadge({ type }: { type?: IssueType | string }) {
  const key = ((type || 'task') as IssueType) in issueTypeMeta ? ((type || 'task') as IssueType) : 'task'
  const meta = issueTypeMeta[key]
  return <Badge tone={meta.tone}>{meta.label}</Badge>
}

export function IssueTypeIcon({ type, size = 14 }: { type?: IssueType | string; size?: number }) {
  const key = ((type || 'task') as IssueType) in issueTypeMeta ? ((type || 'task') as IssueType) : 'task'
  const meta = issueTypeMeta[key]
  return (
    <span className={`type-icon type-${key}`} title={`${meta.label} issue`} aria-label={`${meta.label} issue`}>
      {key === 'bug' && <AlertTriangleIcon size={size} />}
      {key === 'feature' && <RocketIcon size={size} />}
      {key === 'task' && <CheckCircleIcon size={size} />}
      {key === 'chore' && <FileTextIcon size={size} />}
    </span>
  )
}

const priorityTone: Record<Priority, 'neutral' | 'ok' | 'warn' | 'bad' | 'info'> = {
  low: 'neutral',
  medium: 'info',
  high: 'warn',
  urgent: 'bad',
}

export function PriorityBadge({ priority }: { priority: Priority }) {
  return <Badge tone={priorityTone[priority]}>{priority}</Badge>
}

const priorityLevel: Record<Priority, number> = { low: 1, medium: 2, high: 3, urgent: 4 }

export function PriorityIcon({ priority }: { priority: Priority }) {
  const level = priorityLevel[priority] ?? 2
  return (
    <span className={`prio prio-${priority}`} title={`${priority} priority`} aria-label={`${priority} priority`}>
      {[1, 2, 3, 4].map((n) => (
        <i key={n} className={n <= level ? 'active' : ''} />
      ))}
    </span>
  )
}

export function kindLabel(item: WorkItem): string {
  if (item.kind === 'issue') return 'Issue'
  const k = item.reviewKind || 'review'
  return k.charAt(0).toUpperCase() + k.slice(1)
}

export function KindIcon({ item, size = 15 }: { item: WorkItem; size?: number }) {
  if (item.kind === 'issue') {
    return <CircleDotIcon size={size} className="kind-icon kind-issue" title="Issue" />
  }
  const rk = item.reviewKind || 'code'
  return (
    <span className={`kind-icon kind-${rk}`} title={`${kindLabel(item)} review`}>
      {rk === 'code' && <ReviewIcon size={size} />}
      {rk === 'deploy' && <RocketIcon size={size} />}
      {rk === 'incident' && <AlertTriangleIcon size={size} />}
      {rk === 'design' && <FileTextIcon size={size} />}
      {rk !== 'code' && rk !== 'deploy' && rk !== 'incident' && rk !== 'design' && (
        <ReviewIcon size={size} />
      )}
    </span>
  )
}

export function KindBadge({ item }: { item: WorkItem }) {
  if (item.kind === 'issue') return <Badge tone="neutral">issue</Badge>
  return (
    <Badge tone="ai">
      {item.reviewKind || 'review'}
    </Badge>
  )
}

export function RiskBadge({ risk }: { risk?: string }) {
  if (!risk) return null
  const tone = risk === 'high' ? 'bad' : risk === 'low' ? 'ok' : 'warn'
  return <Badge tone={tone}>{risk} risk</Badge>
}

const avatarColors = ['c0', 'c1', 'c2', 'c3', 'c4', 'c5']

export function Avatar({
  name,
  size = 'sm',
}: {
  name?: string
  size?: 'sm' | 'md' | 'lg'
}) {
  if (!name) {
    return (
      <span className={`avatar avatar-empty avatar-${size}`} aria-hidden>
        <UserIcon size={size === 'sm' ? 11 : 14} />
      </span>
    )
  }
  const base = name.includes('@') ? name.split('@')[0] : name
  const parts = base.split(/[\s._-]+/).filter(Boolean)
  const initials = (parts.length > 1 ? parts[0][0] + parts[1][0] : base.slice(0, 2)).toUpperCase()
  let hash = 0
  for (let i = 0; i < base.length; i++) hash = (hash * 31 + base.charCodeAt(i)) >>> 0
  const color = avatarColors[hash % avatarColors.length]
  return (
    <span className={`avatar avatar-${color} avatar-${size}`} title={name} aria-label={name}>
      {initials}
    </span>
  )
}

export function LabelPills({ labels, max = 2 }: { labels?: string[]; max?: number }) {
  if (!labels || labels.length === 0) return null
  const shown = labels.slice(0, max)
  const extra = labels.length - shown.length
  return (
    <span className="label-pills" title={labels.join(', ')}>
      {shown.map((label) => (
        <span className="label-pill" key={label}>
          {label}
        </span>
      ))}
      {extra > 0 && <span className="label-pill label-more">+{extra}</span>}
    </span>
  )
}

export function ChecksSummary({ checks }: { checks?: Check[] }) {
  if (!checks || checks.length === 0) {
    return <span className="checks checks-empty">No checks</span>
  }
  const failing = checks.filter((c) => c.status === 'failing').length
  const pending = checks.filter((c) => c.status === 'pending').length
  const passing = checks.filter((c) => c.status === 'passing').length
  const tone = failing > 0 ? 'bad' : pending > 0 ? 'warn' : 'ok'
  const label =
    failing > 0
      ? `${failing} failing`
      : pending > 0
        ? `${pending} pending`
        : `${passing} passing`
  const tip = checks.map((c) => `${c.name}: ${c.status}`).join('\n')
  return (
    <span className={`checks checks-${tone}`} title={tip}>
      <span className="check-dots" aria-hidden>
        {checks.slice(0, 6).map((c) => (
          <span key={c.name} className={`check-dot check-${c.status}`} />
        ))}
      </span>
      <span>{label}</span>
    </span>
  )
}

export function VotesSummary({ votes }: { votes?: Vote[] }) {
  if (!votes || votes.length === 0) {
    return <span className="checks checks-empty">No votes</span>
  }
  const approved = votes.filter((v) => v.decision === 'approve').length
  const rejected = votes.filter((v) => v.decision === 'reject').length
  const changes = votes.filter((v) => v.decision === 'request_changes').length
  const tone = rejected > 0 ? 'bad' : changes > 0 ? 'warn' : 'ok'
  const label =
    rejected > 0
      ? `${rejected} rejected`
      : changes > 0
        ? changes === 1
          ? '1 change requested'
          : `${changes} changes requested`
        : `${approved} approved`
  return (
    <span className={`checks checks-${tone}`} title={`${approved} approve · ${changes} request changes · ${rejected} reject`}>
      <CheckCircleIcon size={12} />
      <span>{label}</span>
    </span>
  )
}

const eventLabels: Record<string, string> = {
  'issue.created': 'created this issue',
  'issue.updated': 'updated the issue',
  'issue.auto_assigned': 'reassigned an on-call issue',
  'review.created': 'opened this review',
  'review.updated': 'updated the review',
  'review.decision': 'recorded a decision',
  'review.check': 'updated a check',
  'link.created': 'attached evidence',
  'comment.created': 'commented',
}

function payloadObject(e: Event): Record<string, unknown> {
  const p = e.payload
  if (p && typeof p === 'object' && !Array.isArray(p)) return p as Record<string, unknown>
  return {}
}

export function eventLabel(e: Event): string {
  const p = payloadObject(e)
  if (e.type === 'issue.updated' || e.type === 'review.updated') {
    const keys = Object.keys(p)
    if (keys.length > 0) return `updated ${keys.join(', ')}`
  }
  if (e.type === 'issue.auto_assigned' && typeof p.assignee === 'string') {
    const previous = typeof p.previous === 'string' && p.previous ? ` from ${p.previous}` : ''
    return `auto-assigned on-call issue${previous} to ${p.assignee}`
  }
  if (e.type === 'review.decision' && typeof p.decision === 'string') {
    const d = p.decision
    if (d === 'approve') return 'approved this review'
    if (d === 'reject') return 'rejected this review'
    if (d === 'request_changes') return 'requested changes'
  }
  if (e.type === 'link.created' && typeof p.kind === 'string') {
    return `attached ${p.kind} evidence`
  }
  if (e.type === 'review.check' && typeof p.name === 'string') {
    return `updated check ${p.name}`
  }
  return eventLabels[e.type] || e.type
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

export function Empty({
  title,
  hint,
  action,
}: {
  title: string
  hint?: string
  action?: ReactNode
}) {
  return (
    <div className="empty">
      <strong>{title}</strong>
      {hint && <span>{hint}</span>}
      {action && <div className="empty-action">{action}</div>}
    </div>
  )
}

export function Spinner() {
  return <div className="spinner" aria-label="loading" />
}

export function PageHeader({
  title,
  subtitle,
  actions,
}: {
  title: string
  subtitle?: string
  actions?: ReactNode
}) {
  return (
    <header className="page-head">
      <div>
        <h1>{title}</h1>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {actions && <div className="page-actions">{actions}</div>}
    </header>
  )
}

const linkMeta: Record<LinkKind, { label: string; icon: ReactNode }> = {
  monofs: { label: 'MonoFS', icon: <ServerIcon size={14} /> },
  guardian: { label: 'Guardian', icon: <ShieldIcon size={14} /> },
  deploy: { label: 'Deploy', icon: <RocketIcon size={14} /> },
  trace: { label: 'Trace', icon: <CircleDotIcon size={14} /> },
  incident: { label: 'Incident', icon: <AlertTriangleIcon size={14} /> },
  repo: { label: 'Repo', icon: <ReviewIcon size={14} /> },
  doc: { label: 'Doc', icon: <FileTextIcon size={14} /> },
  url: { label: 'URL', icon: <LinkIcon size={14} /> },
}

export function LinkCard({ link }: { link: Link }) {
  const [copied, setCopied] = useState(false)
  const meta = linkMeta[link.kind] || { label: link.kind, icon: <LinkIcon size={14} /> }
  const copy = () => {
    navigator.clipboard?.writeText(link.ref).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }
  return (
    <div className={`link-card link-${link.kind}`}>
      <span className="link-icon">{meta.icon}</span>
      <div className="link-body">
        <div className="link-topline">
          <span className="link-kind">{meta.label}</span>
          {link.label && <span className="link-label">{link.label}</span>}
        </div>
        <code className="link-ref" title={link.ref}>
          {link.ref}
        </code>
      </div>
      <button
        className="btn btn-ghost btn-icon link-copy"
        onClick={copy}
        title="Copy reference"
        aria-label="Copy reference"
        type="button"
      >
        {copied ? <CheckCircleIcon size={14} /> : <CopyIcon size={14} />}
      </button>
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
    <button className="row-item work-row" onClick={() => onOpen(item)} title={item.title}>
      <StateIcon state={item.state} />
      <span className="row-ref">{item.ref}</span>
      <span className="row-title">
        <IssueTypeIcon type={item.issueType} />
        <span className="row-title-text">{item.title}</span>
        <LabelPills labels={item.labels} />
      </span>
      <PriorityIcon priority={item.priority} />
      <span className="row-assignee">
        {item.assignee ? (
          <>
            <Avatar name={item.assignee} />
            <span>{item.assignee}</span>
          </>
        ) : (
          <span className="faint">Unassigned</span>
        )}
      </span>
      <span className="row-comments" title={`${item.commentCount} comments`}>
        {item.commentCount > 0 && (
          <>
            <MessageIcon size={12} />
            {item.commentCount}
          </>
        )}
      </span>
      <span className="row-time" title={fmtDate(item.updatedAt)}>
        {timeAgo(item.updatedAt)}
      </span>
    </button>
  )
}

export function ReviewRow({
  item,
  onOpen,
}: {
  item: WorkItem
  onOpen: (item: WorkItem) => void
}) {
  const failing = item.checks?.filter((c) => c.status === 'failing').length ?? 0
  return (
    <button className="row-item review-row" onClick={() => onOpen(item)} title={item.title}>
      <KindIcon item={item} />
      <span className="row-ref">{item.ref}</span>
      <span className="row-title">
        <span className="row-title-text">{item.title}</span>
        {item.subjectRef && <code className="row-inline-subject">{item.subjectRef}</code>}
      </span>
      <ChecksSummary checks={item.checks} />
      {item.risk ? (
        <RiskBadge risk={item.risk} />
      ) : failing > 0 ? (
        <Badge tone="bad">{failing} failing</Badge>
      ) : (
        <span className="faint small">No risk</span>
      )}
      <Avatar name={item.assignee || item.createdBy} />
      <span className="row-time" title={fmtDate(item.updatedAt)}>
        {timeAgo(item.updatedAt)}
      </span>
    </button>
  )
}

export function ReviewCard({
  item,
  onOpen,
}: {
  item: WorkItem
  onOpen: (item: WorkItem) => void
}) {
  return (
    <button className="review-card" onClick={() => onOpen(item)} title={item.title}>
      <div className="review-card-top">
        <KindIcon item={item} />
        <span className={`kind-text kind-${item.reviewKind || 'code'}`}>{kindLabel(item)}</span>
        <span className="card-ref">{item.ref}</span>
        <span className="spacer" />
        <RiskBadge risk={item.risk} />
      </div>
      <div className="review-title">{item.title}</div>
      {item.subjectRef && (
        <code className="subject" title={item.subjectRef}>
          {item.subjectRef}
        </code>
      )}
      <div className="review-card-meta">
        <ChecksSummary checks={item.checks} />
        <VotesSummary votes={item.votes} />
      </div>
      <div className="review-card-foot">
        <span className="card-owner">
          <Avatar name={item.assignee || item.createdBy} />
          {item.assignee || item.createdBy}
        </span>
        <span title={fmtDate(item.updatedAt)}>{timeAgo(item.updatedAt)}</span>
      </div>
    </button>
  )
}

export function Modal({
  title,
  onClose,
  children,
  width,
}: {
  title: string
  onClose: () => void
  children: ReactNode
  width?: number
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <div
      className="modal-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        style={width ? { maxWidth: width } : undefined}
      >
        <div className="modal-head">
          <h2>{title}</h2>
          <button className="btn btn-ghost btn-icon" onClick={onClose} aria-label="Close" type="button">
            <XIcon size={16} />
          </button>
        </div>
        {children}
      </div>
    </div>
  )
}
