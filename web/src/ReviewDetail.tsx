import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { Check, CheckStatus, Detail, Priority, Vote, VoteDecision } from './types'
import {
  Avatar,
  Badge,
  ChecksSummary,
  Empty,
  KindIcon,
  LabelPills,
  PriorityBadge,
  RiskBadge,
  Spinner,
  StateBadge,
  StateIcon,
  VotesSummary,
  fmtDate,
  kindLabel,
  timeAgo,
} from './components'
import {
  CheckCircleIcon,
  MessageIcon,
  PlusIcon,
  XCircleIcon,
  XIcon,
} from './icons'
import Activity from './Activity'
import Evidence from './Evidence'

const priorities: Priority[] = ['low', 'medium', 'high', 'urgent']
const checkStatuses: CheckStatus[] = ['pending', 'passing', 'failing', 'neutral']

function decisionLabel(item: Detail['item']): string {
  if (item.decision === 'request_changes') return 'Changes requested'
  if (item.decision === 'approve') return 'Approved'
  if (item.decision === 'reject') return 'Rejected'
  if (item.state === 'merged') return 'Merged'
  if (item.state === 'approved') return 'Approved'
  if (item.state === 'rejected') return 'Rejected'
  return item.state
}

function VoteRow({ vote }: { vote: Vote }) {
  const tone =
    vote.decision === 'approve' ? 'ok' : vote.decision === 'reject' ? 'bad' : 'warn'
  const label =
    vote.decision === 'request_changes' ? 'changes requested' : vote.decision
  return (
    <div className="vote-row">
      <Avatar name={vote.principal} />
      <div className="vote-body">
        <div className="vote-head">
          <strong>{vote.principal}</strong>
          <Badge tone={tone}>{label}</Badge>
          <span title={fmtDate(vote.createdAt)}>{timeAgo(vote.createdAt)}</span>
        </div>
        {vote.comment && <p className="vote-comment">{vote.comment}</p>}
      </div>
    </div>
  )
}

