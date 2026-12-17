// Package domain contains Kestrel's core types. It has no dependencies on
// storage, HTTP, or Strata integrations.
package domain

import (
	"encoding/json"
	"time"
)

// Kind distinguishes the two projections of a work item.
type Kind string

const (
	KindIssue  Kind = "issue"
	KindReview Kind = "review"
)

func (k Kind) Valid() bool { return k == KindIssue || k == KindReview }

// Priority is intentionally small; labels carry the rest.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)

// IssueType is the first-class classification of an issue.
type IssueType string

const (
	IssueTypeBug     IssueType = "bug"
	IssueTypeFeature IssueType = "feature"
	IssueTypeTask    IssueType = "task"
	IssueTypeChore   IssueType = "chore"
)

func (t IssueType) Valid() bool {
	switch t {
	case IssueTypeBug, IssueTypeFeature, IssueTypeTask, IssueTypeChore:
		return true
	}
	return false
}

func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityUrgent:
		return true
	}
	return false
}

// State is shared across issues and reviews. The service validates which states
// are legal for each kind.
type State string

const (
	StateOpen       State = "open"
	StateInProgress State = "in_progress"
	StateInReview   State = "in_review"
	StateBlocked    State = "blocked"
	StateClosed     State = "closed"
	StateWontFix    State = "wont_fix"
	StateDuplicate  State = "duplicate"
	StateApproved   State = "approved"
	StateRejected   State = "rejected"
	StateMerged     State = "merged"
)

// Valid reports whether the state belongs to either workflow.
func (s State) Valid() bool {
	return s.ValidIssue() || s.ValidReview()
}

// ValidIssue reports whether the state is a legal issue workflow state.
func (s State) ValidIssue() bool {
	switch s {
	case StateOpen, StateInProgress, StateInReview, StateBlocked,
		StateClosed, StateWontFix, StateDuplicate:
		return true
	}
	return false
}

// ValidReview reports whether the state is a legal review decision state.
func (s State) ValidReview() bool {
	switch s {
	case StateOpen, StateApproved, StateRejected, StateMerged:
		return true
	}
	return false
}

// IsDone reports whether an issue state is terminal/closed.
func (s State) IsDone() bool {
	switch s {
	case StateClosed, StateWontFix, StateDuplicate:
		return true
	}
	return false
}

// ActiveIssueStates returns the non-terminal issue states used by inbox and
// on-call assignment queries.
func ActiveIssueStates() []State {
	return []State{StateOpen, StateInProgress, StateInReview, StateBlocked}
}

// ReviewKind describes what is being decided.
type ReviewKind string

const (
	ReviewCode     ReviewKind = "code"
	ReviewDeploy   ReviewKind = "deploy"
	ReviewIncident ReviewKind = "incident"
	ReviewDesign   ReviewKind = "design"
)

func (r ReviewKind) Valid() bool {
	switch r {
	case ReviewCode, ReviewDeploy, ReviewIncident, ReviewDesign:
		return true
	}
	return false
}

// VoteDecision is a reviewer's position.
type VoteDecision string

const (
	VoteApprove        VoteDecision = "approve"
	VoteReject         VoteDecision = "reject"
	VoteRequestChanges VoteDecision = "request_changes"
)

func (v VoteDecision) Valid() bool {
	switch v {
	case VoteApprove, VoteReject, VoteRequestChanges:
		return true
	}
	return false
}

// CheckStatus is the state of a review check, mirroring commit statuses.
type CheckStatus string

const (
	CheckPending CheckStatus = "pending"
	CheckPassing CheckStatus = "passing"
	CheckFailing CheckStatus = "failing"
	CheckNeutral CheckStatus = "neutral"
)

func (c CheckStatus) Valid() bool {
	switch c {
	case CheckPending, CheckPassing, CheckFailing, CheckNeutral:
		return true
	}
	return false
}

// LinkKind is the type of an external reference.
type LinkKind string

const (
	LinkMonoFS   LinkKind = "monofs"
	LinkGuardian LinkKind = "guardian"
	LinkDeploy   LinkKind = "deploy"
	LinkTrace    LinkKind = "trace"
	LinkIncident LinkKind = "incident"
	LinkRepo     LinkKind = "repo"
	LinkDoc      LinkKind = "doc"
	LinkURL      LinkKind = "url"
)

func (l LinkKind) Valid() bool {
	switch l {
	case LinkMonoFS, LinkGuardian, LinkDeploy, LinkTrace, LinkIncident, LinkRepo, LinkDoc, LinkURL:
		return true
	}
	return false
}

