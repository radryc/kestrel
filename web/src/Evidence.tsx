import { useState } from 'react'
import { api } from './api'
import type { Link, LinkKind } from './types'
import { Empty, LinkCard } from './components'
import { LinkIcon, PlusIcon } from './icons'

const linkKinds: LinkKind[] = [
  'monofs',
  'guardian',
  'deploy',
  'trace',
  'incident',
  'repo',
  'doc',
  'url',
]

const placeholders: Record<LinkKind, string> = {
  monofs: 'monofs://repo/path@commit',
  guardian: 'guardian://partition/intent/asset',
  deploy: 'deploy://prod/payments@rev-91',
  trace: 'trace://trace-id',
  incident: 'incident://incident-id',
  repo: 'repo://owner/name',
  doc: 'doc://path-or-url',
  url: 'url://https://example.com',
}

export default function Evidence({
  itemKind,
  ref_,
  links,
  onReload,
  onChanged,
  onError,
}: {
  itemKind: 'issues' | 'reviews'
  ref_: string
  links: Link[]
  onReload: () => Promise<void>
  onChanged: () => void
  onError: (message: string) => void
}) {
  const [showForm, setShowForm] = useState(false)
  const [linkKind, setLinkKind] = useState<LinkKind>(itemKind === 'reviews' ? 'deploy' : 'trace')
  const [linkRef, setLinkRef] = useState('')
  const [linkLabel, setLinkLabel] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (!linkRef.trim() || busy) return
    setBusy(true)
    try {
      await api.items.link(itemKind, ref_, {
        kind: linkKind,
        ref: linkRef.trim(),
        label: linkLabel.trim(),
      })
      setLinkRef('')
      setLinkLabel('')
      setShowForm(false)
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
        <h2>Evidence</h2>
        {links.length > 0 && <span className="panel-count">{links.length}</span>}
        <span className="spacer" />
        <button
          className="btn btn-secondary btn-sm"
          onClick={() => setShowForm((v) => !v)}
          type="button"
        >
          <PlusIcon size={13} />
          Attach link
        </button>
      </div>

      {links.length === 0 ? (
        <Empty
          title="No evidence attached"
          hint="Link a trace, deployment, Guardian partition, repo, or document."
        />
      ) : (
        <div className="stack-sm">
          {links.map((l) => (
            <LinkCard key={l.id} link={l} />
          ))}
        </div>
      )}

      {showForm && (
        <form
          className="inline-form"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <div className="field-grid">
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
              Label
              <input
                value={linkLabel}
                onChange={(e) => setLinkLabel(e.target.value)}
                placeholder="optional display name"
              />
            </label>
          </div>
          <label>
            Reference
            <div className="input-with-icon">
              <LinkIcon size={14} />
              <input
                value={linkRef}
                onChange={(e) => setLinkRef(e.target.value)}
                placeholder={placeholders[linkKind]}
                autoFocus
              />
            </div>
          </label>
          <div className="form-actions">
            <button className="btn btn-primary btn-sm" disabled={busy || !linkRef.trim()} type="submit">
              {busy ? 'Attaching…' : 'Attach link'}
            </button>
            <button className="btn btn-ghost btn-sm" onClick={() => setShowForm(false)} type="button">
              Cancel
            </button>
          </div>
        </form>
      )}
    </section>
  )
}
