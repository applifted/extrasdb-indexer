# ExtrasDB Indexer Evaluation & Benchmarks

This document records actual measured accuracy comparing **Matching & Classification v1 (`4399f65`)** against **Matching v2** across three disjoint evaluation suites (`labelled_dataset.json`, `held_out_dataset.json`, and cold `blind_eval_dataset.json`), the live staging audit and non-destructive moderation remediation, local cross-repo integration, synthetic scalability benchmarks, and idle memory measurements.

> [!IMPORTANT]
> **Disclosure on Evaluation Integrity:**
> - `labelled_dataset.json` (**188** cases) is the permanent development + regression suite.
> - `held_out_dataset.json` (**60** cases) surfaced **5** real matching/classification/spoiler failure modes on its initial v2 run (`ev-185`, `ev-183`, `ho-046`, `ho-047`, `ho-045`), which were fixed in general matching/classifier code prior to re-running; therefore `held_out_dataset.json` represents post-fix verification rather than a cold unseen bound.
> - `blind_eval_dataset.json` (**30** cases) was authored strictly *after* freezing `internal/match/` and `internal/classify/` and run **once cold with zero post-freeze tuning** to provide an unbiased measurement of remaining real-world gaps.
> - All benchmarks and eval suites measure deterministic offline accuracy/performance on synthetic and curated fixtures; live YouTube/TMDB accuracy across unfiltered feeds still requires human review.

---

## 1. Ground-Truth Evaluation: v1 (`4399f65`) vs Matching v2

All suites were evaluated offline against `shows.example.yaml` (`pilot_10`) plus the 9 remaining ambiguous common-word shows (`From`, `You`, `Lost`, `See`, `Evil`, `House`, `Friends`, `The Bear`, `Silo`) for `"expanded"` cases, using policy `map_all_compatible` and thresholds `high_confidence = 0.95`, `manual_review = 0.75`:

- **Permanent Labelled Suite (`testdata/eval/labelled_dataset.json`)**: **188 cases** (`129` positive, `59` negative including `2` multi-show comparisons) covering the 10 pilot shows, all 12 ambiguous common-word titles, deceptive phrasings, remakes, video game collisions, German episode titles, non-Latin anime collisions, classification overrides, and spoiler boundary traps.
- **Post-Fix Regression Suite (`testdata/eval/held_out_dataset.json`)**: **60 strictly disjoint cases** (`25` positive, `35` negative including `4` multi-show/roundup cases and `20` external-show cases outside the 10-show catalogue).
- **Cold Blind Evaluation Suite (`testdata/eval/blind_eval_dataset.json`)**: **30 strictly unseen cases** (`19` positive, `11` negative including `3` multi-show comparisons), token-Jaccard `< 0.75` against both prior suites, executed after freezing matching and classification code.

### 1.1 Measured Comparison on `testdata/eval/labelled_dataset.json` (188 Cases, 40ms)

| Metric | v1 (`4399f65`) | v2 (Final) | Delta / Target |
| --- | ---: | ---: | --- |
| High-confidence media precision (`>= 0.95`) | 98.23% (111/113) | **100.00% (106/106)** | **+1.77 pp** (target >= 98%) |
| Overall media precision | 93.94% (124/132) | **100.00% (129/129)** | **+6.06 pp** |
| Media recall | 96.12% (124/129) | **100.00% (129/129)** | **+3.88 pp** |
| Explicit episode precision | 97.44% (76/78) | **98.70% (76/77)** | **+1.26 pp** (target >= 95%) |
| False-positive rate (FPR = neg FP / neg) | 11.86% (7/59) | **0.00% (0/59)** | **-11.86 pp** |
| Negative rejection rate | 88.14% (52/59) | **100.00% (59/59)** | **+11.86 pp** |
| Outcome distribution (`single/multi/amb/none`) | — | `129 / 5 / 0 (0.00%) / 54 (28.72%)` | Clean separation |
| Multi-show comparison accuracy (`multi`) | 0.00% (0/2) | **100.00% (2/2)** | `From Silo to Fallout` & `Lost vs Dark` |
| Target accuracy (incl. multi-season) | 98.40% (123/125) | **99.22% (128/129)** | Strict primary: `125/129` |
| Subcategory accuracy (15 classes) | 93.60% (117/125) | **95.35% (123/129)** | **+1.75 pp** |
| v1 ExtrasDB category accuracy | 99.20% (124/125) | **99.22% (128/129)** | Preserved |
| Spoiler expectation accuracy | 86.84% (33/38) | **97.62% (41/42)** | **+10.78 pp** |

