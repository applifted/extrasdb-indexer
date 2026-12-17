# ExtrasDB Indexer Configuration

Configuration loads from an optional YAML file (`--config path/to/config.yaml`, see [`example.config.yaml`](./example.config.yaml)), overlays environment variables, and validates bounds before touching SQLite or network endpoints.

---

## Configuration Schema (`example.config.yaml`)

| Section | Key | Default | Notes |
|---|---|---|---|
| `database` | `path` | `./data/indexer.db` | Local SQLite database file path. Pure-Go `modernc.org/sqlite` opens with `WAL`, `foreign_keys=ON`, `cache_size=-4000` (4 MB cache cap). |
| `database` | `busy_timeout_ms` | `5000` | SQLite lock wait timeout in milliseconds. |
| `logging` | `level` | `info` | `debug`, `info`, `warn`, `error`. |
| `logging` | `format` | `text` | `text` or `json` (`log/slog` with automatic secret/token/Authorization redaction). |
| `extrasdb` | `base_url` | `http://127.0.0.1:8787` | ExtrasDB Worker origin (HTTP for local dev, HTTPS enforced cleanly for non-local writes). |
| `extrasdb` | `token_env` | `EXTRASDB_PRODUCER_TOKEN` | Env var holding bearer token (`works:write`, `candidates:write`, `candidates:read` ONLY). |
| `extrasdb` | `dry_run_default_remote` | `true` | Requires explicit `--execute --confirm-remote` before mutating non-local ExtrasDB deployments. |
| `extrasdb` | `category_policy` | `v1_strict` | `v1_strict` holds extended categories (`behind_the_scenes`, `trailer`, etc.) locally as `deferred_v1`; `map_all_compatible` maps production extras to `breakdown`. |
| `extrasdb` | `request_timeout_seconds` | `15` | Per-HTTP request timeout. |
| `extrasdb` | `max_retries` | `4` | Exponential backoff retry count honoring `Retry-After`. |
| `extrasdb` | `requests_per_second` / `burst` | `2.0` / `4` | Client-side token bucket rate limit matching ExtrasDB Worker `/internal/*` budgets. |
| `catalogue` | `shows_file` | `./shows.example.yaml` | Catalogue YAML path (`auto_expand: false`, initial 10 shows). |
| `catalogue` | `initial_limit` | `10` | Maximum shows loaded during initial pilot (`1..10000`). |
| `catalogue` | `metadata_ttl_hours` | `168` | Cache TTL for show/episode metadata (`7` days). |
| `providers.fixture` | `enabled` | `true` | Offline deterministic pilot dataset (`testdata/pilot/pilot_candidates.jsonl`). |
| `providers.jsonl` | `enabled` / `files` | `true` / `[]` | Independently authored JSONL link files / authorized feeds. |
| `providers.tmdb` | `enabled` | `false` | Live TMDB v3 adapter (disabled by default; requires `TMDB_API_KEY` + attribution compliance). |
| `providers.youtube` | `live_enabled` | `false` | Live YouTube Data API v3 channel uploads adapter (disabled by default; requires `YOUTUBE_API_KEY`). |
| `providers.youtube` | `targeted_search_enabled` | `false` | Show-specific YouTube `search.list` discovery (disabled by default due to isolated ~100/day search quota). |
| `providers.youtube` | `non_authorized_ttl_hours` | `720` | Hard cap `1..720` hours (`<= 30` calendar days per YouTube Developer Policy III.E.4). |
| `thresholds` | `high_confidence` | `0.95` | Composite score `>= 0.95` marks `high_confidence` candidate. |
| `thresholds` | `manual_review` | `0.75` | Scores `[0.75, 0.95)` require human review; `< 0.75` marked `unresolved`. |
| `pipeline` | `batch_size` | `250` | Cursor-streamed SQLite batch size (`1..10000`). |
| `pipeline` | `worker_concurrency` | `4` | Bounded concurrent workers (`1..64`). |
| `serve` | `interval_minutes` / `listen_addr` | `60` / `127.0.0.1:8090` | Daemon sweep interval & `/healthz` + `/webhooks/youtube` bind address. |
| `serve` | `submit_dry_run_only` | `true` | Keeps background daemon submissions strictly dry-run unless explicitly disabled. |
| `ai` | `provider` | `none` | Optional post-deterministic interface (`none`, `gemini`, `openrouter`). App is 100% functional with `none`. |

---

## Environment Variable Overrides

Environment variables override YAML values on startup (never stored in SQLite or logs):

- `EXTRASDB_URL` or `EXTRASDB_INDEXER_EXTRASDB_URL` -> `extrasdb.base_url`
- `EXTRASDB_PRODUCER_TOKEN` -> bearer token (or custom env var via `extrasdb.token_env`)
- `EXTRASDB_INDEXER_DB_PATH` -> `database.path`
- `EXTRASDB_INDEXER_LOG_LEVEL` -> `logging.level`
- `EXTRASDB_INDEXER_LOG_FORMAT` -> `logging.format`
- `EXTRASDB_INDEXER_DRY_RUN_REMOTE` -> `extrasdb.dry_run_default_remote` (`true` / `false`)
- `EXTRASDB_INDEXER_SHOWS_FILE` -> `catalogue.shows_file`
- `EXTRASDB_INDEXER_TMDB_ENABLED` -> `providers.tmdb.enabled`
- `EXTRASDB_INDEXER_YOUTUBE_LIVE_ENABLED` -> `providers.youtube.live_enabled`
- `EXTRASDB_INDEXER_BATCH_SIZE` -> `pipeline.batch_size`
- `EXTRASDB_INDEXER_AI_PROVIDER` -> `ai.provider`
- `TMDB_API_KEY` / `YOUTUBE_API_KEY` / `GEMINI_API_KEY` / `OPENROUTER_API_KEY`
