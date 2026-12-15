import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { Detail, IssueType, Priority, State } from './types'
import {
  Avatar,
  IssueTypeBadge,
  KindIcon,
  LabelPills,
  PriorityBadge,
  Spinner,
  StateBadge,
  fmtDate,
  issueTypeLabel,
  issueTypes,
  kindLabel,
  stateLabel,
} from './components'
import { XIcon } from './icons'
import Activity from './Activity'
import Evidence from './Evidence'

const priorities: Priority[] = ['low', 'medium', 'high', 'urgent']
const issueStates: State[] = ['open', 'in_progress', 'in_review', 'blocked', 'closed', 'wont_fix', 'duplicate']

export default function IssueDetail({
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
  const [busy, setBusy] = useState(false)
  const [labelInput, setLabelInput] = useState('')
  const [assigneeDraft, setAssigneeDraft] = useState('')

  const load = useCallback(async () => {
    try {
      setDetail(await api.items.detail('issues', ref_))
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

  const patch = async (p: Record<string, unknown>) => {
    setBusy(true)
    try {
      await api.issues.update(ref_, p)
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

  return (
    <article className="detail">
      <header className="detail-head">
        <div className="detail-topline">
          <KindIcon item={item} size={14} />
          <span>{kindLabel(item)}</span>
          <span className="dot-sep" />
          <span className="detail-ref">{item.ref}</span>
          <span className="dot-sep" />
          <span>opened by {item.createdBy}</span>
        </div>
        <h1>{item.title}</h1>
        <div className="row wrap">
          <IssueTypeBadge type={item.issueType} />
          <StateBadge state={item.state} />
          <PriorityBadge priority={item.priority} />
          <LabelPills labels={item.labels} max={12} />
        </div>
      </header>

      <div className="detail-grid">
        <div className="detail-main">
          <section className="panel">
            <div className="panel-head">
              <h2>Description</h2>
            </div>
            {item.body ? (
              <p className="markdown">{item.body}</p>
            ) : (
              <p className="muted">No description yet.</p>
            )}
          </section>

          <Evidence
            itemKind="issues"
            ref_={ref_}
            links={detail.links}
            onReload={load}
            onChanged={onChanged}
            onError={onError}
          />

          <Activity
            itemKind="issues"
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
              <h2>Properties</h2>
            </div>
            <div className="prop-list">
              <div className="prop-row">
                <span className="prop-label">State</span>
                <select
                  value={item.state}
                  disabled={busy}
                  onChange={(e) => void patch({ state: e.target.value })}
                  aria-label="State"
                >
                  {issueStates.map((state) => (
                    <option key={state} value={state}>
                      {stateLabel(state)}
                    </option>
                  ))}
                </select>
              </div>
              <div className="prop-row">
                <span className="prop-label">Type</span>
                <select
                  value={item.issueType || 'task'}
                  disabled={busy}
                  onChange={(e) => void patch({ issueType: e.target.value as IssueType })}
                  aria-label="Issue type"
                >
                  {issueTypes.map((type) => (
                    <option key={type} value={type}>
                      {issueTypeLabel(type)}
                    </option>
                  ))}
                </select>
              </div>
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
              <p className="prop-hint">
                Issues labelled <code>oncall</code> are auto-reassigned to the current on-call engineer.
              </p>
            </div>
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