**Notable v1 Failures Fixed in v2 (`labelled_dataset.json`):**
- `ev-148` (*"Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]"*): v1 matched `FROM` (`124364`) at `0.963` (`high_confidence`); v2 matches `Fallout` (`106379`).
- `ev-149`, `ev-147`, `ev-168`, `ev-170`, `ev-185`: v2 resolves *Fallout New Vegas Featurette*, *From the Vault: Silo*, *What You Missed in Severance*, *Everything You Missed in The Last of Us*, and cue-backed *Ella Purnell... Fallout Power Armour* cleanly.
- `ev-119`, `ev-160`, `ev-161`, `ev-165`, `ev-166`, `ev-172`, `ev-175`: v2 rejects *In the Dark*, *House of Cards (UK/US)*, *See How They Run*, *Friends with Benefits*, *From the Vault*, and flags *Lost vs Dark* as `multi` (`0/59` FPR).
- `ev-183` (*"Dark (2017) Season 1 Recap (No Season 2 Spoilers)"*): now correctly keeps `through_season=1` when spoiler negation spans a season digit.

**Remaining Baseline Discrepancies on `labelled_dataset.json` (9 items across 7 cases):**
- `ev-011`, `ev-081`: `"Behind the Scenes Making Of"` prefers `making_of` (`99%+`) over `behind_the_scenes`.
- `ev-033`, `ev-041`: multi-signal priority nuances (`ending_explained` vs `breakdown`, `theory` vs `breakdown`).
- `ev-089` (target + subcat): `"The Last of Us Season 1 Episode 10 Companion Special"` explicitly writes `Episode 10` (`episode(s=1,e=10)` vs labelled `e=9`) and `behind_the_scenes`.
- `ev-090` (subcat + cat): `"Stranger Things Season 2 Episode 9 Season Recap & Breakdown"` contains `"Season Recap"` (`recap` vs `breakdown`).
- `ev-150`: *"The Office US Season 9 Finale Breakdown"* attaches to `S09E23` while conservative `EpisodeCount=25` ceiling notes `S09E25`.

---

### 1.2 Measured Comparison on `testdata/eval/held_out_dataset.json` (60 Cases, 10ms)

| Metric | v1 (`4399f65`) | v2 (Post-Fix Re-Run) | Notes |
| --- | ---: | ---: | --- |
| High-confidence media precision (`>= 0.95`) | 100.00% (20/20) | **100.00% (19/19)** | Meets `>= 98%` target |
| Overall media precision / recall | 88.46% / 92.00% | **100.00% (25/25) / 100.00% (25/25)** | Clean after fixing `ho-046/047` pruning |
| Explicit episode precision | 100.00% (16/16) | **100.00% (16/16)** | Meets `>= 95%` target |
| False-positive rate (FPR = neg FP / neg) | 8.57% (3/35) | **0.00% (0/35)** | **-8.57 pp** |
| External shows force-matched (`ho-001..ho-020`) | 0/20 | **0/20** | 100% rejected by 10-show catalogue |
| Outcome distribution (`single/multi/amb/none`) | `—` | `25 / 4 / 2 (3.33%) / 29 (48.33%)` | Clean separation |
| Multi-show comparison accuracy (`multi`) | 25.00% (1/4) | **100.00% (4/4)** | `ho-046, ho-047, ho-048, ho-056` |
| Target accuracy (incl. multi-season) | 100.00% (23/23) | **100.00% (25/25)** | Strict primary: `24/25` |
| Subcategory / v1 category accuracy | 86.96% / 100.00% | **100.00% (25/25) / 100.00% (25/25)** | Resolved `ho-045` |
| Spoiler expectation accuracy | 86.96% (20/23) | **100.00% (25/25)** | Fixed `post-credits` + `through_episode` |

