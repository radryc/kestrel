# Kestrel — Product and Architecture Specification

**Status:** Draft v0.1
**Name:** Kestrel
**Repository:** `github.com/radryc/kestrel`
**Position in Strata:** the human decision and collaboration layer.

---

## 1. Summary

Kestrel is an issue tracker, a review board, and a work-item conversation system
built around one shared primitive: **a work item with an append-only timeline and
typed links into the platform**.

It is designed to be tightly integrated with Strata while remaining a
self-contained, single-binary open-source application that can run with no Strata
services at all.

The core idea:

> Strata already knows what changed, what broke, and who owns it.
> Kestrel is where humans decide what to do about it — with the evidence attached.

A Kestrel issue or review can point at a real MonoFS commit, a Guardian
partition/intent/asset, a deployment revision, a Doctor trace, or an incident.
The discussion and the decision stay on the same record.

---

## 2. Confirmed decisions

| # | Decision | Choice |
|---|---|---|
| 1 | Name and repository | **Kestrel**, `github.com/radryc/kestrel` |
| 2 | Stack | **Go** backend + **React/TypeScript** frontend, one binary |
| 3 | Storage | **SQLite** as live source of truth; optional **MonoFS ledger/mirror** |
| 4 | Review scope | **Unified code + deploy + incident approvals from day one** (plus design/RFC) |
| 5 | Conversation scope | **Work-item threads first**; standalone channels/DMs later |
| 6 | Distribution | Self-hosted **OSS single binary** that also deploys as a Strata service |

---

## 3. Goals

1. Replace Jira-class issue tracking for a small-to-medium engineering org.
2. Be the best place to review **anything that needs a decision**: code changes,
   deployments, incidents, and design proposals.
3. Keep human discussion attached to the work, not in a parallel chat silo.
4. Make Strata evidence (deployments, traces, logs, code) one click away, with
   permissions enforced at render time.
5. Run standalone with `docker run` and no external dependencies.
6. Keep a durable, human-readable audit trail (`Markdown + NDJSON`) that can live
   in MonoFS, a Git repo, or a plain directory.

## 4. Non-goals for v1

- A Slack replacement: no standalone channels, DMs, or presence until work-item
  threads prove the need.
- Code hosting: Kestrel links to MonoFS/GitHub/GitLab; it does not host repos.
- A CI system: it consumes checks and statuses, it does not run pipelines.
- A telemetry store: it links to Doctor; it does not store traces/logs/metrics.
- Real-time collaborative document editing.
- Mobile native apps. A responsive web UI only.

---

## 5. Users and primary use cases

| Persona | Use case |
|---|---|
| Developer | Report and triage bugs, discuss a code review, link an issue to a commit |
| Reviewer / owner | See a risk-ranked review queue, inspect the diff and evidence, approve or reject |
| SRE / operator | Review a deployment, see blast radius and live health, decide in one place |
| Incident commander | Open an incident, attach traces, run the timeline, review the postmortem |
| Engineering manager | Track delivery, ownership, stale reviews, and unresolved incidents |
| Agent / Nightwatch | Search and create work items, attach evidence, propose decisions through tools |

### Canonical scenario

> A Doctor alert opens `INC-142` automatically. The incident links to
> `payments@rev-91`, the failing trace, and the MonoFS change that introduced it.
> A deploy review for the rollback shows the Guardian blast radius. The on-call
> approves it in Kestrel, and Guardian records the approval before reconciling.

---

## 6. Product surface

Three views over the same core:

| View | Description |
|---|---|
| **Inbox** | What needs me: assigned work, reviews awaiting my decision, mentions, failing checks |
| **Track** | Issues with states, priority, labels, assignee, comments, links, saved filters |
| **Review** | Unified decision board for code, deploy, incident, and design reviews |

A fourth, later view:

| View | Description |
|---|---|
| **Threads** | Optional channels and DMs, sharing the same message/timeline machinery |

### 6.1 Work item primitive

