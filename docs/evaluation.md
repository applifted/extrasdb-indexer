# ExtrasDB Indexer Evaluation & Benchmarks

This document records actual measured accuracy, live local cross-repository pilot integration, synthetic scalability benchmarks, and idle memory measurements on `extrasdb-indexer`.

> [!IMPORTANT]
> Synthetic fixtures and ground-truth evaluation datasets measure deterministic matching and protocol behavior under local conditions. Live YouTube and TMDB API precision across unfiltered real-world feeds still requires an API-credentialed pilot stage before expanding beyond the initial 10 shows.

## 1. Ground-Truth Evaluation (`testdata/eval/labelled_dataset.json`)

Evaluated deterministically via `./bin/extrasdb-indexer eval --dataset ./testdata/eval/labelled_dataset.json` across **125 adversarial cases** (90 positive examples across all 10 pilot shows, 11 creators, and 15 subcategories + 35 hard negative/ambiguous collision examples such as *The Office UK*, *Dark Matter*, *El Camino*, *Fallout 4*, reaction videos, cross-franchise comparisons, and pre-air leaks).

| Metric | Measured Result | Target | Notes |
| --- | ---: | ---: | --- |
| High-confidence media precision (`>= 0.95`) | **100.00% (83/83)** | >= 98% | Meets target cleanly |
| Overall media precision | **98.90% (90/91)** | — | 90 TP, 1 FP (`ev-119`), 0 FN |
| Media recall | **100.00% (90/90)** | — | Zero false negatives on 90 positives |
| Explicit episode precision | **98.31% (58/59)** | >= 95% | Meets target cleanly (`ev-089` S1E10 companion special -> S1E9) |
| Target accuracy (incl. multi-season recaps) | **98.89% (89/90)** | — | Strict primary 87/90 (`Season 1 and 2` recaps emit `series` + `[season 1, season 2]` extras) |
| Subcategory classification accuracy (15 classes) | **94.44% (85/90)** | — | Remaining overlaps are multi-cue titles (e.g. `Behind the Scenes Making Of`) |
| Reconciled ExtrasDB v1 category accuracy | **98.89% (89/90)** | — | 89/90 exact match to `breakdown` / `recap` / `bloopers` |
| Negative rejection rate | **97.14% (34/35)** | — | Single leaked negative `ev-119` (`In the Dark Season 1 Recap`) scored `0.930` (`manual_review`, never high-confidence) |
| Explicit spoiler boundary accuracy | **100.00% (3/3)** | — | Caught Episode 5 leak inside S02E04 breakdown, S3 theories in S2 finale, and full-series blooper compilation |

## 2. Live Local 10-Show Cross-Repo Pilot Integration (`wrangler dev`)

Tested end-to-end against `/Users/sajjad/Personal/extras-db` running locally under `wrangler dev --port 8799` with clean local D1 schema v2 (`0002_indexer_integration.sql`), fixture catalogue metadata (10 shows, 98 season/episode rows), `pilot_candidates.jsonl` (18 leads), and offline TMDB video fixtures (6 leads):

- **Discovered**: **24 resources** -> **20 matched** + **4 hard negatives rejected** (*Office UK*, *Dark Matter*, *Fallout 4*, reaction video).
- **Decision buckets**: **15 high-confidence**, **5 manual review**, **5 deferred v1** under `v1_strict` policy.
- **Dry-run guardrail**: `submit --dry-run` validated 11 eligible candidates (`would_create=11`) with **0** remote rows written.
- **Execute + idempotency**: `submit --execute --register-works` created **11 pending candidates**; public `/v1/tmdb/tv/95396/extras` returned **0** items before reviewer approval; immediate repeat `submit --execute` created **0** duplicates (`11` pending unchanged).
- **Review + sync + lock protection**: Using reviewer credentials, approved 1 mapping, rejected 1 mapping, and approved-then-withdrew 1 mapping; `extrasdb-indexer sync` updated all 11 mappings and set `human_override_locked=1` on all **3** (`human_locked=3`); subsequent `match --reprocess` skipped all 3 (`locked_skipped=3`) without overwriting human decisions.
- **Policy-safe reports**: Generated `pilot-report.md`, `pilot-report.json`, and `review-candidates.csv` covering all 10 initial shows (`Restricted provider fields excluded: true`).

## 3. Synthetic Scalability Benchmark (500 Shows / 25,000 Episodes / 100,000 Candidates)

Measured on macOS Apple Silicon (`darwin/arm64`) using the compiled static binary (`CGO_ENABLED=0`) via `./bin/extrasdb-indexer bench --shows 500 --episodes 25000 --candidates 100000 --batch-size 500`:

| Metric | Measured Value |
| --- | ---: |
| Scale | 500 shows · 25,000 episodes (+ season records) · 100,000 video leads |
| Seed duration | **962 ms** |
| Streaming match + classify + SQLite save | **107,373 ms** (**931.3 items/sec**) |
| Outcomes | `processed=100000`, `matched=91666`, `unmatched=8334` (exact 100% distractor separation), `high_conf=91666` |
| Go heap after streaming sweep | **2.59 MiB** `HeapAlloc`, **4.84 MiB** `HeapInuse` (`sys=138.48 MiB`, active batch OS RSS **154.23 MiB**) |
| Final SQLite DB size | **172.26 MiB** |

Additionally verified in `internal/bench/bench_test.go`:
- **Interrupt & resume (`TestInterruptAndResumeZeroDuplicates`)**: Cancelling context mid-stream across 2,000 candidates and resuming completed 2,000/2,000 items with **0 duplicate `candidate_associations`**.
- **Chaos resilience (`TestResilienceChaosHTTPAndInvalidJSON`)**: Handled HTTP `429 Retry-After`, malformed JSON responses, permanent/transient `503` retries, and `retry-failed` recovery cleanly without panics or dropped failures.

## 4. Idle Memory Measurement (`serve` Mode)

Measured with `ps -o rss=,vsz= -p <pid>` 3 seconds after `/healthz` readiness and startup sweep settle on a seeded 10-show SQLite DB (`serve --listen 127.0.0.1:18794 --interval 60m --dry-run-only`):

- **Measured Idle RSS**: **17,696 KiB (17.28 MiB)** — well under the `< 30 MiB` target.
- **Shutdown**: Graceful `SIGTERM` HTTP shutdown and WAL close logged cleanly.