*Disclosed pre-fix run on `held_out_dataset.json`:* Prior to patching cue-backed capitalized subsumption (`ev-185`), season-number negation (`ev-183`), disambiguation pruning before multi-show joins (`ho-046`/`ho-047`), and post-credits spoiler warnings (`ho-045`), `held_out_dataset.json` scored `92.59% (25/27)` overall precision, `5.71% (2/35)` FPR, `50.00% (2/4)` multi-show accuracy, `96.00% (24/25)` subcategory, and `96.00% (24/25)` spoiler accuracy.

---

### 1.3 Cold Blind Evaluation on `testdata/eval/blind_eval_dataset.json` (30 Cases, 8ms, Zero Tuning)

Authored *after* freezing `internal/match/` and `internal/classify/`. Never tuned against:

| Metric | Cold Blind v2 Result | Target / Observation |
| --- | ---: | --- |
| High-confidence media precision (`>= 0.95`) | **100.00% (9/9)** | **Meets `>= 98%` target (0 high-conf false positives)** |
| Overall media precision | **94.44% (17/18)** | 1 manual-review FP (`bl-027` at `0.813`) |
| Media recall | **89.47% (17/19)** | Missed `bl-010` (`YOU`) & conservative `bl-016` (`The Bear`) |
| Explicit episode precision | **100.00% (13/13)** | **Meets `>= 95%` target** |
| False-positive rate (FPR) | **9.09% (1/11 neg)** | `10/11` negative/multi cases rejected or split |
| Outcome distribution (`single/multi/amb/none`) | `18 / 2 / 3 (10.00%) / 7 (23.33%)` | Conservative `ambiguous` on hard traps (`bl-017, bl-019`) |
| Multi-show comparison accuracy | **66.67% (2/3)** | `bl-025`, `bl-026` passed; `bl-027` failed (`and` + low-score `Dark`) |
| Target accuracy (incl. multi / strict primary) | **100.00% (17/17)** | Exact episode & season resolution on every matched work |
| Subcategory accuracy (15 classes) | **70.59% (12/17)** | Editorial headlines without keywords fall back to `other` |
| v1 ExtrasDB category accuracy | **100.00% (17/17)** | Safe compatibility fallback (`breakdown` for `other`) |
| Spoiler expectation accuracy | **100.00% (3/3)** | All 3 tricky spoiler traps caught cleanly |

**Exact Cold Blind Mismatches (Recorded Honestly Without Post-Hoc Tuning):**
1. `bl-010` (`false_negative`, `outcome=none`): *"Netflix's YOU 4x10 Breakdown — Inside Joe Goldberg's Split Mind"* — rejected by Stage 4 function-word rule despite `Netflix's` + `4x10` + `Joe Goldberg`.
2. `bl-016` (`false_negative`, `outcome=ambiguous`, score `0.65`): *"Richie's Turning Point: How The Bear (FX) 2x07 Forks Won Everyone Over Video Essay"* — left ambiguous below threshold rather than auto-matched.
3. `bl-027` (`false_positive`, `conf=0.813` `manual_review`): *"Severance and Dark: How Mystery Shows Sustain Long-Game Payoffs"* — `"Dark"` scored below the symmetric multi-show join cutoff (`0.76`), allowing `Severance` alone into `manual_review`.
4. `bl-001`, `bl-002`, `bl-003`, `bl-006`, `bl-009` (`wrong_subcategory`): Editorial titles (*"Why Helly's Hallway Run..."*, *"Inside the Shootout..."*, *"Built Stress Relief's Cold Open"*, *"How Kate Bush Returned..."*, *"Unpacking Boyd Stevens..."*) lacked explicit genre keywords, so deterministic `classify` returned `other` (which is precisely the subset `classify.AIClassifier` targets when enabled).
5. `bl-017` (*"She Lost Everything After the Fallout From Her Divorce Storytime"*) and `bl-019` (*"Resident Evil 4 Separate Ways Remake — Full Boss Breakdown"*): properly **not matched** (`Matched=false`, zero false positives), differing only in predicted `ambiguous` vs expected `none`.