```text
WorkItem
  ├── id / ref                  e.g. KES-42
  ├── kind                      issue | review
  ├── project
  ├── title / body (Markdown)
  ├── state
  ├── priority / assignee / labels
  ├── timeline[]                immutable events (human + machine)
  ├── comments[]                threaded discussion
  ├── links[]                   typed references into Strata
  ├── watchers[]
  ├── review fields             reviewKind, subjectRef, risk, decision, votes[], checks[]
  └── acl / visibility
```

Issues and reviews are separate projections of the same table so notifications,
search, permissions, mentions, and audit are implemented once.

### 6.2 Review kinds

| Kind | Subject examples | Decision |
|---|---|---|
| `code` | MonoFS merge request, GitHub/GitLab PR | approve / request changes / reject |
| `deploy` | Guardian partition or intent change, rollback | approve / reject, with blast radius |
| `incident` | Incident record, postmortem | resolve / reopen |
| `design` | RFC or design document | approve / request changes |

All kinds share: description, comments, links, votes, checks, and a decision
event. Kind-specific evidence is rendered in the evidence drawer.

### 6.3 Threads before channels

Comments and line-anchored threads ship in v1. Standalone channels are a later
opt-in feature, not a dependency of the core experience.

---

## 7. Architecture

### 7.1 Shape

Hexagonal: a self-contained core with adapters for storage, identity, ledger, and
Strata integrations.

```text
                     ┌──────────────────────────────────────┐
                     │              Kestrel                 │
                     │  domain · service · timeline · ACL   │
                     │  search · notifications · inbox      │
                     └───────────────┬──────────────────────┘
                                     │ interfaces
        ┌──────────────┬─────────────┴───────────┬──────────────────┐
        ▼              ▼                         ▼                  ▼
   SQLite store   Identity                  Ledger             Integrations
   (default)      dev header / static       NDJSON + Markdown  MonoFS adapter
   Postgres       OIDC (Authentik)          dir or MonoFS      Guardian adapter
   (roadmap)      Strata access bundle      no-op default      Doctor adapter
                                                               Agent/MCP
        │
        ▼
   React SPA (embedded, /api/v1)
```

### 7.2 Stack

- Go 1.26, standard `net/http` router (method + path patterns), `log/slog`.
- SQLite via `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`).
- React 19 + TypeScript + Vite.
- One binary: Go embeds the built SPA.
- TLS follows the Strata `STRATA_TLS_*` contract when deployed in Strata.

### 7.3 Storage model

**SQLite is the live source of truth.** It provides joins, pagination,
notification state, and full-text search without forcing every operation through
a filesystem.

**The ledger is an append-only mirror:**

```text
<ledger-root>/
  events/2026-12-06.ndjson              # every domain event
  projects/<key>/issues/<n>.md          # human-readable projection
  projects/<key>/reviews/<n>.md
```

`<ledger-root>` can be:

- an empty path (ledger disabled, default for pure standalone),
- a local directory,
- a Git repository,
- a MonoFS mount or path-backed volume in Strata mode.

The mirror is best-effort by default: a ledger failure logs a warning and never
fails the user request. Strict mode (`KESTREL_LEDGER_REQUIRED=true`) makes it
transactional-adjacent by failing the request if the mirror cannot be written.

### 7.4 Identity and access

| Mode | Behavior |
|---|---|
| `dev` (default) | Principal from `X-Kestrel-Principal`, fallback `dev`. Never expose publicly. |
| `token` | Require `Authorization: Bearer $KESTREL_TOKEN`; principal from header. |
| `oidc` | Authorization Code + PKCE, JWKS-verified ID tokens, in-memory sessions, optional email allowlist. |

In Strata mode, OIDC (Authentik) supplies identity and the compiled access bundle
supplies partition scopes. Kestrel re-checks evidence access with the viewer's
identity and never uses a service token to render another user's logs or traces.

### 7.5 Agent and machine surface

