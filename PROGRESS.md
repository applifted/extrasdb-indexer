# ExtrasDB Indexer Progress

## Current Status
- **Active Phase**: **Phase 2 — Matching Intelligence v2, Pilot Remediation & Cold Evaluation Complete**.
- **Repositories**:
  - `/Users/sajjad/Personal/extras-db` (`main` — updated through migration `0004`, React + TanStack SPA, deployed to **staging only**; production untouched).
  - `/Users/sajjad/Personal/extrasdb-indexer` (`main` — Matching v2, AI guardrails, SQLite v2 migration, producer `human_corrected` sync, cold blind evaluation).

## Milestone Ledger
- **Milestone 1–10 (Initial Indexer, `16d3bad`–`4399f65`)**: Built standalone pure-Go CLI (`modernc.org/sqlite` + `yaml.v3`), 12-table WAL store, TMDB/YouTube/WebSub/JSONL adapters, v1 matcher/classifier/spoilers, ExtrasDB v1/v2 client, and pilot reports.
- **Phase 2 — Live Staging Audit (`docs/pilot-audit.md`) & Non-Destructive Remediation**:
  - Audited all **237** `discovered_resources` / **198** approved staging mappings (`data/live_staging.db`) across **12** pilot works.
  - Identified root cause of **`map_79516bf341ca4d3eb20168836ce07e02`** (*"Fallout — From Vaults to Wasteland..."* -> `FROM` at `0.9672`): `FROM` lacked `require_disambiguation`, normalized identically to `"from"`, and v1 lacked prepositional syntax (`from X to Y`) / per-dimension gating.
  - Remediated staging non-destructively via API: enriched **12** works & **345** episodes with TMDB artwork/stills, reversibly corrected **6** mappings (`Fallout`/`FROM`, `MobLand` S2->S1, `Fallout` S01E04->S1, 3 *TLOU* spoiler ceilings), batch-withdrew **7** promos/duplicates, approved **2** v2-recovered leads, and synced `human_override_locked=1` on **198** local rows.
- **Phase 2 — Matching Intelligence v2 (`MatchVersion = 2`) & Engine Hardening**:
  - Added SQLite migration `internal/store/migrations/0002_matching_v2.sql` (`human_corrected`, `match_version`, `match_outcome`, `coordinate_confidence`, `match_trace_json`) + batched `SaveMatchedBatch` fast-path (`cache_size = -4000`).
  - Implemented `internal/match/ambiguity.go` (normalized $O(N)$ `BuildNormalizedTitleMap` ambiguity index + irregular verb lemmas `lost/seen/from/...`), `syntax.go` (case-aware & prepositional parsing, removing uncorroborated `StylizedAllCaps` bypasses on function/preposition words and cue-backed self-title protection), `index.go`, `episodes.go` (`isCueOrInflectionCollision` preventing `"The Ghoul"` -> `"The Ghouls"` / generic `"Secrets"` false narrowing), and `matcher.go` (multi-candidate competition, symmetric multi-show `MatchOutcomeMulti` with `SecondaryMatches`, per-dimension calibrated confidences).
  - Implemented optional, disabled-by-default AI disambiguator (`internal/match/ai.go`) and budget-guarded classifier (`internal/classify/ai.go`, `classify.NewClassifierWithBudget`), with mutex-reserved concurrency tracking, fail-closed daily DB budget checks, strict allowed-ID validation, gating to ambiguous/`SubcategoryOther` inputs, and `< HighConfidence` capping.
  - Added offline `reindex --dry-run` / `--apply`, and extended `internal/extrasdb/client.go` + `internal/pipeline/submit_sync.go` so producer-token `sync` fetches and preserves `human_corrected`, `corrected_from_id`, and `superseded_by_id`.

## Verification Record (Post-Final Engine Edit)