// Project is a workspace container.
type Project struct {
	ID          string    `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ProjectRole is a caller's role within a project. The creator of a project is
// always its owner, even if no explicit membership row exists.
type ProjectRole string

const (
	RoleOwner      ProjectRole = "owner"
	RoleMaintainer ProjectRole = "maintainer"
	RoleViewer     ProjectRole = "viewer"
)

func (r ProjectRole) Valid() bool {
	switch r {
	case RoleOwner, RoleMaintainer, RoleViewer:
		return true
	}
	return false
}

// CanWrite reports whether the role may mutate project work items and related
// records. Viewers are read-only.
func (r ProjectRole) CanWrite() bool {
	return r == RoleOwner || r == RoleMaintainer
}

// ProjectMember is an explicit grant of access to a project.
type ProjectMember struct {
	ProjectID string      `json:"projectId"`
	Principal string      `json:"principal"`
	Role      ProjectRole `json:"role"`
	CreatedAt time.Time   `json:"createdAt"`
}

type AddProjectMemberInput struct {
	Principal string      `json:"principal"`
	Role      ProjectRole `json:"role"`
}

// WorkItem is an issue or a review. Review-only fields are empty for issues.
type WorkItem struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"projectId"`
	ProjectKey string     `json:"projectKey"`
	Kind       Kind       `json:"kind"`
	IssueType  string     `json:"issueType,omitempty"`
	Number     int        `json:"number"`
	Ref        string     `json:"ref"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	State      State      `json:"state"`
	Priority   Priority   `json:"priority"`
	Assignee   string     `json:"assignee"`
	Labels     []string   `json:"labels"`
	ReviewKind string     `json:"reviewKind,omitempty"`
	SubjectRef string     `json:"subjectRef,omitempty"`
	Risk       string     `json:"risk,omitempty"`
	Decision   string     `json:"decision,omitempty"`
	DecidedBy  string     `json:"decidedBy,omitempty"`
	DecidedAt  *time.Time `json:"decidedAt,omitempty"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`

	CommentCount int     `json:"commentCount"`
	Votes        []Vote  `json:"votes,omitempty"`
	Checks       []Check `json:"checks,omitempty"`
}

// Comment is discussion attached to a work item. Anchor is empty for a normal
// thread, or a diff/line/field anchor for review threads.
type Comment struct {
	ID         string    `json:"id"`
	WorkItemID string    `json:"workItemId"`
	Author     string    `json:"author"`
	Body       string    `json:"body"`
	Anchor     string    `json:"anchor,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Link is a typed reference. It is never a permission grant.
type Link struct {
	ID         string    `json:"id"`
	WorkItemID string    `json:"workItemId"`
	Kind       LinkKind  `json:"kind"`
	Ref        string    `json:"ref"`
	Label      string    `json:"label,omitempty"`
	CreatedBy  string    `json:"createdBy"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Event is an append-only timeline entry.
type Event struct {
	ID         string          `json:"id"`
	WorkItemID string          `json:"workItemId"`
	Type       string          `json:"type"`
	Actor      string          `json:"actor"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
}

// Vote is a reviewer's recorded position.
type Vote struct {
	ReviewID  string       `json:"reviewId"`
	Principal string       `json:"principal"`
	Decision  VoteDecision `json:"decision"`
	Comment   string       `json:"comment,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
}

// Check is a review check/status.
type Check struct {
	ReviewID  string      `json:"reviewId"`
	Name      string      `json:"name"`
	Status    CheckStatus `json:"status"`
	Detail    string      `json:"detail,omitempty"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// Inbox is the "what needs me" projection.
type Inbox struct {
	Principal      string     `json:"principal"`
	Assigned       []WorkItem `json:"assigned"`
	ReviewQueue    []WorkItem `json:"reviewQueue"`
	FailingChecks  []WorkItem `json:"failingChecks"`
	RecentActivity []Event    `json:"recentActivity"`
}

// --- Inputs ---

type CreateProjectInput struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type CreateWorkItemInput struct {
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Priority   Priority `json:"priority"`
	Assignee   string   `json:"assignee"`
	Labels     []string `json:"labels"`
	IssueType  string   `json:"issueType"`
	ReviewKind string   `json:"reviewKind"`
	SubjectRef string   `json:"subjectRef"`
	Risk       string   `json:"risk"`
}

type UpdateWorkItemInput struct {
	Title     *string    `json:"title,omitempty"`
	Body      *string    `json:"body,omitempty"`
	State     *State     `json:"state,omitempty"`
	Priority  *Priority  `json:"priority,omitempty"`
	Assignee  *string    `json:"assignee,omitempty"`
	Labels    *[]string  `json:"labels,omitempty"`
	IssueType *IssueType `json:"issueType,omitempty"`
}

// OnCallInfo is the currently active on-call principal resolved from an
// external on-call provider (FCB fcm-bridge or Doctor).
type OnCallInfo struct {
	Assignee string `json:"assignee"`
	Source   string `json:"source,omitempty"`
}

type AddCommentInput struct {
	Body   string `json:"body"`
	Anchor string `json:"anchor"`
}

type AddLinkInput struct {
	Kind  LinkKind `json:"kind"`
	Ref   string   `json:"ref"`
	Label string   `json:"label"`
}

type DecisionInput struct {
	Decision VoteDecision `json:"decision"`
	Comment  string       `json:"comment"`
}

type UpsertCheckInput struct {
	Name   string      `json:"name"`
	Status CheckStatus `json:"status"`
	Detail string      `json:"detail"`
}
