# Kestrel

> **Strata's human decision layer.** Issues, conversations, and reviews with the
> platform evidence attached.

Kestrel is an issue tracker, a unified review board, and a work-item
conversation system. It is tightly integrated with Strata — MonoFS, Guardian,
Doctor, and the Agent — and it runs as a self-contained single binary with
SQLite when you do not use Strata at all.

See [`docs/spec.md`](docs/spec.md) for the product and architecture
specification.

## Status

Milestone 0: working vertical slice.

- Go HTTP service, embedded React UI, SQLite persistence.
- Projects, issues, reviews, comments, links, events.
- Unified review model: `code`, `deploy`, `incident`, `design` with votes,
  checks, and decisions.
- Inbox: assigned issues, open reviews, failing checks, recent activity.
- Optional append-only NDJSON ledger plus Markdown projections for MonoFS, Git,
  or a plain directory.
- Dev, static-token, and OIDC browser login (Authentik-compatible).
- Docker and Guardian partition manifests.

## Quick start

```bash
make build          # builds the UI, then the Go binary at bin/kestrel
KESTREL_LEDGER_DIR=./ledger ./bin/kestrel
```

Open <http://localhost:8080>.

Default auth mode is `dev`: the app trusts the `X-Kestrel-Principal` header and
falls back to `dev`. The UI exposes a small "as" field in the top bar. Never
expose dev auth publicly.

From Docker:

```bash
docker build -t kestrel:dev .
docker run --rm -p 8080:8080 -v kestrel-data:/data kestrel:dev
```

## Development

Requirements: Go 1.26+, Node 22+.

```bash
# terminal 1
KESTREL_LEDGER_DIR=./ledger go run ./cmd/kestrel

# terminal 2
cd web && npm install && npm run dev
```

Vite proxies `/api` and `/healthz` to `localhost:8080`.

Useful commands:

```bash
make test       # go test ./...
make coverage   # tests + 90% Tier A coverage gate
make lint       # go vet ./...
make web        # build the React app into internal/web/dist
make build      # web + Go binary
```

## Testing and coverage

Kestrel follows the Strata Tier A bar: every core package must stay at
**90% statement coverage or higher**. The policy lives in
[`scripts/coverage_policy.json`](scripts/coverage_policy.json) and the gate is
[`scripts/coverage_gate.py`](scripts/coverage_gate.py).

```bash
make coverage
```

This runs `go test ./... -coverpkg=./... -covermode=atomic` and fails if any of
these drop below 90%:

```text
internal/api            internal/auth          internal/config
internal/domain         internal/ledger        internal/ledger/file
internal/service        internal/store/sqlite  internal/web
```

`cmd/*`, `internal/buildinfo`, and interface-only packages are excluded, matching
the Strata policy. GitHub Actions runs the same gate on every push and PR.

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `KESTREL_LISTEN` | `:8080` | HTTP listen address |
| `KESTREL_DB` | `./kestrel.db` | SQLite path |
| `KESTREL_LEDGER_DIR` | empty | Ledger/mirror root; empty disables |
| `KESTREL_LEDGER_REQUIRED` | `false` | Fail mutations if the ledger write fails |
| `KESTREL_AUTH_MODE` | `dev` | `dev`, `token`, or `oidc` (see spec for OIDC vars) |
| `KESTREL_TOKEN` | empty | Static bearer token for `token` mode |
| `KESTREL_API_TOKEN` | empty | Optional machine token accepted as `Authorization: Bearer` in any auth mode (e.g. Doctor Sentinel) |
| `KESTREL_PUBLIC_URL` | empty | External URL for links/webhooks |
| `KESTREL_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `STRATA_TLS_MODE` | `off` | `off`, `optional`, `required` (`internal/tlsconfig` shared Strata TLS contract) |
| `STRATA_TLS_PQC` | `preferred` | `off`, `preferred`, `required` — enforces TLS 1.3 with hybrid ML-KEM (`X25519MLKEM768`, `SecP256r1MLKEM768`, `SecP384r1MLKEM1024`) on the HTTP listener and on-call client |

### Doctor Sentinel integration

Doctor files non-critical alerts as Kestrel issues and only pages on-call for
critical alerts. Set a machine token on both sides:

```bash
# Kestrel (works alongside OIDC browser login)
KESTREL_API_TOKEN=<shared-machine-token>

# Doctor Sentinel
DOCTOR_SENTINEL_KESTREL_URL=http://k8s-svc-compute-k8s-main-kestrel-kestrel-kestrel.kestrel.svc.cluster.local:8080
DOCTOR_SENTINEL_KESTREL_TOKEN=<shared-machine-token>
DOCTOR_SENTINEL_KESTREL_PROJECT=ops
```

Create the target project once (`POST /api/v1/projects`). Doctor sends open and
firing events; resolved events are not written back to the issue.


## API

The API is JSON under `/api/v1`. See the full surface in
[`docs/spec.md`](docs/spec.md#9-api-surface-v1).

```bash
curl -s localhost:8080/api/v1/projects \
  -H 'X-Kestrel-Principal: alice'

