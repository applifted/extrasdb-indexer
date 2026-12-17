# ExtrasDB Indexer Architecture

`extrasdb-indexer` is a standalone, single-binary pure-Go application (`CGO_ENABLED=0`) designed to run cleanly on macOS Apple Silicon, Linux AMD64, and Linux ARM64 (including Raspberry Pi 4), as either a one-shot CLI or a bounded continuous scheduler (`serve`).

---

## System Boundary

| Concern | Owner | Mechanism |
|---|---|---|
| Source discovery, provider adapters, local retention TTLs | `extrasdb-indexer` | `internal/provider` + `discovery_checkpoints` + `api_usage` |
| Matching v2 (ambiguity, syntax, multi-candidate, gated AI), classification & spoilers | `extrasdb-indexer` | `internal/match` (`TitleIndex`, `ambiguity.go`, `syntax.go`, `ai.go`) & `internal/classify` |
| Local state, retries, quarantine, locked human overrides, idempotency | `extrasdb-indexer` | `internal/store` (`modernc.org/sqlite` WAL, 4 MB cache cap, migrations `0001`–`0002`) |
| Canonical media registry, public API, review, publication | `extras-db` (Cloudflare Worker) | `/internal/v1/*` + D1 (`0000`–`0002` migrations) |

The indexer **never connects directly to Cloudflare D1** and **never holds reviewer/publisher scopes**. The public ExtrasDB service remains 100% available if the indexer is stopped or offline.

---

## Data Flow Pipeline

1. **Catalogue Import & Bootstrap (`internal/catalogue`)**:
   Loads curated work definitions from `shows.yaml` (`auto_expand: false`), validates initial limits, and populates aired-order seasons/episodes, air dates, aliases, overview/context keywords, and disambiguation flags into `catalogue_items` and `seasons_episodes`.
2. **Discovery (`internal/provider`)**:
   Ingests leads from enabled adapters (`fixture`, `jsonl`, optional `tmdb`, optional `youtube` creator uploads / targeted search / WebSub XML) into `discovered_resources`, keeping raw provider payloads separated from candidate associations and enforcing `metadata_expires_at` (`<= 30` days for YouTube non-authorized data).
3. **Matching v2 Pipeline (`internal/match`)**:
   Streamed in small SQLite pages (`ListResourcesAfterID` / `ListResourcesForReindex`), Matching v2 evaluates each resource across:
   - **Lexical Ambiguity Detector (`ambiguity.go`)**: Automatically flags function-word, common-dictionary, determiner+noun, short single-token, and competing-supertitle works (`RequireDisambiguation`) across any catalogue.
   - **Original-Case Syntax & Span Subsumption Analyzer (`syntax.go`)**: Preserves original casing and delimiters (`:`, `|`, `-`) to distinguish stylized title uses (`FROM Season 3...`) from prepositions/pronouns/modifiers (`From Vaults to Wasteland`, `What You Missed`, `The Dark Truth`) and subsumes shorter matches inside longer external titles (`In the Dark`, `House of Cards`).
   - **Inverted `TitleIndex` & Multi-Candidate Evaluator (`index.go`, `matcher.go`, `episodes.go`)**: Evaluates shortlisted candidates across episode/season coordinates, air dates, bounded fuzzy matching, release years, creator rules, and symmetric multi-show comparisons (`single`, `multi`, `ambiguous`, `none`), producing structured `MatchTrace` evidence and calibrated `MediaConfidence` / `CoordinateConfidence`.
   - **Optional Gated AI Disambiguator (`ai.go`)**: Disabled by default (`NoopDisambiguator`); when explicitly enabled, runs **only** on `ambiguous` or borderline `manual_review` shortlists (`ShouldInvokeAI`) under strict per-run/daily USD budgets and rejects any candidate ID outside the shortlisted candidates.
4. **Independent Classification & Spoiler Assessment (`internal/classify`)**:
   Assigns one of 15 granular subcategories (`recap`, `breakdown`, `ending_explained`, ..., `trailer`, `teaser`, `other`), prioritizing promos/announcements/interviews/theories over generic TMDB `[Featurette]` tags, reconciles to ExtrasDB v1 categories (`breakdown`, `recap`, `bloopers`) or flags `deferred_v1`, and separately computes `SpoilerSpec` (`through_episode`, `through_season`, `through_movie`, or conservative `unknown` when cross-medium/compilation/part-installment/future uncertainty exists). Per-dimension confidence gating in `internal/pipeline` blocks `high_confidence` promotion whenever any dimension falls below threshold.
5. **SQLite Locked State, Sync & Safe Submission (`internal/pipeline` + `internal/extrasdb`)**:
   - `sync` pulls `GET /internal/v1/candidates` from ExtrasDB and sets `human_override_locked = 1` on `approved`, `rejected`, `withdrawn`, or `disabled` items (`human_corrected = 1` for local overrides), guaranteeing `match --reprocess` and `reindex` never overwrite or resurrect human decisions.
   - `submit` skips locked, unresolved, and `deferred_v1` rows, validates via `POST /internal/v1/candidates/validate`, and submits with deterministic `Idempotency-Key` values (`idx-<sha256_24>`) — requiring `--execute --confirm-remote` for non-local targets.
   - Transient failures (`429`, `503`, timeouts) enter `failed_operations` with exponential jitter backoff; permanent `4xx` errors quarantine cleanly.

---

## Memory & Concurrency Discipline

- **Single SQLite pool (`SetMaxOpenConns(1)`) + WAL + `cache_size = -4000`**: Eliminates writer lock contention while keeping resident SQLite cache <= 4 MB.
- **Cursor-streamed batches**: Matching, reindexing, submission, and CSV export iterate strictly with `WHERE id > ? ORDER BY id ASC LIMIT batch_size`, never materializing 100k candidate sets in heap.
- **Bounded concurrency + token bucket limiters**: Upstream TMDB, YouTube, and ExtrasDB calls share `httpx.RateLimiter` instances and handle `429 Retry-After`.
