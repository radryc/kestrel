# GitHub PR comment sync into Kestrel

**Status:** Draft proposal
**Date:** 2026-12-06
**Owner:** Kestrel
**Related:** `docs/spec.md` §10 (Strata integration contracts), roadmaps for MonoFS MR ingestion and GitHub/GitLab inbound adapters.

---

## 1. Problem

PR discussion is split across tools:

- **MonoFS** creates the branch, opens the GitHub/GitLab pull request, and reports
  review/check status.
- **GitHub** owns the actual conversation: PR comments, inline review threads,
  review summaries, and approvals.
- **Kestrel** owns the human decision record, but its review thread is empty
  until someone manually copies context across.

The result is constant tab switching between MonoFS, GitHub, and Kestrel. The
goal is to make Kestrel the single place to read the discussion and record the
decision, while GitHub remains the source of truth for the PR itself.

## 2. Goals

1. Automatically create (or attach) a Kestrel `code` review for every open PR in
   configured repositories.
2. Mirror GitHub PR conversation comments, inline review comments, and review
   summaries into the Kestrel review thread.
3. Keep the mirror incremental and idempotent: edits update, duplicates never
   appear, and repeat syncs are cheap.
4. Preserve author, timestamp, file/line anchor, reply threading, and a link back
   to the original GitHub comment.
5. Close or archive the Kestrel review when the PR merges or closes.
6. Work with a read-only GitHub token. No write access is required for the MVP.

## 3. Non-goals (MVP)

- Writing Kestrel comments or decisions back to GitHub.
- Mirroring GitHub reactions, labels, or review-request state.
- Supporting MonoFS-native merge requests (they have no comments today).
- GitLab support (the client interface should allow it later).
- Per-user GitHub OAuth. The MVP uses one service token per deployment or per
  repository.
- Replacing GitHub as the code review surface. Kestrel records the discussion and
  the decision; it does not host diffs in the MVP.

## 4. Current state

### Kestrel

- `work_items` already has `kind=review`, `review_kind=code`, `subject_ref`,
  `state`, and a full comment thread.
- `comments` has `author`, `body`, `anchor`, and `created_at`.
- `anchor` is a free string; `path:line` is a natural fit for GitHub review
  comments.
- There is no external ID, sync cursor, or background worker.
- The UI renders comments with author, timestamp, anchor, and body.

### MonoFS

- `internal/router/workspacepr` creates GitHub/GitLab PRs, requests reviewers, and
  reports commit checks.
- Tokens use `MONOFS_GITHUB_TOKEN` / `MONOFS_GITHUB_TOKEN_<OWNER>_<REPO>` and the
  GitLab equivalents.
- It does not fetch PR comments.
- `internal/router/mergerequest` stores native proposals in memory with no
  comments, no persistence, and no UI. This is not the path for GitHub-backed
  repositories.

**Conclusion:** for the repositories that matter, GitHub is the discussion
source. MonoFS contributes the PR URL, branch, and check status.

## 5. Proposed architecture

Run the sync inside the Kestrel binary as a bounded background worker. Kestrel
already owns the review, comment, and ledger models; a sidecar would need a
second database and a second consistency story.

```text
                 ┌──────────────────────────────┐
                 │           Kestrel            │
                 │  service · SQLite · ledger   │
                 └──────────────┬───────────────┘
                                │
                  ┌─────────────▼─────────────┐
                  │  githubsync worker        │
                  │  repo loop · PR loop      │
                  │  ETag/since · backoff     │
                  └─────────────┬─────────────┘
                                │ read-only REST
                  ┌─────────────▼─────────────┐
                  │        GitHub API         │
                  │  PRs · issue comments     │
                  │  review comments/reviews  │
                  └───────────────────────────┘
```

Suggested package layout:

```text
internal/githubsync/
  client.go       GitHub REST client, pagination, ETags, rate limits
  sync.go         repo/PR sync loop
  normalize.go    GitHub payload -> Kestrel review/comment
  config.go       repo list, tokens, intervals, bot filters
  client_test.go
  sync_test.go
```

The worker is started from `cmd/kestrel/main.go` when
`KESTREL_GITHUB_ENABLED=true`. It receives the `service.Service` and a
`context.Context` cancelled on shutdown.

### Why in-process

- One SQLite database, one transaction boundary.
- No extra deployment unit or secret distribution problem.
- The sync can call service methods directly and emit one ledger event per
  meaningful change.
- It can be disabled with one env var in standalone deployments.

