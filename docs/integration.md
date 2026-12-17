# ExtrasDB ↔ ExtrasDB Indexer Integration Guide

`extrasdb-indexer` and `extras-db` are separate repositories that communicate strictly over HTTP via ExtrasDB's versioned `/internal/v1/*` API. The indexer never connects directly to Cloudflare D1 and never holds reviewer or administrative permissions.

---

## API Contract & Least-Privilege Credentials

ExtrasDB Schema v2 (`migrations/0002_indexer_integration.sql` in sibling repo `/Users/sajjad/Personal/extras-db`) adds producer read/dry-run inspection and optional ingestion metadata while preserving 100% compatibility with v1 public and curator workflows.

### Producer Token Scopes

| Role / Binding | Permitted Scopes | Prohibited Scopes |
|---|---|---|
| `PRODUCER_TOKENS` (used by `extrasdb-indexer`) | `works:write`, `candidates:write`, `candidates:read` | `mappings:read`, `mappings:review`, `resources:manage`, `export:read`, `health:read` |

### Endpoints Called by `extrasdb-indexer`

1. `GET /healthz` — Public liveness probe used by `doctor` and connectivity checks.
2. `GET /internal/v1/works/tmdb/{kind}/{id}` (`candidates:read`) — Checks whether a TMDB TV/Movie ID is already registered.
3. `POST /internal/v1/works` (`works:write`) — Idempotently registers a canonical TMDB work.
4. `POST /internal/v1/candidates/validate` (`candidates:write`) — Zero-write server dry-run returning `would_outcome` (`create` | `existing` | `unmatched_work` | `resource_disabled`) without requiring `Idempotency-Key`.
5. `POST /internal/v1/candidates` (`candidates:write`) — Idempotently submits a proposed mapping (`Idempotency-Key: idx-<sha256_24>`), optionally persisting internal `subcategory`, `confidence`, and `signals` (up to 25 strings) on `mappings` without exposing them on public `/v1/tmdb/*` responses.
6. `GET /internal/v1/candidates?provider=tmdb&kind={tv|movie}&id={tmdbId}&limit=...&cursor=...` (`candidates:read`) — Cursor-paginated producer status listing (`review_state`, `version`, `resource.availability`) used by `sync` to detect human approvals, rejections, withdrawals, and disabled resources.
7. `GET /internal/v1/candidates/{id}` (`candidates:read`) — Single candidate status lookup.

### Schema Parity Testing

- Canonical JSON Schema copied at [`testdata/contracts/candidate.v1.schema.json`](./testdata/contracts/candidate.v1.schema.json) mirrors `/Users/sajjad/Personal/extras-db/contracts/candidate.v1.schema.json`.
- `internal/extrasdb/contract_test.go` asserts every serialized payload matches required properties, enum bounds, URL canonicalization, `<= 32 KiB` size limit, `additionalProperties: false`, and zero unauthorized publication flags (`review_state`, `publish`, `export_eligible`).

---

## Running Both Repositories Together Locally

1. **Terminal 1 — Start ExtrasDB Worker (`/Users/sajjad/Personal/extras-db`)**:
   ```sh
   cd /Users/sajjad/Personal/extras-db
   npm install
   npm run setup            # applies migrations 0000..0002 to local D1 & ensures .dev.vars
   npm run dev              # starts Worker at http://127.0.0.1:8787
   ```
   Ensure `.dev.vars` includes `"candidates:read"` alongside `"works:write"` and `"candidates:write"` in `PRODUCER_TOKENS` (already updated in `.dev.vars.example`).

2. **Terminal 2 — Run `extrasdb-indexer` (`/Users/sajjad/Personal/extrasdb-indexer`)**:
   ```sh
   cd /Users/sajjad/Personal/extrasdb-indexer
   export EXTRASDB_URL="http://127.0.0.1:8787"
   export EXTRASDB_PRODUCER_TOKEN="dev-producer-token-001"

   go run ./cmd/extrasdb-indexer init
   go run ./cmd/extrasdb-indexer doctor
   go run ./cmd/extrasdb-indexer catalogue import shows.example.yaml
   go run ./cmd/extrasdb-indexer bootstrap --limit 10
   go run ./cmd/extrasdb-indexer discover --provider fixture
   go run ./cmd/extrasdb-indexer match
   go run ./cmd/extrasdb-indexer classify
   go run ./cmd/extrasdb-indexer submit --dry-run
   go run ./cmd/extrasdb-indexer submit --execute
   ```

3. **Review, Publish, or Reject in ExtrasDB (`scripts/curator.ts`)**:
   ```sh
   cd /Users/sajjad/Personal/extras-db
   export EXTRAS_REVIEWER_TOKEN="dev-reviewer-token-001"
   npm run curator -- reviews pending --limit 20
   npm run curator -- reviews approve --id <map_id> --version 1 --reason "Verified pilot link"
   ```

4. **Sync Reviewer Decisions Back Into Indexer**:
   ```sh
   cd /Users/sajjad/Personal/extrasdb-indexer
   go run ./cmd/extrasdb-indexer sync
   go run ./cmd/extrasdb-indexer status
   ```
   Any mapping marked `approved`, `rejected`, or `withdrawn` remotely (or referencing a `disabled` resource) becomes `human_override_locked = 1` locally and is never overwritten or re-submitted by future matching runs.

---

## Deploying Integrated Updates to Cloudflare (Explicit Authorisation Required)

Before running `extrasdb-indexer` against remote `staging` or `production`:
1. Apply `migrations/0002_indexer_integration.sql` (`npm run db:migrate:staging` / `npm run db:migrate:prod`) and deploy the updated `extras-db` Worker (`EXPECTED_SCHEMA_VERSION="2"`).
2. Rotate/update `PRODUCER_TOKENS` in Cloudflare Worker secrets to include `"candidates:read"`.
3. Keep `dry_run_default_remote: true` and supply `--execute --confirm-remote` only after verifying `--dry-run` output cleanly.