- REST + OpenAPI-shaped JSON API under `/api/v1`.
- Signed outbound webhooks (roadmap).
- Inbound webhook adapters for MonoFS, Guardian, Doctor, GitHub/GitLab.
- MCP/tool surface for the Strata Agent: search, create, comment, link, review
  queue, decision proposal. Mutations remain approval-gated in the Agent.

---

## 8. Data model

### 8.1 Tables (v1)

| Table | Purpose |
|---|---|
| `projects` | Workspace containers; `key` is the human prefix |
| `work_items` | Issues and reviews, shared columns plus review fields |
| `comments` | Threaded discussion; optional `anchor` for diff/field threads |
| `links` | Typed references (`monofs`, `deploy`, `trace`, `incident`, `repo`, `doc`, `url`) |
| `events` | Append-only timeline event log |
| `review_votes` | Per-reviewer decision and comment |
| `review_checks` | Required/present checks and their status |
| `watchers` | Subscriptions |

### 8.2 Typed links

```text
monofs://<storageID>/<path>@<commit>
guardian://<partition>/<intent>/<asset>
deploy://<partition>/<intent>@<revision>
trace://<traceID>
incident://<incidentID>
repo://<owner>/<name>
doc://<path-or-url>
url://<https-url>
```

Links are stored as opaque strings plus a kind and display label. Resolution is
performed by an adapter and is permission-checked per viewer.

---

## 9. API surface (v1)

```text
GET    /healthz
GET    /api/v1/meta

GET    /api/v1/projects
POST   /api/v1/projects
GET    /api/v1/projects/{key}

GET    /api/v1/projects/{key}/issues
POST   /api/v1/projects/{key}/issues
GET    /api/v1/projects/{key}/reviews
POST   /api/v1/projects/{key}/reviews

GET    /api/v1/issues/{id}
PATCH  /api/v1/issues/{id}
GET    /api/v1/issues/{id}/comments
POST   /api/v1/issues/{id}/comments
GET    /api/v1/issues/{id}/links
POST   /api/v1/issues/{id}/links
GET    /api/v1/issues/{id}/events

GET    /api/v1/reviews/{id}
PATCH  /api/v1/reviews/{id}
POST   /api/v1/reviews/{id}/decision
GET    /api/v1/reviews/{id}/comments
POST   /api/v1/reviews/{id}/comments
GET    /api/v1/reviews/{id}/links
POST   /api/v1/reviews/{id}/links
GET    /api/v1/reviews/{id}/checks
POST   /api/v1/reviews/{id}/checks
GET    /api/v1/reviews/{id}/votes
GET    /api/v1/reviews/{id}/events

GET    /api/v1/inbox
GET    /api/v1/events?limit=50
```

### 9.1 Error format

```json
{"error":{"code":"not_found","message":"work item not found"}}
```

Codes: `bad_request`, `unauthorized`, `forbidden`, `not_found`, `conflict`,
`internal`.

### 9.2 Review decision

```json
POST /api/v1/reviews/{id}/decision
{"decision":"approve","comment":"blast radius is acceptable"}
```

Allowed decisions: `approve`, `reject`, `request_changes`.
A decision writes a vote, updates the item state, appends an event, and mirrors
to the ledger. Required-approval policies are roadmap; v1 records each vote and
applies the latest decision.

---

## 10. Strata integration contracts

| Component | v1 (this milestone) | Next |
|---|---|---|
| **MonoFS** | Ledger/mirror into a directory or mount; issue/review Markdown is MonoFS-readable | Read `/api/merge-requests`; diff viewer; commit links; `OWNERS` reviewers |
| **Guardian** | Deploy review kind with `subjectRef` and risk | Event ingestion, blast radius, approval records consumed before reconcile |
| **Doctor** | Trace/deploy links render as evidence cards | Live evidence drawer, alert→issue, snapshot at decision time |
| **Agent** | REST API is tool-ready | MCP server, tool allowlist, approval-gated proposals |
| **Nightwatch** | `incident` review kind and `trace`/`incident` links | Automatic incident intake and triage queue |
| **lb-edge** | Standard HTTP service | Route annotation and Guardian-deployed endpoint |
| **AuthZ** | Dev, static token, and OIDC login | Compiled Strata policy and per-partition evidence scopes |