### Scaling note

A single worker is enough for tens of repositories and hundreds of open PRs at a
60–120 second interval. If the deployment grows, add a lease (the same pattern
Doctor Sentinel uses) so only one replica syncs at a time.

## 6. Data model changes

### 6.1 External identity on reviews

Add external identity columns to `work_items`:

```sql
ALTER TABLE work_items ADD COLUMN external_source TEXT NOT NULL DEFAULT '';
ALTER TABLE work_items ADD COLUMN external_id     TEXT NOT NULL DEFAULT '';
ALTER TABLE work_items ADD COLUMN external_url    TEXT NOT NULL DEFAULT '';
ALTER TABLE work_items ADD COLUMN external_synced_at TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS work_items_external
    ON work_items (external_source, external_id)
    WHERE external_id != '';
```

For GitHub, `external_source='github'` and `external_id='owner/repo#123'`.
`subject_ref` remains the human-readable canonical reference:

```text
github://owner/repo/pull/123
```

A partial unique index on `(review_kind, subject_ref)` is an alternative, but
explicit external columns are clearer and make GitLab/Gitea adapters cheap.

### 6.2 External identity on comments

```sql
ALTER TABLE comments ADD COLUMN source         TEXT NOT NULL DEFAULT 'kestrel';
ALTER TABLE comments ADD COLUMN external_id    TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN external_parent_id TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN external_url   TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN author_url     TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN updated_at     TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS comments_external
    ON comments (source, external_id)
    WHERE external_id != '';
```

- `source` is `kestrel`, `github`, or later `gitlab`.
- `external_id` is the GitHub comment/review ID as a string.
- `external_parent_id` is `in_reply_to_id` for review comment threads.
- `author` stores `gh:<login>` so it cannot collide with a Kestrel principal.
- `anchor` stores `path:line` or `path:start_line-line`.

Kestrel's schema is applied with `CREATE TABLE IF NOT EXISTS`; the implementation
must add an idempotent migration helper that checks `PRAGMA table_info` before
`ALTER TABLE`, or introduce a small `schema_migrations` table. Do this once so
future external adapters do not repeat the problem.

### 6.3 Sync cursors

```sql
CREATE TABLE IF NOT EXISTS external_sync_state (
    source        TEXT NOT NULL,
    repo          TEXT NOT NULL,
    scope         TEXT NOT NULL, -- pulls, issue_comments, review_comments, reviews
    etag          TEXT NOT NULL DEFAULT '',
    cursor        TEXT NOT NULL DEFAULT '', -- since timestamp or last ID
    last_synced_at TEXT,
    last_error    TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (source, repo, scope)
);
```

This keeps conditional requests and rate-limit state out of the review rows.

## 7. GitHub API surface

Read-only endpoints:

| Purpose | Endpoint |
|---|---|
| List open PRs | `GET /repos/{owner}/{repo}/pulls?state=open&sort=updated&direction=desc&per_page=100` |
| PR detail | `GET /repos/{owner}/{repo}/pulls/{number}` |
| Conversation comments | `GET /repos/{owner}/{repo}/issues/{number}/comments` |
| Inline review comments | `GET /repos/{owner}/{repo}/pulls/{number}/comments` |
| Review summaries | `GET /repos/{owner}/{repo}/pulls/{number}/reviews` |

Key fields:

- PR: `number`, `title`, `body`, `state`, `merged`, `merged_at`, `html_url`,
  `user.login`, `head.ref`, `base.ref`, `updated_at`.
- Issue comment: `id`, `user.login`, `body`, `created_at`, `updated_at`,
  `html_url`.
- Review comment: `id`, `pull_request_review_id`, `in_reply_to_id`, `path`,
  `line`, `original_line`, `side`, `body`, `user.login`, `created_at`,
  `updated_at`, `html_url`.
- Review: `id`, `user.login`, `state`, `body`, `submitted_at`, `html_url`.

Pagination uses the `Link` header. Use conditional requests with `ETag` where
available and `since` on comment endpoints; a `304 Not Modified` is a no-op.
Handle `403`/`429` with `Retry-After` or `X-RateLimit-Reset` and exponential
backoff. A read-only fine-grained token for a small org is far below the
5,000 requests/hour limit.

## 8. Sync algorithm

For each configured repository:

1. List open PRs (plus recently closed/merged PRs within a lookback window so
   Kestrel reviews close correctly).
