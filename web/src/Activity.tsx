import { useMemo, useState } from 'react'
import { api } from './api'
import type { Comment, Detail, Event } from './types'
import { Avatar, Empty, eventLabel, fmtDate, timeAgo } from './components'

type Entry =
  | { kind: 'comment'; at: string; comment: Comment }
  | { kind: 'event'; at: string; event: Event }

export default function Activity({
  itemKind,
  ref_,
  detail,
  onReload,
  onChanged,
  onError,
}: {
  itemKind: 'issues' | 'reviews'
  ref_: string
  detail: Detail
  onReload: () => Promise<void>
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [comment, setComment] = useState('')
  const [busy, setBusy] = useState(false)

  const entries = useMemo<Entry[]>(() => {
    const comments: Entry[] = detail.comments.map((c) => ({ kind: 'comment', at: c.createdAt, comment: c }))
    const events: Entry[] = detail.events
      .filter((e) => e.type !== 'comment.created')
      .map((e) => ({ kind: 'event', at: e.createdAt, event: e }))
    return [...comments, ...events].sort(
      (a, b) => new Date(a.at).getTime() - new Date(b.at).getTime(),
    )
  }, [detail.comments, detail.events])

  const submit = async () => {
    if (!comment.trim() || busy) return
    setBusy(true)
    try {
      await api.items.comment(itemKind, ref_, comment.trim())
      setComment('')
      await onReload()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="panel">
      <div className="panel-head">
        <h2>Activity</h2>
        <span className="panel-count">{detail.comments.length} comments</span>
      </div>

      {entries.length === 0 ? (
        <Empty title="No activity yet" hint="Add a comment or attach evidence to get started." />
      ) : (
        <div className="activity">
          {entries.map((entry) =>
            entry.kind === 'comment' ? (
              <div className="activity-item" key={`comment-${entry.comment.id}`}>
                <Avatar name={entry.comment.author} size="md" />
                <div className="activity-body">
                  <div className="activity-head">
                    <strong>{entry.comment.author}</strong>
                    <span title={fmtDate(entry.comment.createdAt)}>{timeAgo(entry.comment.createdAt)}</span>
                    {entry.comment.anchor && <code>{entry.comment.anchor}</code>}
                  </div>
                  <p className="comment-body">{entry.comment.body}</p>
                </div>
              </div>
            ) : (
              <div className="activity-event" key={`event-${entry.event.id}`}>
                <span className="event-dot" aria-hidden />
                <span className="activity-event-text">
                  <strong>{entry.event.actor}</strong> {eventLabel(entry.event)}
                </span>
                <span className="activity-event-time" title={fmtDate(entry.event.createdAt)}>
                  {timeAgo(entry.event.createdAt)}
                </span>
              </div>
            ),
          )}
        </div>
      )}

      <div className="composer">
        <textarea
          value={comment}
          onChange={(e) => setComment(e.target.value)}
          rows={3}
          placeholder="Write a comment…"
          aria-label="Comment"
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
              e.preventDefault()
              void submit()
            }
          }}
        />
        <div className="composer-foot">
          <span className="faint small">⌘↵ to send</span>
          <button
            className="btn btn-primary btn-sm"
            disabled={busy || !comment.trim()}
            onClick={() => void submit()}
            type="button"
          >
            {busy ? 'Posting…' : 'Comment'}
          </button>
        </div>
      </div>
    </section>
  )
}