### 10.1 Evidence rule

> A link is a reference, not a permission grant.

Every evidence fetch must be authorized as the viewer. A user who can see an
issue must not automatically see a linked partition's logs or traces. This rule
is a release blocker for the evidence drawer.

### 10.2 Audit rule

Every mutation produces an event. Events carry `actor`, `type`, `payload`, and
timestamp. The ledger mirror gives Strata an immutable, hash-chain-friendly
audit trail without making MonoFS the query engine.

---

## 11. UI/UX

### 11.1 Principles

1. **Inbox first.** The home screen answers “what needs me?” not “here is a
   dashboard.”
2. **Evidence in context.** A right-side drawer shows live platform state for the
   linked subject without leaving the decision.
3. **One timeline.** Human and machine events are interleaved.
4. **Calm base, loud signal.** Reuse Strata design tokens and status vocabulary.
5. **Keyboard-first.** Command palette for jump/create/link/assign.
6. **AI proposes, humans decide.** AI output is always visibly attributed.

### 11.2 Screens (v1)

- Inbox: assigned work, reviews awaiting decision, failing checks, recent events.
- Track: project issue list with filters and quick create.
- Issue detail: body, comments, links, timeline, state/assignee/priority controls.
- Review board: columns by state and kind filter; risk/check badges.
- Review detail: subject, votes, checks, comments, approve/reject actions.

### 11.3 Roadmap screens

- Evidence drawer with Guardian health and Doctor traces/logs.
- Diff viewer with line-anchored threads.
- Command palette and saved filters.
- Optional channels and incident rooms.
- Mobile-responsive polish.

---

## 12. Deployment

### 12.1 Standalone

```bash
docker run -p 8080:8080 \
  -v kestrel-data:/data \
  -e KESTREL_DB=/data/kestrel.db \
  ghcr.io/radryc/kestrel:latest
```

No external services. SQLite and local attachments only.

### 12.2 Strata (repo-driven)

- The repository **is** the deployment contract: `.guardian/config.yaml` plus
  `guardian/partitions/kestrel/`.
- Injecting the repo into MonoFS at `github.com/radryc/kestrel` makes Guardian's
  repo-import loop discover `guardian/partitions/kestrel`, import it to
  `/partitions/kestrel`, and auto-deploy it. No bootstrap or external partition
  bundle is involved.
- The `images` intent uses `ImageBuild` with
  `buildSource: /.repos/github.com/radryc/kestrel`, so Guardian builds the image
  from the imported repo revision before applying the Compute.
- The `kestrel` Compute mounts a 5 Gi volume at `/data` and stores SQLite at
  `/data/kestrel.db` plus the ledger at `/data/ledger`.
- The auto-deployed partition uses **OIDC** against the shared Authentik
  `monofs` provider. `akadmin` (`admin@example.com`) signs in through
  `http://localhost:8083/auth/callback`; the access policy grants that user the
  `kestrel` partition. Sessions are in-memory and expire after 12h.
- `payloads/kestrel.k8s.yaml` sets `guardian.intent/expose`,
  `guardian.intent/service-name=kestrel-edge`, and
  `guardian.intent/external-port=8083`. lb-edge's k8s-agent registers the
  backend automatically, so the UI is reachable at `http://localhost:8083` when
  the local lb-edge forward is active.

### 12.3 Configuration