2. For each PR:
   1. Ensure a Kestrel `code` review exists:
      - `subject_ref = github://<owner>/<repo>/pull/<number>`
      - title, body, author, priority, and an external link.
      - If a human already created a review with that `subject_ref`, reuse it.
   2. Fetch conversation comments, inline review comments, and review summaries.
   3. Normalize and upsert by `(source, external_id)`:
      - Insert new rows.
      - Update `body` and `updated_at` when a comment was edited.
      - Ignore deleted comments in the MVP; optionally mark them with a tombstone
        body later.
      - Set `anchor` for inline comments.
      - Set `external_parent_id` for replies.
      - Skip bots when `KESTREL_GITHUB_IGNORE_BOTS=true`.
   4. Update the review's external state:
      - `open` while the PR is open.
      - `merged` when `merged=true`.
      - `closed` when the PR closes without merge.
      - Do not overwrite a human review decision with the PR state; expose PR
        state through a check or badge instead if the review already has a
        decision.
   5. Emit one `github.synced` event per change set, not one per comment, to keep
      the ledger readable.
3. Persist ETag/since cursors per repository and endpoint scope.

### Idempotency

- Unique index on `(source, external_id)`.
- Review lookup by `(external_source, external_id)`.
- The same PR/comment can be synced repeatedly without creating duplicates.
- Service methods used by the worker must be explicit (`UpsertExternalComment`,
  `EnsureExternalReview`) rather than overloading human mutations, so it is clear
  which actor wrote what.

## 9. Configuration

```bash
KESTREL_GITHUB_ENABLED=true
KESTREL_GITHUB_REPOS=radryc/doctor,radryc/kestrel
KESTREL_GITHUB_TOKEN=...              # fine-grained: Pull requests read, Issues read
KESTREL_GITHUB_API_BASE=              # empty = https://api.github.com (GHE otherwise)
KESTREL_GITHUB_SYNC_INTERVAL=60s
KESTREL_GITHUB_CLOSE_LOOKBACK=24h
KESTREL_GITHUB_PROJECT=code           # Kestrel project key for auto-created reviews
KESTREL_GITHUB_IGNORE_BOTS=true
KESTREL_GITHUB_IMPORT_REVIEW_SUMMARIES=true
```

Per-repository token override follows the MonoFS convention:

```text
KESTREL_GITHUB_TOKEN_<OWNER>_<REPO>
```

No token is needed for public repositories. Private repositories need a
read-only fine-grained token with **Pull requests: read** and **Issues: read**.

## 10. UI changes

Review detail:

- Show a `GitHub` badge and a link to `pr.html_url`.
- Render external authors as `gh:login` linked to the GitHub profile.
- Render `path:line` anchors as code chips.
- Indent replies using `external_parent_id`.
- Add an "Open on GitHub" action for each imported comment.
- Keep the reply box local-only in the MVP; label it "Add a Kestrel note" so it
  is clear the message is not posted to GitHub.

Review list/board:

- Add a `GitHub` badge and PR number.
- Optional source filter: `All`, `Manual`, `GitHub`.

The existing thread component already renders author, time, anchor, and body, so
the MVP is mostly badges and links rather than a new thread UI.

## 11. Security and permissions

- Use a read-only token. The worker must never call write endpoints.
- Never write tokens to logs or the ledger.
- Restrict `html_url` links to `github.com` or the configured GitHub Enterprise
  host; do not render arbitrary URLs from API payloads.
- Cap imported comment bodies at Kestrel's existing 64 KiB limit and skip empty
  bodies.
- Kestrel v1 has no per-project ACL. Importing private repo comments means every
  Kestrel user who can open the project can read them. This is acceptable for a
  trusted internal deployment, but multi-tenant deployments need project ACLs
  before enabling private repo sync.
- The GitHub service token sees all configured repositories. Use per-repo tokens
  (`KESTREL_GITHUB_TOKEN_<OWNER>_<REPO>`) when teams must not share visibility.

## 12. Observability

- Log one line per repo sync: repo, PR count, comments inserted/updated, API
  calls, duration, result.
- Log rate-limit remaining and the next reset when a request is throttled.
- Metrics (when Kestrel grows a metrics surface): sync runs, sync errors, imported
  comments, GitHub API calls, lag behind `updated_at`.
- Include the worker status in `/healthz` or a small `/api/v1/meta` capability
  entry so an operator can tell whether sync is running.

## 13. Testing

- `githubsync/client_test.go`: pagination, `304`, rate-limit/backoff, malformed
  JSON, 401/403/404.
