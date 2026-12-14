import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { Detail, Priority } from './types'
import {
  Avatar,
  KindIcon,
  LabelPills,
  PriorityBadge,
  Spinner,
  StateBadge,
  fmtDate,
  kindLabel,
} from './components'
import { CheckCircleIcon, CircleDotIcon, XIcon } from './icons'
import Activity from './Activity'
import Evidence from './Evidence'

const priorities: Priority[] = ['low', 'medium', 'high', 'urgent']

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
  }, [load])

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

  const toggleState = async () => {
    await patch({ state: item.state === 'open' ? 'closed' : 'open' })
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
                <div className="prop-control">
                  <button
                    className="btn btn-secondary btn-sm prop-button"
                    disabled={busy}
                    onClick={() => void toggleState()}
                    type="button"
                  >
                    {item.state === 'open' ? (
                      <>
                        <CheckCircleIcon size={13} /> Close issue
                      </>
                    ) : (
                      <>
                        <CircleDotIcon size={13} /> Reopen issue
                      </>
                    )}
                  </button>
                </div>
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