| Variable | Default | Purpose |
|---|---|---|
| `KESTREL_LISTEN` | `:8080` | HTTP listen address |
| `KESTREL_DB` | `./kestrel.db` | SQLite path |
| `KESTREL_LEDGER_DIR` | empty | Ledger/mirror root; empty disables |
| `KESTREL_LEDGER_REQUIRED` | `false` | Fail mutations if mirror fails |
| `KESTREL_AUTH_MODE` | `dev` | `dev`, `token`, or `oidc` |
| `KESTREL_TOKEN` | empty | Static bearer token for `token` mode |
| `KESTREL_API_TOKEN` | empty | Optional machine token accepted as `Authorization: Bearer` in any auth mode (e.g. Doctor Sentinel) |
| `KESTREL_OIDC_ISSUER` | empty | In-cluster OIDC issuer (discovery/JWKS) |
| `KESTREL_OIDC_CLIENT_ID` | empty | OAuth client id |
| `KESTREL_OIDC_CLIENT_SECRET` | empty | OAuth client secret |
| `KESTREL_OIDC_REDIRECT_URL` | empty | Browser callback, e.g. `http://localhost:8083/auth/callback` |
| `KESTREL_OIDC_AUTH_URL` | discovery | Public browser authorize URL |
| `KESTREL_OIDC_TOKEN_URL` | discovery | In-cluster token URL |
| `KESTREL_OIDC_SCOPES` | `openid email profile` | Requested scopes |
| `KESTREL_OIDC_ALLOWED_EMAILS` | empty | Optional allowlist; empty accepts any authenticated identity |
| `KESTREL_SESSION_TTL` | `12h` | Browser session lifetime |
| `KESTREL_COOKIE_SECURE` | derived from `KESTREL_PUBLIC_URL` | Set `Secure` on the session cookie |
| `KESTREL_PUBLIC_URL` | empty | External URL for links/webhooks |
| `KESTREL_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

---

## 13. Roadmap

| Phase | Scope | Exit criterion |
|---|---|---|
| **0. Foundation** | Go service, SQLite schema, events, ledger, React shell, auth, Docker | `docker run` serves a working app |
| **1. Track** | Issues, comments, labels, assignee, priority, search, inbox | A team can track a sprint |
| **2. Review** | Unified review object, votes, checks, board, review detail | Code/deploy/incident/design reviews work end to end |
| **3. Evidence** | MonoFS MR ingestion, Guardian blast radius, Doctor evidence, alert→issue | The “why Kestrel” moment |
| **4. Talk** | Work-item threads everywhere, notifications, incident rooms | Discussion stays attached to work |
| **5. Intelligence** | Agent tools/MCP, Nightwatch intake, duplicate detection, summaries | AI in the decision loop |
| **6. Strata ship** | Guardian partition, OIDC/access bundle, lb-edge, observability | Deployed as a Strata service |

### 13.1 Milestone 0 (this implementation)

- Working Go server with embedded React UI.
- Projects, issues, reviews, comments, links, events, votes, checks.
- Unified review board with approve/reject/request-changes.
- Inbox.
- SQLite persistence and file/MonoFS ledger mirror.
- Tests for the store, service, and API.
- Docker and Guardian partition manifests.

---

## 14. Security

- Deny by default; every endpoint requires an authenticated principal except
  `/healthz`.
- Markdown is sanitized on render; raw HTML is not trusted.
- Request bodies are size-limited and strictly decoded.
- Ledger/file writes are confined to the configured root; identifiers are
  validated before path construction.
- Webhooks (roadmap) verify signatures and use an SSRF-safe fetch path.
- Evidence is permission-checked per viewer, never rendered with a service token.
- Secrets are environment/Kubernetes secrets; never written to the ledger.

---

## 15. Open questions

1. Required-approval policy: per project, per review kind, or per subject path
   (e.g. `OWNERS`)?
2. Should issue Markdown be the canonical export, or a projection only? (v1:
   projection.)
3. Do we adopt GitHub/GitLab as a two-way sync target in v1, or link-only?
4. Does Guardian consume Kestrel approvals directly, or through a signed record
   in MonoFS?
5. When do standalone channels become worth the notification complexity?
