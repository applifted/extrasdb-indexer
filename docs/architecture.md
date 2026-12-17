# ExtrasDB Indexer Architecture

`extrasdb-indexer` is a standalone, single-binary pure-Go application (`CGO_ENABLED=0`) designed to run cleanly on macOS Apple Silicon, Linux AMD64, and Linux ARM64 (including Raspberry Pi 4), as either a one-shot CLI or a bounded continuous scheduler (`serve`).

---

## System Boundary

| Concern | Owner | Mechanism |
|---|---|---|
| Source discovery, provider adapters, local retention TTLs | `extrasdb-indexer` | `internal/provider` + `discovery_checkpoints` + `api_usage` |
| Deterministic media matching, classification, spoiler caution | `extrasdb-indexer` | `internal/match` (10-stage + `TitleIndex`) & `internal/classify` |
| Local state, retries, quarantine, idempotency checkpoints | `extrasdb-indexer` | `internal/store` (`modernc.org/sqlite` WAL, 4 MB cache cap) |
| Canonical media registry, public API, review, publication | `extras-db` (Cloudflare Worker) | `/internal/v1/*` + D1 (`0000`–`0002` migrations) |

The indexer **never connects directly to Cloudflare D1** and **never holds reviewer/publisher scopes**. The public ExtrasDB service remains 100% available if the indexer is stopped or offline.

---

## Data Flow Pipeline

1. **Catalogue Import & Bootstrap (`internal/catalogue`)**:
   Loads curated work definitions from `shows.yaml` (`auto_expand: false`), validates initial limits, and populates aired-order seasons/episodes, air dates, aliases, and disambiguation flags into `catalogue_items` and `seasons_episodes`.
2. **Discovery (`internal/provider`)**:
   Ingests leads from enabled adapters (`fixture`, `jsonl`, optional `tmdb`, optional `youtube` creator uploads / targeted search / WebSub XML) into `discovered_resources`, keeping raw provider payloads separated from candidate associations and enforcing `metadata_expires_at` (`<= 30` days for YouTube non-authorized data).
3. **10-Stage Deterministic Matching (`internal/match`)**:
   Constructs an in-memory inverted `TitleIndex` over normalized titles/aliases and evaluates resources streamed in small SQLite pages (`ListResourcesAfterID`): Unicode NFKC + diacritic folding, punctuation normalization, candidate retrieval, season/episode parsing (including word numbers, finales, specials, multi-season recaps), episode-title matching, bounded fuzzy comparison, release-year & air-date validation, creator naming patterns, and negative/collision filtering.
4. **Independent Classification & Spoiler Assessment (`internal/classify`)**:
   Assigns one of 15 granular subcategories (`recap`, `breakdown`, `ending_explained`, ..., `teaser`, `other`), reconciles to ExtrasDB v1 categories (`breakdown`, `recap`, `bloopers`) or flags `deferred_v1`, and separately computes `SpoilerSpec` (`through_episode`, `through_season`, `through_movie`, or conservative `unknown` when cross-episode/finale theories/compilation uncertainty exists).
5. **Sync & Safe Submission (`internal/pipeline` + `internal/extrasdb`)**:
   - `sync` pulls `GET /internal/v1/candidates` from ExtrasDB and sets `human_override_locked = 1` on `approved`, `rejected`, `withdrawn`, or `disabled` items so future indexing runs never alter or resurrect human decisions.
   - `submit` skips locked, unresolved, and `deferred_v1` rows, validates via `POST /internal/v1/candidates/validate`, and submits with deterministic `Idempotency-Key` values (`idx-<sha256_24>`) — requiring `--execute --confirm-remote` for non-local targets.
   - Transient failures (`429`, `503`, timeouts) enter `failed_operations` with exponential jitter backoff; permanent `4xx` errors quarantine cleanly.

---

## Memory & Concurrency Discipline

- **Single SQLite pool (`SetMaxOpenConns(1)`) + WAL + `cache_size = -4000`**: Eliminates writer lock contention while keeping resident SQLite cache <= 4 MB.
- **Cursor-streamed batches**: Matching, submission, and CSV export iterate strictly with `WHERE id > ? ORDER BY id ASC LIMIT batch_size`, never materializing 100k candidate sets in heap.
- **Bounded concurrency + token bucket limiters**: Upstream TMDB, YouTube, and ExtrasDB calls share `httpx.RateLimiter` instances and handle `429 Retry-After`.