- `githubsync/sync_test.go`: new PR creates a review, repeat sync is a no-op,
  edited comment updates, reply threads set parent IDs, bot comments are skipped,
  merged PR closes the review.
- `internal/store/sqlite`: migration idempotency and external unique indexes.
- `internal/service`: `EnsureExternalReview`/`UpsertExternalComment` are
  idempotent and emit the expected events.
- UI: badge/link rendering with a GitHub-sourced comment.
- End-to-end with `httptest` GitHub fixtures; no live network in CI.

## 14. Effort

Assumes one developer familiar with Kestrel and the GitHub REST API.

| Work item | Dev-days |
|---|---:|
| External IDs, sync-state tables, SQLite migrations | 0.5–1 |
| GitHub client: PR list, comments, reviews, pagination, ETags, rate limits | 1–1.5 |
| Sync worker: auto-create/close reviews, incremental cursors | 1–1.5 |
| Comment normalization, dedupe, threading, anchors | 1–1.5 |
| UI badges, author links, anchors | 0.5–1 |
| Config, secret wiring, docs | 0.5 |
| Tests and buffer | 1–1.5 |
| **Phase 1 total** | **5–7.5** |

Additional scopes:

| Scope | Extra effort |
|---|---:|
| MonoFS-native MR comments (only if native proposals get comments/persistence) | +2–3 days |
| Bidirectional comments/decisions with a service bot | +4–6 days |
| Per-user GitHub OAuth instead of a service bot | +1 week |
| Real-time webhooks, PR checks, mergeability | +3–5 days |
| Per-project ACL enforcement for private repos | +3–5 days |

Realistic ranges:

- Read-only GitHub → Kestrel MVP: **1–1.5 weeks**.
- Add MonoFS-native MRs: **~2 weeks**.
- Bidirectional single pane: **3–4 weeks**.
- Production-hardened with webhooks and ACLs: **4–5 weeks**.

Agent-assisted, the MVP is roughly **2–4 calendar days** if the scope stays
tight.

## 15. Phases

| Phase | Scope | Exit criterion |
|---|---|---|
| **0. Spike** | Link one PR manually; fetch its comments with a one-shot command; no auto-discovery | A real PR thread appears in Kestrel |
| **1. Read-only MVP** | Config-driven repo sync, auto-create/close reviews, issue/review comments, dedupe, anchors, links | Every open PR in configured repos has a live Kestrel thread |
| **2. Native MonoFS MRs** | Add comments/persistence to MonoFS proposals and sync them | Native proposals and GitHub PRs look the same in Kestrel |
| **3. Write-back** | Reply from Kestrel to GitHub; optional decision sync | A user can hold the conversation in Kestrel |
| **4. Production** | Webhooks, checks/mergeability, ACLs, metrics | Real-time and safe for multiple teams |

## 16. Open questions

1. **Auto-create vs link-first:** Create a Kestrel review for every open PR in
   configured repos, or only sync PRs a user explicitly links? Auto-create is
   more automatic but can clutter the board. Recommendation: auto-create behind
   the repo allowlist and auto-close on merge.
2. **Review summaries:** Import a submitted review with a non-empty body as a
   comment, or only as a timeline event? Recommendation: comment with
   `source=github-review`, since the body often carries the decision rationale.
3. **Decisions:** Should a GitHub approval also set the Kestrel review decision?
   Recommendation: no in Phase 1; GitHub approval is evidence, Kestrel records
   the human decision.
4. **Identity:** Map `gh:login` to a Kestrel principal by email, or leave it
   external? Recommendation: leave it external until Kestrel has a user profile
   model.
5. **GitLab:** Add a provider interface now, but implement only GitHub in Phase 1.
6. **Bot filtering:** Default-ignore `[bot]` authors and a configurable list
   (`dependabot[bot]`, `github-actions[bot]`, Copilot). Some teams want bot
   summaries; make it configurable.

## 17. Recommendation

Build Phase 1 only.

- GitHub is already the discussion source for MonoFS-created PRs.
- MonoFS native MRs have no comments and are in-memory, so there is nothing to
  fetch yet.
- Read-only sync delivers the user-visible win: no tab switching.
- Write-back and ACLs are additive and should not block the MVP.

The first implementation slice should be:

1. Schema migration plus `EnsureExternalReview` / `UpsertExternalComment`.
2. GitHub client for one repository.
3. Sync worker with a 60-second interval.
4. Thread UI badges and links.

That slice is enough to prove the model on a real repo before adding more
providers.
