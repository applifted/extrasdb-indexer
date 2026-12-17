# Agent Guide (`extrasdb-indexer`)

`extrasdb-indexer` is a pure-Go (`CGO_ENABLED=0`) CLI and scheduler that discovers supplementary video links for movies and TV shows, matches and classifies them deterministically, and submits candidates to ExtrasDB over HTTP.

## Quick Verification Commands

Run these before finishing any code change:

```bash
gofmt -l .
go vet ./...
go test -race ./...
make cross-build && rm -rf dist
```

Other useful offline checks (no API keys required):

```bash
make build
./bin/extrasdb-indexer eval --dataset ./testdata/eval/labelled_dataset.json
./bin/extrasdb-indexer bench --shows 50 --episodes 2500 --candidates 3000
```

## Architecture Invariants

1. **HTTP-only integration**: Never connect directly to ExtrasDB D1. Communicate strictly via [internal/extrasdb/client.go](internal/extrasdb/client.go) using `producer` bearer scopes (`works:write`, `candidates:write`, `candidates:read`). Enforce `https://` on all non-local ExtrasDB URLs.
2. **Minimal dependencies**: Standard library first plus `modernc.org/sqlite` (pure-Go SQLite) and `gopkg.in/yaml.v3`. Avoid CGo or heavy frameworks.
3. **Never overwrite human review**: `human_override_locked=1` rows synced from ExtrasDB (`approved`, `rejected`, `withdrawn`, or disabled resources) must never be modified by `match --reprocess`, `submit`, or `retry-failed`.
4. **Dry-run safe defaults**: Remote `submit` defaults to `POST /internal/v1/candidates/validate` (`--dry-run`) unless `--execute --confirm-remote` is passed.
5. **Secret & provider-policy safety**: Redact secrets in [internal/logging/logging.go](internal/logging/logging.go) and CLI stderr; keep YouTube Non-Authorized metadata TTL `<= 720h`; exclude raw provider descriptions/blobs from exports in [internal/report/report.go](internal/report/report.go).

## Codebase Map (Where to Edit)

- CLI routing & flags: [cmd/extrasdb-indexer/main.go](cmd/extrasdb-indexer/main.go), [internal/cli/cli.go](internal/cli/cli.go)
- Config & env overrides: [internal/config/config.go](internal/config/config.go)
- Domain models & 15 subcategories: [internal/domain/types.go](internal/domain/types.go)
- SQLite schema & queries: [internal/store/migrations/0001_initial.sql](internal/store/migrations/0001_initial.sql), [internal/store/store.go](internal/store/store.go)
- Catalogue YAML import/export & bootstrap: [internal/catalogue/catalogue.go](internal/catalogue/catalogue.go)
- Provider clients (TMDB, YouTube/WebSub, JSONL, fixtures): [internal/provider/](internal/provider/)
- Deterministic matching (10-stage pipeline): [internal/match/](internal/match/)
- Classification & spoiler boundary rules: [internal/classify/](internal/classify/)
- ExtrasDB HTTP client & payload builder: [internal/extrasdb/client.go](internal/extrasdb/client.go)
- Orchestration (`match`, `submit`, `sync`, `retry-failed`, `serve`): [internal/pipeline/](internal/pipeline/)
- Evaluation & synthetic 100k benchmarks: [internal/eval/eval.go](internal/eval/eval.go), [internal/bench/](internal/bench/)

See [docs/](docs/) for architecture, configuration, integration contracts, provider policies, and measured evaluation benchmarks, and [llms.txt](./llms.txt) for a machine-readable index.
