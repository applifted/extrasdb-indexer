# ExtrasDB Indexer Progress

## Current Status
- **Active Milestone**: Milestone 2 (Standalone Go repository scaffolded).
- **Target**: Standalone pure-Go binary (`CGO_ENABLED=0`) integrating over HTTP with sibling repo `/Users/sajjad/Personal/extras-db` (schema v2).

## Milestone Log
- **Milestone 1 (ExtrasDB `/Users/sajjad/Personal/extras-db`, `bd91312`)**: Completed schema v2 migration (`0002_indexer_integration.sql`), `candidates:read` producer scope, optional ingestion metadata (`subcategory`, `confidence`, `signals`), `GET /internal/v1/works/tmdb/:kind/:id`, `POST /internal/v1/candidates/validate`, `GET /internal/v1/candidates`, and `GET /internal/v1/candidates/:id` (`70/70` tests passing locally).
- **Milestone 2 (Scaffold)**: Initialized `/Users/sajjad/Personal/extrasdb-indexer`, configured `go.mod` (`modernc.org/sqlite`, `gopkg.in/yaml.v3`), directory structure, `Makefile`, `Dockerfile`, `compose.yaml`, `.github/workflows/ci.yml`, `example.config.yaml`, `shows.example.yaml`, `.env.example`.
