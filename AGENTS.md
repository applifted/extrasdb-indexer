# ExtrasDB Indexer

`extrasdb-indexer` is a standalone, single-binary Go application that discovers supplementary media resources (recaps, breakdowns, ending explanations, bloopers, featurettes, etc.), matches and classifies them deterministically, and submits candidate associations to ExtrasDB exclusively over its authenticated HTTP API.

## Architecture & Boundaries

- Never connect directly to ExtrasDB's production or local D1 database. Communicate strictly via ExtrasDB `/internal/v1/*` HTTP endpoints using least-privilege `producer` credentials (`works:write`, `candidates:write`, `candidates:read`).
- Keep direct Go dependencies minimal: standard library first, plus `modernc.org/sqlite` (pure-Go SQLite) and `gopkg.in/yaml.v3`.
- Separate provider-managed metadata (subject to retention/refresh TTLs, e.g. 30 calendar days for YouTube Non-Authorized Data) from independently authored associations. Never export restricted provider fields.
- Never publish or approve associations automatically during the pilot, and never overwrite `human_override_locked` decisions synced from ExtrasDB (`approved`, `rejected`, `withdrawn`).
- Keep restricted live discovery disabled by default; develop and test deterministically using offline fixtures and mocks when credentials are absent.
- Do not exceed the configured 10-show initial pilot without explicit operator review of `EVALUATION.md` and `pilot-report`.

## Verify Before Finishing

- Run `gofmt -l .`, `go vet ./...`, and `go test -race ./...`.
- Verify cross-platform `CGO_ENABLED=0` builds for `darwin/arm64`, `linux/amd64`, and `linux/arm64`.
- Update `PROGRESS.md` after each milestone with exact commands, observed results, and next steps.