export default function ReviewDetail({
  ref_,
  refresh = 0,
  onChanged,
  onError,
}: {
  ref_: string
  refresh?: number
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [detail, setDetail] = useState<Detail | null>(null)
  const [decisionComment, setDecisionComment] = useState('')
  const [showAddCheck, setShowAddCheck] = useState(false)
  const [checkName, setCheckName] = useState('')
  const [checkStatus, setCheckStatus] = useState<CheckStatus>('passing')
  const [checkDetail, setCheckDetail] = useState('')
  const [labelInput, setLabelInput] = useState('')
  const [assigneeDraft, setAssigneeDraft] = useState('')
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
  }, [load, refresh])

  useEffect(() => {
    if (detail) setAssigneeDraft(detail.item.assignee || '')
  }, [detail])

  if (!detail) return <Spinner />
  const { item } = detail
  const votes = item.votes || []
  const checks = item.checks || []

  const patch = async (p: Record<string, unknown>) => {
    setBusy(true)
    try {
      await api.reviews.update(ref_, p)
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const decide = async (decision: VoteDecision) => {
    if (busy) return
    setBusy(true)
    try {
      await api.reviews.decide(ref_, decision, decisionComment.trim())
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
    if (!checkName.trim() || busy) return
    setBusy(true)
    try {
      await api.reviews.addCheck(ref_, {
        name: checkName.trim(),
        status: checkStatus,
        detail: checkDetail.trim(),
      })
      setCheckName('')
      setCheckDetail('')
      setShowAddCheck(false)
      await load()
      onChanged()
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const addLabel = async () => {
    const value = labelInput.trim()
    if (!value) return
    setLabelInput('')
    if (item.labels.includes(value)) return
    await patch({ labels: [...item.labels, value] })
  }

  const removeLabel = async (label: string) => {
    await patch({ labels: item.labels.filter((l) => l !== label) })
  }

  const failing = checks.filter((c: Check) => c.status === 'failing').length

  return (
    <article className="detail">
      <header className="detail-head">
        <div className="detail-topline">
          <KindIcon item={item} size={14} />
          <span>{kindLabel(item)} review</span>
          <span className="dot-sep" />
          <span className="detail-ref">{item.ref}</span>
          <span className="dot-sep" />
          <span>opened by {item.createdBy}</span>
        </div>
        <h1>{item.title}</h1>
        <div className="row wrap">
          <StateBadge state={item.state} />
          <PriorityBadge priority={item.priority} />
          <RiskBadge risk={item.risk} />
          <LabelPills labels={item.labels} max={12} />
        </div>
        {item.subjectRef && (
          <div className="subject-banner">
            <span className="subject-label">Subject</span>
            <code>{item.subjectRef}</code>
          </div>
        )}
      </header>

      <div className="detail-grid">
        <div className="detail-main">
          <section className={`panel decision-panel ${item.state === 'open' ? '' : 'decision-resolved'}`}>
            <div className="panel-head">
              <h2>Decision</h2>
              {item.state === 'open' ? (
                <span className="panel-hint">
                  {failing > 0
                    ? `${failing} check${failing === 1 ? '' : 's'} failing`
                    : 'Review the evidence, then record a decision.'}
                </span>
              ) : (
                <StateBadge state={item.state} />
              )}
            </div>

            {item.state === 'open' ? (
              <>
                {item.decision === 'request_changes' && item.decidedBy && (
                  <div className="decision-notice">
                    <MessageIcon size={14} />
                    <span>
                      Changes requested by <strong>{item.decidedBy}</strong>
                      {item.decidedAt ? ` · ${timeAgo(item.decidedAt)}` : ''}
                    </span>
                  </div>
                )}
                <textarea
                  value={decisionComment}
                  onChange={(e) => setDecisionComment(e.target.value)}
                  rows={3}
                  placeholder="Add a rationale… include blast radius, evidence, or conditions."
                  aria-label="Decision rationale"
                />
                <div className="decision-actions">
                  <button
                    className="btn btn-approve"
                    disabled={busy}
                    onClick={() => void decide('approve')}
                    type="button"
                  >
                    <CheckCircleIcon size={15} /> Approve
                  </button>
                  <button
                    className="btn btn-request"
                    disabled={busy}
                    onClick={() => void decide('request_changes')}
                    type="button"
                  >
                    <MessageIcon size={15} /> Request changes
                  </button>
                  <button
                    className="btn btn-reject"
                    disabled={busy}
                    onClick={() => void decide('reject')}
                    type="button"
                  >
                    <XCircleIcon size={15} /> Reject
                  </button>
                </div>
              </>
            ) : (
              <div className="decision-outcome">
                <span className="outcome-mark">
                  <StateIcon state={item.state} size={20} />
                </span>
                <div>
                  <strong>{decisionLabel(item)}</strong>
                  <span className="muted small">
                    {item.decidedBy ? `by ${item.decidedBy}` : ''}
                    {item.decidedAt ? ` · ${fmtDate(item.decidedAt)}` : ''}
                  </span>
                </div>
              </div>
            )}
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Checks</h2>
              {checks.length > 0 && <span className="panel-count">{checks.length}</span>}
              <span className="spacer" />
              <button
                className="btn btn-secondary btn-sm"
                onClick={() => setShowAddCheck((v) => !v)}
                type="button"
              >
                <PlusIcon size={13} /> Add check
              </button>
            </div>

            {checks.length === 0 ? (
              <Empty
                title="No checks attached"
                hint="Attach a pipeline, plan, or SLO check to gate this decision."
              />
            ) : (
              <div className="check-list">
                {checks.map((c) => (
                  <div className="check-row" key={c.name}>
                    <span className={`status-pill status-${c.status}`}>
                      <span className="status-dot" aria-hidden />
                      {c.status}
                    </span>
                    <span className="check-name">{c.name}</span>
                    {c.detail && <span className="check-detail">{c.detail}</span>}
                    <span className="check-time" title={fmtDate(c.updatedAt)}>
                      {timeAgo(c.updatedAt)}
                    </span>
                  </div>
                ))}
              </div>
            )}

            {showAddCheck && (
              <form
                className="inline-form"
                onSubmit={(e) => {
                  e.preventDefault()
                  void addCheck()
                }}
              >
                <div className="field-grid">
                  <label>
                    Name
                    <input
                      value={checkName}
                      onChange={(e) => setCheckName(e.target.value)}
                      placeholder="guardian/plan"
                      autoFocus
                    />
                  </label>
                  <label>
                    Status
                    <select
                      value={checkStatus}
                      onChange={(e) => setCheckStatus(e.target.value as CheckStatus)}
                    >
                      {checkStatuses.map((s) => (
                        <option key={s} value={s}>
                          {s}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>
                <label>
                  Detail
                  <input
                    value={checkDetail}
                    onChange={(e) => setCheckDetail(e.target.value)}
                    placeholder="optional"
                  />
                </label>
                <div className="form-actions">
                  <button
                    className="btn btn-primary btn-sm"
                    disabled={busy || !checkName.trim()}
                    type="submit"
                  >
                    {busy ? 'Saving…' : 'Save check'}
                  </button>
                  <button
                    className="btn btn-ghost btn-sm"
                    onClick={() => setShowAddCheck(false)}
                    type="button"
                  >
                    Cancel
                  </button>
                </div>
              </form>
            )}
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Context</h2>
            </div>
            {item.body ? (
              <p className="markdown">{item.body}</p>
            ) : (
              <p className="muted">No description yet.</p>
            )}
          </section>

          <Evidence
            itemKind="reviews"
            ref_={ref_}
            links={detail.links}
            onReload={load}
            onChanged={onChanged}
            onError={onError}
          />

          <Activity
            itemKind="reviews"
            ref_={ref_}
            detail={detail}
            onReload={load}
            onChanged={onChanged}
            onError={onError}
          />
        </div>

        <aside className="detail-side">
          <section className="panel">
            <div className="panel-head">
              <h2>Readiness</h2>
            </div>
            <div className="readiness-list">
              <div className="readiness-row">
                <span>Status</span>
                <StateBadge state={item.state} />
              </div>
              <div className="readiness-row">
                <span>Checks</span>
                <ChecksSummary checks={checks} />
              </div>
              <div className="readiness-row">
                <span>Votes</span>
                <VotesSummary votes={votes} />
              </div>
              <div className="readiness-row">
                <span>Risk</span>
                {item.risk ? <RiskBadge risk={item.risk} /> : <span className="faint">Not set</span>}
              </div>
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Properties</h2>
            </div>
            <div className="prop-list">
              <div className="prop-row">
                <span className="prop-label">Priority</span>
                <select
                  value={item.priority}
                  disabled={busy}
                  onChange={(e) => void patch({ priority: e.target.value })}
                  aria-label="Priority"
                >
                  {priorities.map((p) => (
                    <option key={p} value={p}>
                      {p}
                    </option>
                  ))}
                </select>
              </div>
              <div className="prop-row">
                <span className="prop-label">Assignee</span>
                <input
                  value={assigneeDraft}
                  disabled={busy}
                  placeholder="Unassigned"
                  aria-label="Assignee"
                  list="kestrel-assignees"
                  onChange={(e) => setAssigneeDraft(e.target.value)}
                  onBlur={() => {
                    if (assigneeDraft.trim() !== (item.assignee || '')) {
                      void patch({ assignee: assigneeDraft.trim() })
                    }
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') e.currentTarget.blur()
                  }}
                />
              </div>
              <div className="prop-row prop-row-top">
                <span className="prop-label">Labels</span>
                <div className="labels-editor">
                  {item.labels.map((label) => (
                    <span className="label-pill editable" key={label}>
                      {label}
                      <button
                        type="button"
                        aria-label={`Remove label ${label}`}
                        disabled={busy}
                        onClick={() => void removeLabel(label)}
                      >
                        <XIcon size={10} />
                      </button>
                    </span>
                  ))}
                  <input
                    className="label-add"
                    value={labelInput}
                    disabled={busy}
                    placeholder="Add label"
                    aria-label="Add label"
                    onChange={(e) => setLabelInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        void addLabel()
                      }
                    }}
                    onBlur={() => {
                      if (labelInput.trim()) void addLabel()
                    }}
                  />
                </div>
              </div>
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Votes</h2>
              {votes.length > 0 && <span className="panel-count">{votes.length}</span>}
            </div>
            {votes.length === 0 ? (
              <Empty title="No votes yet" hint="Be the first to weigh in." />
            ) : (
              <div className="vote-list">
                {votes.map((v) => (
                  <VoteRow key={`${v.principal}-${v.createdAt}`} vote={v} />
                ))}
              </div>
            )}
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2>Details</h2>
            </div>
            <div className="meta-list">
              <div className="meta-row">
                <span className="meta-label">Opened by</span>
                <span className="meta-value meta-user">
                  <Avatar name={item.createdBy} />
                  {item.createdBy}
                </span>
              </div>
              <div className="meta-row">
                <span className="meta-label">Created</span>
                <span className="meta-value">{fmtDate(item.createdAt)}</span>
              </div>
              <div className="meta-row">
                <span className="meta-label">Updated</span>
                <span className="meta-value">{fmtDate(item.updatedAt)}</span>
              </div>
              <div className="meta-row">
                <span className="meta-label">Reference</span>
                <span className="meta-value">
                  <code>{item.ref}</code>
                </span>
              </div>
              <div className="meta-row">
                <span className="meta-label">Project</span>
                <span className="meta-value">{item.projectKey}</span>
              </div>
            </div>
          </section>
        </aside>
      </div>
    </article>
  )
}