curl -s -X POST localhost:8080/api/v1/projects \
  -H 'X-Kestrel-Principal: alice' -H 'Content-Type: application/json' \
  -d '{"key":"kes","name":"Kestrel"}'

curl -s -X POST localhost:8080/api/v1/projects/kes/reviews \
  -H 'X-Kestrel-Principal: alice' -H 'Content-Type: application/json' \
  -d '{"title":"Rollback payments","reviewKind":"deploy",
       "subjectRef":"guardian://prod/payments","risk":"high"}'

curl -s -X POST localhost:8080/api/v1/reviews/kes-2/decision \
  -H 'X-Kestrel-Principal: alice' -H 'Content-Type: application/json' \
  -d '{"decision":"approve","comment":"blast radius is acceptable"}'
```

References are project-scoped and unique across issues and reviews:
`kes-1`, `kes-2`, and so on.

## Ledger

Set `KESTREL_LEDGER_DIR` to a local directory, a Git repo, or a MonoFS mount:

```text
<ledger>/
  events/2026-12-06.ndjson
  projects/kes/issues/1.md
  projects/kes/reviews/2.md
```

The SQLite database remains the live source of truth. The ledger is a durable,
human-readable audit and integration surface. In Strata, point it at a path
managed by MonoFS.

## Strata deployment

The repository **is** the deployment contract. It contains:

```text
.guardian/config.yaml
guardian/partitions/kestrel/
  config.yaml
  intents/images.yaml       # ImageBuild from /.repos/github.com/radryc/kestrel
  intents/kestrel.yaml      # Volume + Compute + Probe
  payloads/kestrel.k8s.yaml # lb-edge service annotations
```

When the repository is injected into MonoFS at the display path
`github.com/radryc/kestrel`, Guardian's repo-import loop discovers
`/.repos/github.com/radryc/kestrel/guardian/partitions`, imports it to
`/partitions/kestrel`, and auto-deploys it (`autoDeployOnIngest` defaults to
true). No bootstrap step and no `stratatools` partition are involved.

The flow is:

```text
inject repo into MonoFS
  → Guardian discovers guardian/partitions/kestrel
  → repo import writes /partitions/kestrel
  → images intent builds the kestrel image from the repo commit
  → kestrel Compute + 5 Gi volume are applied
  → Service annotations register the backend with lb-edge on :8083
```

The auto-deployed partition uses **OIDC** with the existing Strata Authentik
`monofs` provider. Sign in as `akadmin` / `password` (email
`admin@example.com`); the registered redirect URI is
`http://localhost:8083/auth/callback`. The `access` policy grants
`admin@example.com` the `kestrel` partition, so it also appears in
Guardian/Doctor for that user.

Standalone runs still default to `dev` auth. Use `token` or `oidc` in
production.

### lb-edge

`payloads/kestrel.k8s.yaml` sets:

```yaml
serviceAnnotations:
  guardian.intent/expose: "true"
  guardian.intent/service-name: kestrel-edge
  guardian.intent/external-port: "8083"
```

lb-edge's k8s-agent watches Endpoints for these annotations and registers the
Kestrel service on the shared listener. Reach it at
`http://localhost:8083` when the local lb-edge port-forward is active.

On WSL with the browser running on Windows, bind the forward on all
interfaces so Windows `localhost` reaches it:

```bash
kubectl -n lb-edge port-forward --address 0.0.0.0 \
  svc/monofs-external 8083:8083
```

### Direct port-forward

```bash
kubectl -n kestrel port-forward \
  svc/k8s-svc-compute-k8s-main-kestrel-kestrel-kestrel 8083:8080
```

## Repository layout

```text
cmd/kestrel/                 entrypoint and graceful shutdown
internal/api/                HTTP routes, JSON, auth middleware
internal/auth/               dev and static-token principals
internal/domain/             core types
internal/service/            use cases, events, validation
internal/store/sqlite/       schema, queries, Store implementation
internal/ledger/file/        NDJSON + Markdown mirror
internal/web/                embedded SPA (built from web/)
web/                         React + TypeScript + Vite
guardian/partitions/kestrel/ Guardian deployment contract
docs/spec.md                 product and architecture spec
```

## Design notes

- **One primitive.** Issues and reviews share the work-item table, timeline,
  comments, links, and inbox. Notifications and search can be implemented once.
- **Reviews are unified from day one.** Code, deploy, incident, and design
  reviews use the same decision, vote, and check model.
- **Threads before channels.** Conversation stays attached to work; slack-style
  channels are a later opt-in.
- **Links are not permissions.** When the evidence drawer lands, every fetch
  must be authorized as the viewer.
- **Standalone first.** SQLite and a no-op ledger are the default. Strata
  integrations are adapters, not dependencies.

## Roadmap

Next: MonoFS merge-request ingestion, Guardian blast radius and deploy approval
records, Doctor evidence drawer, Strata access-bundle scopes, Agent tools/MCP, and
optional channels.

## License

Apache-2.0.
