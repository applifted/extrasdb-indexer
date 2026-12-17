# extrasdb-indexer

`extrasdb-indexer` is a standalone, single-binary pure-Go application (`CGO_ENABLED=0`) that discovers supplementary videos (recaps, breakdowns, ending explanations, bloopers, behind-the-scenes clips, interviews, and trailers), deterministically matches and classifies them against a curated show catalogue, and synchronizes candidate associations to [ExtrasDB](../extras-db) exclusively over its authenticated HTTP API.

> [!NOTE]
> Live TMDB and YouTube API discovery remain **disabled by default** until API credentials and compliance sign-off are configured. All offline development, tests, labelled evaluation, and local ExtrasDB integration run end-to-end without credentials or network access.

## Key Properties

- **Single binary & pure-Go SQLite**: Zero CGo (`modernc.org/sqlite` + `gopkg.in/yaml.v3` only); builds statically for macOS Apple Silicon, Linux AMD64, and Linux ARM64 (Raspberry Pi 4).
- **Strict HTTP-only integration**: Never connects directly to ExtrasDB D1. Uses least-privilege `producer` bearer tokens (`works:write`, `candidates:write`, `candidates:read`) and can never auto-publish or approve candidates.
- **Deterministic matching before AI**: 10-stage normalization, token/3-gram indexing, multi-format episode parsing, air-date checks, creator rules, and negative/remake/reaction filters with explainable matching signals and conservative spoiler boundaries (`NoopClassifier` by default, optional `AIClassifier` hook).
- **Dry-run default & human-lock safety**: Remote submissions default to `dry-run` (`POST /internal/v1/candidates/validate`), repeat live submissions are idempotent (`Idempotency-Key`), and synced human decisions (`approved`, `rejected`, `withdrawn`, disabled resources) lock locally (`human_override_locked = 1`).
- **Provider retention boundaries**: Tracks per-source permission basis, supports offline fixtures/JSONL/WebSub feeds, caps YouTube Non-Authorized metadata TTL at 30 days (`prune-expired`), and excludes restricted raw API fields from CSV/Markdown reports.

## Quick Start (Local Development + Local ExtrasDB)

### 1. Start Local ExtrasDB

In the sibling `extras-db` repository:

```bash
cd ../extras-db
npm run setup        # creates .dev.vars + runs D1 local migrations (v2)
npm run dev          # serves local ExtrasDB Worker at http://127.0.0.1:8787
```

Read the local producer token from `.dev.vars` (default local dev token is `dev-producer-token-001`) and export it:

```bash
export EXTRASDB_PRODUCER_TOKEN="dev-producer-token-001"
```

### 2. Build & Run the Offline-to-Local Pilot Pipeline

```bash
cd ../extrasdb-indexer
make build
cp example.config.yaml config.yaml   # optional; defaults work locally too

./bin/extrasdb-indexer init
./bin/extrasdb-indexer doctor
./bin/extrasdb-indexer catalogue import shows.example.yaml
./bin/extrasdb-indexer bootstrap --limit 10
./bin/extrasdb-indexer discover --provider fixture
./bin/extrasdb-indexer discover --provider tmdb
./bin/extrasdb-indexer match
./bin/extrasdb-indexer review --bucket all
./bin/extrasdb-indexer submit --dry-run
./bin/extrasdb-indexer submit --execute --register-works
./bin/extrasdb-indexer sync
./bin/extrasdb-indexer report --out-dir ./reports
```

Open `./reports/pilot-report.md`, `./reports/pilot-report.json`, and `./reports/review-candidates.csv` to inspect per-show coverage and manual-review candidates (excluding restricted raw provider metadata).

## CLI Commands

| Command | Purpose |
| --- | --- |
| `init` | Initialize SQLite WAL database (`PRAGMA cache_size=-4000`) & starter config |
| `doctor` | Check SQLite, shows file, redacted credentials, and ExtrasDB `/healthz` |
| `catalogue import <file>` | Import curated shows YAML respecting `catalogue.initial_limit` |
| `bootstrap [--limit N]` | Resolve season/episode catalogue via live TMDB or offline fixture |
| `discover` | Ingest leads (`--provider fixture\|jsonl\|tmdb\|youtube`, `--channel`) |
| `match` / `classify` | Stream un-locked resources through matcher, classifier, and spoiler engine |
| `review` | Print candidates filtered by bucket (`high_confidence\|manual_review\|unresolved\|all`) |
| `submit` | Dry-run validate (default) or live submit (`--execute`, `--confirm-remote` if non-local) |
| `sync` | Poll ExtrasDB `GET /internal/v1/candidates` and lock human review states |
| `status` | Print local table counts and job/failure telemetry |
| `report` | Generate terminal summary, Markdown, JSON, and policy-safe review CSV |
| `retry-failed` | Retry unquarantined transient failures honoring `Retry-After` |
| `serve` | Run periodic maintenance ticker, `/healthz`, and `/webhooks/youtube` WebSub |
| `eval` | Measure precision, recall, category, and spoiler accuracy on labelled data |
| `prune-expired` | Redact expired third-party metadata per provider retention TTLs |
| `bench` | Run synthetic large-scale throughput and memory benchmark |
| `version` | Print binary version |

All commands accept global `--config <path>`, `--json`, and `--log-level <debug|info|warn|error>`.

## Docker & Raspberry Pi / Mac mini Deployment

```bash
# Multi-arch static builds
make cross-build
# Produces dist/extrasdb-indexer-{darwin-arm64,linux-amd64,linux-arm64}

# Or container run
docker compose up --build
```

## Documentation

- [ARCHITECTURE.md](./ARCHITECTURE.md) — package boundaries, SQLite schema, streaming pipeline, memory discipline
- [CONFIGURATION.md](./CONFIGURATION.md) — YAML schema, environment variable overrides, thresholds, rate limits
- [INTEGRATION.md](./INTEGRATION.md) — ExtrasDB v2 HTTP contract, scopes, idempotency, dry-run validation, sync locks
- [PROVIDER-POLICIES.md](./PROVIDER-POLICIES.md) — TMDB & YouTube terms, quota buckets, 30-day retention & export rules
- [EVALUATION.md](./EVALUATION.md) — measured 125-case labelled evaluation, 10-show local pilot run, 100k scale & RSS results
- [PROGRESS.md](./PROGRESS.md) — milestone history, verification ledger, and readiness assessment
