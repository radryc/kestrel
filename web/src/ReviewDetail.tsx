import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { CheckStatus, Detail, LinkKind, VoteDecision } from './types'
import {
  Badge,
  Empty,
  KindBadge,
  LinkCard,
  PriorityBadge,
  Spinner,
  StateBadge,
  fmtDate,
  timeAgo,
} from './components'

const linkKinds: LinkKind[] = [
  'deploy',
  'guardian',
  'monofs',
  'trace',
  'incident',
  'repo',
  'doc',
  'url',
]

const checkTone: Record<CheckStatus, 'ok' | 'bad' | 'warn' | 'neutral'> = {
  passing: 'ok',
  failing: 'bad',
  pending: 'warn',
  neutral: 'neutral',
}

export default function ReviewDetail({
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
  const [decisionComment, setDecisionComment] = useState('')
  const [checkName, setCheckName] = useState('')
  const [checkStatus, setCheckStatus] = useState<CheckStatus>('passing')
  const [checkDetail, setCheckDetail] = useState('')
  const [linkKind, setLinkKind] = useState<LinkKind>('deploy')
  const [linkRef, setLinkRef] = useState('')
  const [linkLabel, setLinkLabel] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setDetail(await api.items.detail('reviews', ref_))
    } catch (e) {
      onError((e as Error).message)
    }
  }, [ref_, onError])

  useEffect(() => {
    void load()
  }, [load])

  if (!detail) return <Spinner />
  const { item } = detail
  const votes = item.votes || []
  const checks = item.checks || []

  const decide = async (decision: VoteDecision) => {
    setBusy(true)
    try {
      await api.reviews.decide(ref_, decision, decisionComment)
      setDecisionComment('')
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const addCheck = async () => {
    if (!checkName.trim()) return
    setBusy(true)
    try {
      await api.reviews.addCheck(ref_, {
        name: checkName,
        status: checkStatus,
        detail: checkDetail,
      })
      setCheckName('')
      setCheckDetail('')
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const addComment = async () => {
    if (!comment.trim()) return
    setBusy(true)
    try {
      await api.items.comment('reviews', ref_, comment)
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
      await api.items.link('reviews', ref_, { kind: linkKind, ref: linkRef, label: linkLabel })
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

  return (
    <article className="detail">
      <header className="detail-head">
        <div className="detail-ref">{item.ref}</div>
        <h1>{item.title}</h1>
        <div className="row wrap">
          <KindBadge item={item} />
          <StateBadge state={item.state} />
          <PriorityBadge priority={item.priority} />
          {item.risk && (
            <Badge tone={item.risk === 'high' ? 'bad' : item.risk === 'low' ? 'ok' : 'warn'}>
              {item.risk} risk
            </Badge>
          )}
          {item.assignee && <Badge tone="info">owner {item.assignee}</Badge>}
        </div>
        {item.subjectRef && (
          <div className="subject-line">
            <span className="muted">subject</span>
            <code className="subject">{item.subjectRef}</code>
          </div>
        )}
        <div className="muted small">
          opened by {item.createdBy} · {fmtDate(item.createdAt)}
        </div>
      </header>

      <div className="grid-2">
        <section className="panel">
          <h2>Decision</h2>
          {item.state === 'open' ? (
            <div className="form">
              <label>
                Rationale
                <textarea
                  value={decisionComment}
                  onChange={(e) => setDecisionComment(e.target.value)}
                  rows={3}
                  placeholder="Why? Include blast radius, evidence, or conditions."
                />
              </label>
              <div className="row">
                <button className="ok" disabled={busy} onClick={() => void decide('approve')}>
                  Approve
                </button>
                <button className="warn" disabled={busy} onClick={() => void decide('request_changes')}>
                  Request changes
                </button>
                <button className="danger" disabled={busy} onClick={() => void decide('reject')}>
                  Reject
                </button>
              </div>
            </div>
          ) : (
            <div className="decision">
              <Badge tone={item.state === 'rejected' ? 'bad' : 'ok'}>{item.state}</Badge>
              <span>
                by {item.decidedBy} · {item.decidedAt ? fmtDate(item.decidedAt) : ''}
              </span>
            </div>
          )}

          <h3>Votes</h3>
          {votes.length === 0 ? (
            <Empty title="No votes yet" />
          ) : (
            <div className="stack">
              {votes.map((v) => (
                <div className="vote" key={`${v.principal}-${v.createdAt}`}>
                  <strong>{v.principal}</strong>
                  <Badge
                    tone={
                      v.decision === 'approve'
                        ? 'ok'
                        : v.decision === 'reject'
                          ? 'bad'
                          : 'warn'
                    }
                  >
                    {v.decision}
                  </Badge>
                  {v.comment && <span className="muted">{v.comment}</span>}
                  <span className="timeline-time">{timeAgo(v.createdAt)}</span>
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="panel">
          <h2>Checks</h2>
          {checks.length === 0 ? (
            <Empty title="No checks" hint="Attach a pipeline, plan, or SLO check." />
          ) : (
            <div className="stack">
              {checks.map((c) => (
                <div className="check" key={c.name}>
                  <Badge tone={checkTone[c.status]}>{c.status}</Badge>
                  <strong>{c.name}</strong>
                  {c.detail && <span className="muted">{c.detail}</span>}
                </div>
              ))}
            </div>
          )}
          <div className="form inline">
            <div className="row">
              <label>
                Name
                <input
                  value={checkName}
                  onChange={(e) => setCheckName(e.target.value)}
                  placeholder="guardian/plan"
                />
              </label>
              <label>
                Status
                <select value={checkStatus} onChange={(e) => setCheckStatus(e.target.value as CheckStatus)}>
                  <option value="pending">pending</option>
                  <option value="passing">passing</option>
                  <option value="failing">failing</option>
                  <option value="neutral">neutral</option>
                </select>
              </label>
            </div>
            <label>
              Detail
              <input value={checkDetail} onChange={(e) => setCheckDetail(e.target.value)} placeholder="optional" />
            </label>
            <button className="primary" disabled={busy || !checkName.trim()} onClick={() => void addCheck()}>
              Upsert check
            </button>
          </div>
        </section>
      </div>

      <section className="panel">
        <h2>Context</h2>
        {item.body ? <p className="markdown">{item.body}</p> : <p className="muted">No description.</p>}
      </section>

      <section className="panel">
        <h2>Links</h2>
        {detail.links.length === 0 ? (
          <Empty title="No links" hint="Attach the change, deployment, trace, or incident." />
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
              <input value={linkRef} onChange={(e) => setLinkRef(e.target.value)} placeholder="deploy://prod/payments@rev-91" />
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
          <Empty title="No comments" hint="Ask a question or record evidence." />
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
