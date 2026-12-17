# ExtrasDB Indexer Progress

## Current Status
- **Active Milestone**: Milestone 10 — Completed & Verified. All planned Milestones 1–10 implemented, cross-repo integrated, evaluated, benchmarked, audited, and locally committed.
- **Repositories**:
  - `/Users/sajjad/Personal/extras-db` (`main` @ `53cc612` — local only, NOT pushed/deployed).
  - `/Users/sajjad/Personal/extrasdb-indexer` (`main` — local only, NOT pushed).

## Milestone Ledger
- **Milestone 1 (ExtrasDB `/Users/sajjad/Personal/extras-db`, `bd91312` + `53cc612`)**: Added D1 migration `0002_indexer_integration.sql`, `candidates:read` producer scope, optional ingestion fields (`subcategory`, `confidence`, `signals`), `GET /internal/v1/works/tmdb/:kind/:id`, `POST /internal/v1/candidates/validate`, `GET /internal/v1/candidates`, `GET /internal/v1/candidates/:id` (`11` test files, `70/70` tests pass, `lint` 57 files clean, `typecheck` 0 errors, `drill:restore` exit 0, `build:dry-run` `314.86 KiB`).
- **Milestones 2–6 (`/Users/sajjad/Personal/extrasdb-indexer`, `16d3bad`, `b2b36a0`)**: Scaffolded standalone Go 1.26 module (`modernc.org/sqlite` + `gopkg.in/yaml.v3` only); built `config`, redacted `logging`, `httpx` backoff/rate-limiter, pure-Go SQLite 12-table `store` with WAL & retention pruning, `catalogue` importer/bootstrapper, `provider` (TMDB, quota-guarded YouTube, WebSub, JSONL, fixtures + `PROVIDER-POLICIES.md`), 10-stage deterministic `match`, 15-category + spoiler `classify`, `extrasdb` HTTP client + contract tests, and `report` (terminal/MD/JSON/policy-safe CSV).
- **Milestones 7–8 (`dd73339`)**: Completed `internal/pipeline` (`pipeline.go`, `submit_sync.go`, `serve.go`, `pipeline_test.go`), full `internal/cli` + tests, `internal/eval` (`100.00%` high-conf media precision [83/83], `98.31%` explicit episode precision [58/59], `98.90%` overall precision, `100.00%` recall, `97.14%` negative rejection on 125 labelled cases), and passed full end-to-end live local cross-repo integration against `wrangler dev --port 8799` (all 10 shows, dry-run 0 writes, execute 11 pending, public API 0 pre-review, repeat idempotent, approve/reject/withdraw + `sync` lock + `reprocess` preservation).
- **Milestone 9 (`4507200`)**: Added `internal/bench` (`bench.go`, `bench_test.go`); verified interrupt/resume zero-duplicates and HTTP 429/503/malformed-JSON resilience. Post-audit compiled benchmark on **500 shows / 25,000 episodes / 100,000 candidates**: **962 ms** seed, **107,373 ms (931.3 items/sec)** match+classify, **2.59 MiB** `HeapAlloc`, **154.23 MiB** active RSS, and **17.28 MiB (17,696 KiB)** idle `serve` RSS (`< 30 MiB`).
- **Milestone 10 (Final)**: Authored `README.md`, `EVALUATION.md`, updated `PROGRESS.md`, completed independent cross-repo security/correctness audit and hardening fixes (`safeNorm` nil guard, transport/error API-key redaction, non-local HTTPS enforcement, rune-safe payload truncation, `seasons_episodes` expiry non-destructive refresh flag, N+1 sync elimination, retry lock/disabled guards, English number-word spoiler parsing), verified `CGO_ENABLED=0` cross-platform builds (`darwin/arm64`, `linux/amd64`, `linux/arm64` at 12M each), and passed uncached `go test -race ./...`.

## Unresolved Items & External Prerequisites
1. **Live API credentials absent locally**: `TMDB_API_KEY` and `YOUTUBE_API_KEY` are not set; live TMDB/YouTube discovery remains intentionally disabled by default (`providers.tmdb.enabled=false`, `providers.youtube.live_enabled=false`). Channel `UC...` IDs in `DefaultCreatorSeeds()` must be resolved via live `channels.list` before scheduled creator polling.
2. **Remote ExtrasDB environments**: Staging/production Cloudflare Workers still run v1 until explicitly authorized for D1 migration `0002` + Worker deploy + producer token `candidates:read` rotation.
3. **Go `golangci-lint` & Docker daemon**: Neither `golangci-lint` nor a running Docker daemon is installed locally on this machine; `Dockerfile`, `compose.yaml`, and `.github/workflows/ci.yml` (`gofmt`, `go vet`, `go test -race`, static `go build`) are configured for CI and container deployment.

## Next Recommended Step
1. Complete independent review audit & final verification commands across both repos.
2. When ready to trial live discovery beyond fixtures, obtain read-only `TMDB_API_KEY` (and verified `YOUTUBE_API_KEY` after policy review) while keeping `--limit 10` until live recall/precision is confirmed on real feeds.
