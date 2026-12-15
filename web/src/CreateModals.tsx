import { useState } from 'react'
import { api } from './api'
import type { IssueType, Priority, Project, ReviewKind, WorkItem } from './types'
import { Modal, issueTypes, issueTypeLabel } from './components'
import { PlusIcon } from './icons'

const priorities: Priority[] = ['low', 'medium', 'high', 'urgent']
const reviewKinds: ReviewKind[] = ['code', 'deploy', 'incident', 'design']

export function ProjectForm({
  onCreated,
  onCancel,
  onError,
  submitLabel = 'Create project',
}: {
  onCreated: (p: Project) => void | Promise<void>
  onCancel?: () => void
  onError: (message: string) => void
  submitLabel?: string
}) {
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (!key.trim() || !name.trim() || busy) return
    setBusy(true)
    try {
      const p = await api.projects.create({
        key: key.trim().toLowerCase(),
        name: name.trim(),
        description: description.trim(),
      })
      await onCreated(p)
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <div className="field-grid">
        <label>
          Key
          <input
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder="kes"
            autoFocus
            required
          />
          <span className="field-hint">Lowercase 2–16 chars, used as the ref prefix (KES-42).</span>
        </label>
        <label>
          Name
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Kestrel"
            required
          />
        </label>
      </div>
      <label>
        Description
        <textarea
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          rows={3}
          placeholder="Optional — what does this project track?"
        />
      </label>
      <div className="form-actions">
        <button className="btn btn-primary" disabled={busy || !key.trim() || !name.trim()} type="submit">
          {busy ? 'Creating…' : submitLabel}
        </button>
        {onCancel && (
          <button className="btn btn-ghost" onClick={onCancel} type="button">
            Cancel
          </button>
        )}
      </div>
    </form>
  )
}

export function ProjectModal({
  onClose,
  onCreated,
  onError,
}: {
  onClose: () => void
  onCreated: (p: Project) => void | Promise<void>
  onError: (message: string) => void
}) {
  return (
    <Modal title="New project" onClose={onClose} width={560}>
      <div className="modal-body">
        <p className="modal-lead">
          A project is a workspace for issues and reviews. The key becomes the reference prefix.
        </p>
        <ProjectForm onCreated={onCreated} onCancel={onClose} onError={onError} />
      </div>
    </Modal>
  )
}

export function CreateItemModal({
  kind,
  projectKey,
  projectName,
  onClose,
  onCreated,
  onError,
}: {
  kind: 'issue' | 'review'
  projectKey: string
  projectName?: string
  onClose: () => void
  onCreated: (item: WorkItem) => void | Promise<void>
  onError: (message: string) => void
}) {
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [priority, setPriority] = useState<Priority>('medium')
  const [assignee, setAssignee] = useState('')
  const [labels, setLabels] = useState('')
  const [issueType, setIssueType] = useState<IssueType>('task')
  const [reviewKind, setReviewKind] = useState<ReviewKind>('code')
  const [subjectRef, setSubjectRef] = useState('')
  const [risk, setRisk] = useState('medium')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (!title.trim() || busy) return
    setBusy(true)
    try {
      const labelList = labels
        .split(',')
        .map((l) => l.trim())
        .filter(Boolean)
      const created =
        kind === 'issue'
          ? await api.issues.create(projectKey, {
              title: title.trim(),
              body: body.trim(),
              priority,
              assignee: assignee.trim(),
              labels: labelList,
              issueType,
            })
          : await api.reviews.create(projectKey, {
              title: title.trim(),
              body: body.trim(),
              priority,
              assignee: assignee.trim(),
              labels: labelList,
              reviewKind,
              subjectRef: subjectRef.trim(),
              risk,
            })
      await onCreated(created)
    } catch (e) {
      onError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={kind === 'issue' ? 'New issue' : 'New review'}
      onClose={onClose}
      width={580}
    >
      <form
        className="modal-body form"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        {projectName && (
          <p className="modal-lead">
            In <strong>{projectName}</strong>
          </p>
        )}
        <label>
          Title
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder={kind === 'issue' ? 'What needs attention?' : 'What needs a decision?'}
            autoFocus
            required
          />
        </label>

        {kind === 'review' && (
          <>
            <div className="field-grid">
              <label>
                Kind
                <select
                  value={reviewKind}
                  onChange={(e) => setReviewKind(e.target.value as ReviewKind)}
                >
                  {reviewKinds.map((k) => (
                    <option key={k} value={k}>
                      {k}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Risk
                <select value={risk} onChange={(e) => setRisk(e.target.value)}>
                  <option value="low">low</option>
                  <option value="medium">medium</option>
                  <option value="high">high</option>
                </select>
              </label>
            </div>
            <label>
              Subject reference
              <input
                value={subjectRef}
                onChange={(e) => setSubjectRef(e.target.value)}
                placeholder="deploy://prod/payments@rev-91 or monofs://repo/path@commit"
              />
            </label>
          </>
        )}

        <label>
          {kind === 'issue' ? 'Details' : 'Context'}
          <textarea
            value={body}
            onChange={(e) => setBody(e.target.value)}
            rows={4}
            placeholder={
              kind === 'issue'
                ? 'Steps to reproduce, expected behavior, or extra context…'
                : 'Why is this needed, what is the blast radius, and what evidence should reviewers see?'
            }
          />
        </label>

        {kind === 'issue' && (
          <div className="field-grid">
            <label>
              Type
              <select value={issueType} onChange={(e) => setIssueType(e.target.value as IssueType)}>
                {issueTypes.map((t) => (
                  <option key={t} value={t}>
                    {issueTypeLabel(t)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Priority
              <select value={priority} onChange={(e) => setPriority(e.target.value as Priority)}>
                {priorities.map((p) => (
                  <option key={p} value={p}>
                    {p}
                  </option>
                ))}
              </select>
            </label>
          </div>
        )}

        <div className="field-grid">
          {kind === 'review' && (
            <label>
              Priority
              <select value={priority} onChange={(e) => setPriority(e.target.value as Priority)}>
                {priorities.map((p) => (
                  <option key={p} value={p}>
                    {p}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label>
            Assignee
            <input
              value={assignee}
              onChange={(e) => setAssignee(e.target.value)}
              placeholder="alice"
              list="kestrel-assignees"
            />
          </label>
        </div>

        <label>
          Labels
          <input
            value={labels}
            onChange={(e) => setLabels(e.target.value)}
            placeholder="bug, payments, urgent (comma separated)"
          />
          {kind === 'issue' && (
            <span className="field-hint">
              Add <code>oncall</code> to auto-assign and keep this issue synced to the current on-call engineer.
            </span>
          )}
        </label>

        <div className="form-actions">
          <button className="btn btn-ghost" onClick={onClose} type="button">
            Cancel
          </button>
          <button className="btn btn-primary" disabled={busy || !title.trim()} type="submit">
            <PlusIcon size={14} />
            {busy ? 'Creating…' : kind === 'issue' ? 'Create issue' : 'Create review'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
