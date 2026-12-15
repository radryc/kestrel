export type Kind = 'issue' | 'review'
export type Priority = 'low' | 'medium' | 'high' | 'urgent'
export type IssueType = 'bug' | 'feature' | 'task' | 'chore'
export type State =
  | 'open'
  | 'in_progress'
  | 'in_review'
  | 'blocked'
  | 'closed'
  | 'wont_fix'
  | 'duplicate'
  | 'approved'
  | 'rejected'
  | 'merged'
export type ReviewKind = 'code' | 'deploy' | 'incident' | 'design'
export type VoteDecision = 'approve' | 'reject' | 'request_changes'
export type CheckStatus = 'pending' | 'passing' | 'failing' | 'neutral'
export type LinkKind =
  | 'monofs'
  | 'guardian'
  | 'deploy'
  | 'trace'
  | 'incident'
  | 'repo'
  | 'doc'
  | 'url'

export interface Project {
  id: string
  key: string
  name: string
  description: string
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface Vote {
  reviewId: string
  principal: string
  decision: VoteDecision
  comment?: string
  createdAt: string
}

export interface Check {
  reviewId: string
  name: string
  status: CheckStatus
  detail?: string
  updatedAt: string
}

export interface WorkItem {
  id: string
  projectId: string
  projectKey: string
  kind: Kind
  issueType?: IssueType
  number: number
  ref: string
  title: string
  body: string
  state: State
  priority: Priority
  assignee: string
  labels: string[]
  reviewKind?: ReviewKind
  subjectRef?: string
  risk?: '' | 'low' | 'medium' | 'high'
  decision?: VoteDecision
  decidedBy?: string
  decidedAt?: string
  createdBy: string
  createdAt: string
  updatedAt: string
  commentCount: number
  votes?: Vote[]
  checks?: Check[]
}

export interface Comment {
  id: string
  workItemId: string
  author: string
  body: string
  anchor?: string
  createdAt: string
}

export interface Link {
  id: string
  workItemId: string
  kind: LinkKind
  ref: string
  label?: string
  createdBy: string
  createdAt: string
}

export interface Event {
  id: string
  workItemId: string
  type: string
  actor: string
  payload?: unknown
  createdAt: string
}

export interface Detail {
  item: WorkItem
  comments: Comment[]
  links: Link[]
  events: Event[]
}

export interface Inbox {
  principal: string
  assigned: WorkItem[]
  reviewQueue: WorkItem[]
  failingChecks: WorkItem[]
  recentActivity: Event[]
}

export interface CreateWorkItemInput {
  title: string
  body?: string
  priority?: Priority
  assignee?: string
  labels?: string[]
  issueType?: IssueType
  reviewKind?: ReviewKind
  subjectRef?: string
  risk?: string
}

export interface Me {
  principal: string
  authMode: 'dev' | 'token' | 'oidc'
}

export interface OnCallStatus {
  configured: boolean
  assignee?: string
  source?: string
  error?: string
}

export interface OnCallSyncResult {
  assignee: string
  source?: string
  considered: number
  updated: number
  updatedRefs?: string[]
}