| Check / Command | Scope | Observed Result |
| --- | --- | --- |
| `gofmt -l .` & `go vet ./...` | All Go packages (local) | **Clean** (0 unformatted files, 0 vet issues) |
| `go test -count=1 -race ./...` | All 14 Go test packages (local) | **14/14 PASS** with race detector (after freezing engine code) |
| `make build` (`CGO_ENABLED=0`) | Static binary `bin/extrasdb-indexer` | **Exit 0** |
| `./bin/extrasdb-indexer eval --dataset ./testdata/eval/labelled_dataset.json` | 188 labelled cases (`129 pos / 59 neg [2 multi]`) | **100.00% (106/106)** High-Conf, **100.00%** Prec/Recall, **98.70% (76/77)** Ep, **0.00% (0/59)** FPR, **100% (2/2)** Multi |
| `./bin/extrasdb-indexer eval --dataset ./testdata/eval/held_out_dataset.json` | 60 post-fix regression cases (`25 pos / 35 neg [4 multi]`) | **100.00%** across High-Conf (`19/19`), Prec/Recall (`25/25`), Ep (`16/16`), FPR (`0/35`), Multi (`4/4`), Spoiler (`25/25`) *(disclosed pre-fix fixes in `docs/evaluation.md`)* |
| `./bin/extrasdb-indexer eval --dataset ./testdata/eval/blind_eval_dataset.json` | **30 cold blind cases (`19 pos / 11 neg [3 multi]`)** *(zero post-freeze tuning)* | **100.00% (9/9)** High-Conf, **94.44% (17/18)** Overall Prec, **89.47% (17/19)** Recall, **100.00% (13/13)** Ep, **9.09% (1/11)** FPR, **66.67% (2/3)** Multi, **70.59% (12/17)** Subcat / **100.00%** v1 Cat, **100.00% (3/3)** Spoiler |
| `./bin/extrasdb-indexer bench --shows 500 --episodes 25000 --candidates 100000 --batch-size 500` | Synthetic scale benchmark (local `darwin/arm64`) | Seed **1,186 ms**, Match+Classify **152,634 ms (655.2 items/s)**, `HeapAlloc=1.65 MiB`, `HeapInuse=4.04 MiB`, `OS RSS=168.08 MiB`, DB `286.34 MiB` |
| Idle `serve` RSS (`127.0.0.1:18799 --dry-run-only`) | 3s post-`/healthz` idle footprint | **18,576 KiB (18.14 MiB)** (`< 30 MiB` target), clean `SIGINT` exit 0 |

## Unresolved Limitations & Prerequisites Before Expanding Past Pilot
1. **Cold Blind Precision/Recall Gaps (`docs/evaluation.md` §1.3):** Possessive function-word titles (`Netflix's YOU 4x10`, `bl-010`) were overly suppressed, `The Bear (FX)` (`bl-016`) stayed borderline `0.65`, `"Severance and Dark"` (`bl-027`) missed multi-show join when `"Dark"` scored `< 0.76`, and keywordless editorial headlines defaulted deterministically to `other` (`70.59%` cold subcategory accuracy without AI).
2. **Staging TMDB Edge Cases:** Season-prep recaps (*"Get Ready For Season 2 - Recap"* on `MobLand` / `Tulsa King`), award press-room `[Featurette]` over-tagging, and missing live `TMDB_API_KEY` / `YOUTUBE_API_KEY` + verified channel `UC...` IDs remain open before unsupervised 500-show ingestion.
3. **Production Untouched:** Staging moderation queue & schema v4 are live on `extras-db-staging` only; `extras-db-production` has NOT been modified.

## Next Recommended Step
1. Address the 3 cold-blind patterns (`Netflix's YOU`, parenthetical network boost on ambiguous titles, and asymmetric ambiguous conjunctions) on the next matching iteration.
2. Enable optional AI classification in manual-review/unknown-category runs on staging with spending caps before testing creator-first YouTube feeds across an expanded 50-show tier.