---

## 2. Live Staging Pilot Audit & Non-Destructive Remediation

See [pilot-audit.md](./pilot-audit.md) for the full audit of all **237** TMDB video records across **12** works in `data/live_staging.db`.
During Phase 2 remediation against `https://extras-db-staging.sajadxabedi.workers.dev` (zero permanent deletions, zero expansion beyond the 12 works):
- TMDB metadata (posters, backdrops, season overviews, **345** episode stills/air dates) was synced across all 12 pilot works.
- **6** incorrect staging mappings were reversibly superseded via moderation API (`map_79516bf341ca4d3eb20168836ce07e02` *Fallout -> FROM* corrected to `Fallout` S1; *MobLand* S2 -> S1; *Fallout Becoming The Ghoul* S01E04 -> S1; 3 *TLOU* spoiler ceilings fixed to `unknown`) and approved.
- **7** duplicate/out-of-scope promo mappings were reversibly batch-withdrawn (`withdrawn`).
- **2** v2-recovered candidates were approved, **2** left in `pending` for live `/moderate` workbench verification, and **198** local rows synced with `human_override_locked=1` (`human_corrected` preserved across future `reindex` / `submit` runs).

---

## 3. Live Local 10-Show Cross-Repo Pilot Integration (`wrangler dev`)

Verified end-to-end against `/Users/sajjad/Personal/extras-db` locally under `wrangler dev`:
- Discovered **24** resources -> **20** matched + **4** negatives rejected.
- `submit --dry-run`: zero remote mutations (`would_create=11`); `submit --execute`: idempotent repeat runs create **0** duplicates.
- Producer-role `sync` reads `human_corrected`, `corrected_from_id`, and `superseded_by_id` via `/internal/v1/candidates` & `/internal/v1/candidates/:id` and locks local candidates against subsequent `reindex` / `submit` overwrites.

---

## 4. Synthetic Scalability Benchmark (500 Shows / 25,000 Episodes / 100,000 Candidates)

Measured on macOS Apple Silicon (`darwin/arm64`) using the compiled static binary (`CGO_ENABLED=0`) via `./bin/extrasdb-indexer bench --shows 500 --episodes 25000 --candidates 100000 --batch-size 500` after all v2 matching, SQLite batch fast-path (`SaveMatchedBatch`), and index optimizations:

| Metric | Measured Value |
| --- | ---: |
| Scale | 500 shows · 25,000 episodes (+ season records) · 100,000 video leads |
| Seed duration | **1,186 ms** |
| Streaming match + classify + SQLite save | **152,634 ms** (**655.2 items/sec**) |
| Outcomes | `processed=100000`, `matched=91666`, `unmatched=8334` (`100%` distractor separation), `high_conf=91666` |
| Go memory after 100k sweep | **1.65 MiB** `HeapAlloc`, **4.04 MiB** `HeapInuse`, `sys=154.29 MiB`, active OS RSS **168.08 MiB** |
| Final SQLite DB size | **286.34 MiB** |

Additionally verified under `go test -race ./internal/bench`:
- **Interrupt & resume (`TestInterruptAndResumeZeroDuplicates`)**: Cancelling context mid-stream across 2,000 candidates and resuming completed 2,000/2,000 items with **0 duplicate `candidate_associations`**.
- **Chaos resilience (`TestResilienceChaosHTTPAndInvalidJSON`)**: Handled HTTP `429 Retry-After`, malformed JSON responses, permanent/transient `503` retries, and `retry-failed` recovery cleanly.

---

## 5. Idle Memory Measurement (`serve` Mode)

Measured with `ps -o rss=,vsz= -p <pid>` 3 seconds after `/healthz` returned `200 OK` on an isolated temporary 10-show SQLite DB (`serve --listen 127.0.0.1:18799 --interval 60m --dry-run-only`):

- **Measured Idle RSS:** **18,576 KiB (18.14 MiB)** — comfortably under the `< 30 MiB` target (`VSZ=490,060,160 KiB`).
- **Shutdown:** Graceful `SIGINT` HTTP shutdown and WAL close exited cleanly with code `0`.
