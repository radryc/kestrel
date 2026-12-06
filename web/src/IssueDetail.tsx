import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { Detail, LinkKind } from './types'
import {
  Badge,
  Empty,
  LinkCard,
  PriorityBadge,
  Spinner,
  StateBadge,
  fmtDate,
  timeAgo,
} from './components'

const linkKinds: LinkKind[] = [
  'trace',
  'deploy',
  'guardian',
  'monofs',
  'incident',
  'repo',
  'doc',
  'url',
]

export default function IssueDetail({
  ref_,
  onChanged,
  onError,
}: {
  ref_: string
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [detail, setDetail] = useState<Detail | null>(null)
  const [comment, setComment] = useState('')
  const [linkKind, setLinkKind] = useState<LinkKind>('trace')
  const [linkRef, setLinkRef] = useState('')
  const [linkLabel, setLinkLabel] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setDetail(await api.items.detail('issues', ref_))
    } catch (e) {
      onError((e as Error).message)
    }
  }, [ref_, onError])

  useEffect(() => {
    void load()
  }, [load])

  if (!detail) return <Spinner />
  const { item } = detail

  const addComment = async () => {
    if (!comment.trim()) return
    setBusy(true)
    try {
      await api.items.comment('issues', ref_, comment)
      setComment('')
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const addLink = async () => {
    if (!linkRef.trim()) return
    setBusy(true)
    try {
      await api.items.link('issues', ref_, { kind: linkKind, ref: linkRef, label: linkLabel })
      setLinkRef('')
      setLinkLabel('')
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const toggleState = async () => {
    setBusy(true)
    try {
      await api.issues.update(ref_, { state: item.state === 'open' ? 'closed' : 'open' })
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <article className="detail">
      <header className="detail-head">
        <div className="detail-ref">{item.ref}</div>
        <h1>{item.title}</h1>
        <div className="row wrap">
          <StateBadge state={item.state} />
          <PriorityBadge priority={item.priority} />
          {item.assignee && <Badge tone="info">owner {item.assignee}</Badge>}
          {item.labels.map((label) => (
            <Badge key={label} tone="neutral">
              {label}
            </Badge>
          ))}
        </div>
        <div className="muted small">
          opened by {item.createdBy} · {fmtDate(item.createdAt)}
        </div>
        <div className="row">
          <button className="ghost" disabled={busy} onClick={() => void toggleState()}>
            {item.state === 'open' ? 'Close issue' : 'Reopen issue'}
          </button>
        </div>
      </header>

      <section className="panel">
        <h2>Description</h2>
        {item.body ? <p className="markdown">{item.body}</p> : <p className="muted">No description.</p>}
      </section>

      <section className="panel">
        <h2>Links</h2>
        {detail.links.length === 0 ? (
          <Empty title="No links" hint="Attach a trace, deploy, repo path, or URL." />
        ) : (
          <div className="stack">
            {detail.links.map((l) => (
              <LinkCard key={l.id} link={l} />
            ))}
          </div>
        )}
        <div className="form inline">
          <div className="row">
            <label>
              Kind
              <select value={linkKind} onChange={(e) => setLinkKind(e.target.value as LinkKind)}>
                {linkKinds.map((k) => (
                  <option key={k} value={k}>
                    {k}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Reference
              <input
                value={linkRef}
                onChange={(e) => setLinkRef(e.target.value)}
                placeholder="trace://… / deploy://…"
              />
            </label>
            <label>
              Label
              <input value={linkLabel} onChange={(e) => setLinkLabel(e.target.value)} placeholder="optional" />
            </label>
          </div>
          <button className="primary" disabled={busy || !linkRef.trim()} onClick={() => void addLink()}>
            Attach link
          </button>
        </div>
      </section>

      <section className="panel">
        <h2>Thread</h2>
        {detail.comments.length === 0 ? (
          <Empty title="No comments" hint="Start the discussion." />
        ) : (
          <div className="stack">
            {detail.comments.map((c) => (
              <div className="comment" key={c.id}>
                <div className="comment-head">
                  <strong>{c.author}</strong>
                  <span className="muted">{timeAgo(c.createdAt)}</span>
                  {c.anchor && <code>{c.anchor}</code>}
                </div>
                <p className="markdown">{c.body}</p>
              </div>
            ))}
          </div>
        )}
        <div className="form inline">
          <label>
            Reply
            <textarea
              value={comment}
              onChange={(e) => setComment(e.target.value)}
              rows={3}
              placeholder="Add context, evidence, or a decision…"
            />
          </label>
          <button className="primary" disabled={busy || !comment.trim()} onClick={() => void addComment()}>
            Comment
          </button>
        </div>
      </section>

      <section className="panel">
        <h2>Timeline</h2>
        <div className="timeline">
          {detail.events.map((e) => (
            <div className="timeline-row" key={e.id}>
              <span className="dot" />
              <span className="timeline-type">{e.type}</span>
              <span className="muted">by {e.actor}</span>
              <span className="timeline-time">{timeAgo(e.createdAt)}</span>
            </div>
          ))}
        </div>
      </section>
    </article>
  )
}
