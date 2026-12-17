# extrasdb-indexer

A single-binary, pure-Go CLI (`CGO_ENABLED=0`) that finds supplementary videos for movies and TV shows—recaps, breakdowns, ending explanations, bloopers, featurettes, and behind-the-scenes clips—matches and classifies them locally, and submits reviewed-by-human candidates to [ExtrasDB](https://github.com/applifted/extras-db) over HTTP.

## Why It Works This Way

- **Zero external infrastructure**: Single static Go binary backed by pure-Go SQLite (`modernc.org/sqlite`)—runs comfortably under **18 MiB idle RSS** on a Mac mini, Raspberry Pi 4, or container.
- **Deterministic before AI**: 10-stage text normalization, token/3-gram indexing, multi-format episode parsing, air-date checks, and conservative spoiler boundaries (`100%` high-confidence media precision on the 125-case eval set) without needing an LLM.
- **HTTP-only, dry-run first**: Never touches ExtrasDB's database directly. Remote submissions default to `dry-run` validate, repeat runs are idempotent, and human review decisions (`approved`, `rejected`, `withdrawn`) lock locally on `sync`.
- **Policy-safe by default**: Live YouTube polling/search stays off unless explicitly enabled, YouTube non-authorized metadata caps at 30 days (`prune-expired`), and exports exclude raw provider payloads.

## 3-Step Quickstart

```bash
# 1. Build the static binary
make build

# 2. Import curated shows, bootstrap offline metadata, and discover pilot leads
./bin/extrasdb-indexer init
./bin/extrasdb-indexer catalogue import shows.example.yaml
./bin/extrasdb-indexer bootstrap --limit 10
./bin/extrasdb-indexer discover --provider fixture
./bin/extrasdb-indexer discover --provider tmdb

# 3. Match, inspect dry-run validation, or export review reports
./bin/extrasdb-indexer match
./bin/extrasdb-indexer review --bucket all
./bin/extrasdb-indexer report --out-dir ./reports
```

To fetch live TMDB catalogues and official studio videos instead of local fixtures, set `TMDB_API_KEY`:

```bash
export TMDB_API_KEY="your-tmdb-key-or-read-token"
./bin/extrasdb-indexer catalogue generate --kind both --strategy trending --limit 15 --out shows.studio.yaml
./bin/extrasdb-indexer catalogue import shows.studio.yaml --limit 30
./bin/extrasdb-indexer bootstrap --live --limit 30
./bin/extrasdb-indexer discover --provider tmdb --live --official-only --skip-promos
./bin/extrasdb-indexer match
```

To submit to an ExtrasDB Worker (local `http://127.0.0.1:8787` or `https://extras-db-staging.sajadxabedi.workers.dev`):

```bash
export EXTRASDB_PRODUCER_TOKEN="your-producer-token"
export EXTRASDB_URL="https://extras-db-staging.sajadxabedi.workers.dev"

./bin/extrasdb-indexer submit --dry-run
./bin/extrasdb-indexer submit --execute --confirm-remote --register-works
./bin/extrasdb-indexer sync
```

## Main CLI Commands

| Command | What it does |
| --- | --- |
| `init`, `doctor`, `status` | Initialize SQLite, check health & redacted credentials, print table counts |
| `catalogue import \| generate` | Load curated YAML shows or generate trending/popular lists from TMDB |
| `bootstrap` | Fetch series/season/episode metadata from offline fixture or `--live` TMDB |
| `discover` | Pull leads from `fixture`, `jsonl`, `tmdb` (`--official-only`), or `youtube` |
| `match` / `classify` | Run streaming matcher, 15-subcategory classifier, and spoiler assessment |
| `review`, `report` | Inspect buckets in terminal and export policy-safe MD, JSON, and CSV files |
| `submit`, `sync`, `retry-failed` | Dry-run validate or idempotently submit candidates and lock human review state |
| `serve`, `prune-expired` | Run scheduled sweep + `/healthz` + `/webhooks/youtube` and enforce retention TTL |
| `eval`, `bench`, `version` | Measure 125-case labelled accuracy, 100k-scale throughput, and binary version |

All commands accept `--config <path>`, `--json`, and `--log-level <debug|info|warn|error>`.

## Repository Map & Docs

- [AGENTS.md](./AGENTS.md) & [CLAUDE.md](./CLAUDE.md) — guide for AI coding agents
- [llms.txt](./llms.txt) — machine-readable project index
- [docs/architecture.md](./docs/architecture.md) — Go package layout, SQLite schema, memory model
- [docs/configuration.md](./docs/configuration.md) — YAML settings, env vars, rate limits, thresholds
- [docs/integration.md](./docs/integration.md) — ExtrasDB v2 HTTP contract, scopes, idempotency
- [docs/provider-policies.md](./docs/provider-policies.md) — TMDB & YouTube terms, 30-day TTL, WebSub notes
- [docs/evaluation.md](./docs/evaluation.md) — precision, recall, 10-show pilot, 100k scale & RSS results
- [PROGRESS.md](./PROGRESS.md) — milestone status and verification ledger
