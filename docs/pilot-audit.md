# Live Staging Pilot Dataset Audit Report (`data/live_staging.db`)

**Audit Target:** `/Users/sajjad/Personal/extrasdb-indexer/data/live_staging.db` (inspected strictly read-only)  
**Catalogue:** `data/shows.staging.yaml` (12 works: 10 TV series, 2 movies; 381 `seasons_episodes` rows)  
**Discovery Provenance:** TMDB Videos API (`tmdb:videos:<tmdb_id>`, `channel_title="Official Studio"`, `channel_verified=1`)  
**Engine State Captured in DB:** Matching & Classification v1 (`4399f65`, `match_version=1`) with policy `map_all_compatible`

---

## 1. Executive Summary & Database Inventory

All **237** `discovered_resources`, **221** `candidate_associations`, **1,915** `matching_evidence` signals, and **396** `submission_history` entries in `data/live_staging.db` were audited line-by-line against `data/shows.staging.yaml`, `seasons_episodes`, and a read-only copy evaluated under both v1 (`4399f65`) and Matching v2 (`reindex --dry-run`).

| Metric / State | Count | Notes |
| --- | ---: | --- |
| Catalogue works (`catalogue_items`) | **12** | 10 TV series + 2 movies (`Dune: Part Two`, `Oppenheimer`) |
| Stored `seasons_episodes` rows | **381** | Includes season summaries & episode air dates |
| Discovered resources (`discovered_resources`) | **237** | All from `source_kind='api'`, `tmdb:videos:<id>` |
| Matched candidates (`candidate_associations`) | **221** | 129 `season`, 69 `movie`, 22 `series`, 1 `episode` |
| Unmatched resources (`processing_status='unmatched'`) | **16** | All 16 are false negatives under v1 (see §5) |
| `high_confidence` (`>= 0.95`, `submitted`, `approved`) | **198** | All 198 have `human_override_locked=1` |
| `manual_review` (`0.75–0.94`) | **23** | 22 `pending_local` (`series` scope), 1 `deferred_v1` (`other`) |
| `unresolved` (`< 0.75`) / `failed_operations` | **0** / **0** | 396 `submission_history` rows (198 dry-run + 198 `201 created`) |

> [!WARNING]
> **Key Audit Finding:** Out of **198** remote-approved mappings on staging, **1** is a critical wrong-show false positive (`Fallout` matched to `FROM`), **>= 3** carry unsafe or under-bounded spoiler scopes (`TLOU Part III`, `TLOU Compilation`, `TLOU Questions Part 2`), **3** target unreleased/un-aired seasons as `through_season` (`Severance S3`, `Dexter: Resurrection S2`, `FROM S4`), **1** inverts a recap's spoiler/target season (`MobLand — Get Ready For Season 2`), **1** falsely narrows a character featurette to an episode (`Fallout` S01E04), and **55** approved `featurette`/`behind_the_scenes` mappings (plus **8** pending `manual_review` rows) are awards speeches, interviews/Q&As, trailers, release announcements, or promotional skits/games over-broadly labeled by TMDB's `[Featurette]` tag. Meanwhile, **16/237 (6.75%)** valid extras were wrongly dropped as unmatched false negatives by v1.

---

## 2. Per-Work Audit Summary (All 12 Pilot Works)

| # | Work (TMDB ID, Kind) | Discovered | Matched | Unmatched (v1) | Approved (`high_conf`) | `manual_review` | Key Issues Observed |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | --- |
| 1 | **Severance** (`95396`, tv) | 21 | 20 | 1 (`res#019`) | 17 | 3 (`res#001–003`) | `res#011` Book Trailer -> `featurette`; `res#013` Fan Theories -> `featurette`; `res#016` Now Streaming promo -> `featurette`; `res#021` S3 Renewal -> `season:aired:3` (`S3` has 0 episodes); `res#019` pre-air FN |
| 2 | **The Last of Us** (`100088`, tv) | 35 | 35 | 0 | 34 | 1 (`res#032`) | `res#045` *Part III* marked `through_season: 2`; `res#023` *Compilation - From Video Game to Show* marked `through_season: 1`; `res#038` *Questions Part 2* marked `through_season: 1`; `res#032,033,056` interviews -> `featurette` |
| 3 | **Fallout** (`106379`, tv) | 42 | 38 (self) + 1 (`res#065` -> `FROM`) | 3 (`res#087,097,098`) | 30 | 8 (`res#057–064`) | `res#065` stolen by `FROM` (`map_79516bf341ca4d3eb20168836ce07e02`); `res#079` falsely narrowed to `S01E04` (`The Ghouls`); `res#087` New Vegas FN; `res#097,098` pre-air FNs; `res#088–090,093–095` BAFTA/Fake Talkshow -> `featurette` |
| 4 | **The Lord of the Rings: The Rings of Power** (`84773`, tv) | 29 | 21 | 8 (`res#099,121–127`) | 20 | 1 (`res#115`) | `res#099` blocked by `FROM` collision; `res#121–127` pre-air FNs (7 valid S2/S3 BTS/featurettes dropped); `res#110` *Out Now* promo -> `featurette`; `res#112` Q&A -> `featurette`; `res#115` `Season 2's` failed season parse |
| 5 | **Tulsa King** (`153312`, tv) | 9 | 8 | 1 (`res#135`) | 6 | 2 (`res#128,129`) | `res#135` *Get Ready for Season 4 - Recap* pre-air FN (note: recap prepares for S4, does not spoil S4); `res#134` *Inside Look* (`behind_the_scenes` + `inside look` secondary) |
| 6 | **Reacher** (`108978`, tv) | 8 | 8 | 0 | 8 | 0 | Clean show/season/category matching (`6` featurettes, `2` recaps across S1–S3) |
| 7 | **Dexter: Resurrection** (`259909`, tv) | 11 | 9 | 2 (`res#153,154`) | 3 | 6 (`res#145–150`) | `res#145–150` cast welcome promos -> `featurette`; `res#155` S2 Special Announcement -> `season:aired:2` / `featurette` (S2 airs through `2027-01-03`); `res#153,154` pre-air FNs |
| 8 | **FROM** (`124364`, tv) | 4 | **5** (`+1` FP) | 0 | **4** (`1` FP) | 1 (`res#157`) | Stole `res#065` from `Fallout`; `res#159` *Season 4 Announcement* -> `season:aired:4` / `featurette` (`17` months before S4 aired `2026-04-19`) |
| 9 | **MobLand** (`247718`, tv) | 4 | 4 | 0 | 4 | 0 | `res#162` *Get Ready For Season 2 - Recap* mis-targeted to `season:aired:2` / `through_season: 2`; `res#161` interview -> `featurette`; `res#160` BAFTA clip -> `featurette` |
| 10 | **Lioness** (`113962`, tv) | 4 | 4 | 0 | 4 | 0 | Clean show/season matching (`res#164–167`, all S1/S2 promotional featurettes) |
| 11 | **Dune: Part Two** (`693134`, movie) | 27 | 27 | 0 | 26 | 1 (`res#192` def.) | `res#168–171` Oscars/BAFTA award clips -> `featurette`; `res#173` *Scene Breakdown* -> `featurette`; `res#178` *Q&A* -> `featurette`; `res#189` *Behind the Frame Clip* -> `featurette`; `res#192` *Extended Sneak Preview [Clip]* -> `other` (`deferred_v1`) |
| 12 | **Oppenheimer** (`872585`, movie) | 43 | 42 | 1 (`res#202`) | 42 | 0 | `res#202` blocked by `FROM` collision; `res#210` & `res#223` duplicate titles (*Director [Behind the Scenes]*); `res#195–201,203–208` Oscars/BAFTA speeches -> `featurette`; `res#234` *Cast Interviews* -> `featurette` |

---

## 3. Show / Franchise False Positives & Episode-Target Collisions

### 3.1 Critical Show Misattribution (`FROM` Stealing `Fallout`)
- **Record:** `res#065` (`cand_id=65`, `remote_mapping_id=map_79516bf341ca4d3eb20168836ce07e02`)
  - **Seed Work:** `Fallout` (`tmdb:106379`)
  - **Matched Work (WRONG):** `FROM` (`tmdb:124364`) — `season:aired:1`, `category=breakdown`, `subcategory=behind_the_scenes`
  - **Video Title:** `"Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]"`
  - **YouTube URL:** `https://www.youtube.com/watch?v=X7x3dsyh480`
  - **Confidence & State:** `media_conf=0.9800`, `target_conf=0.9500`, `cat_conf=0.9700`, `composite_confidence=0.9672` (`high_confidence`, `approved` on staging!)
  - **Signals Stored in `matching_evidence`:**
    - `index (+0.9400)`: `exact title/alias match "FROM"`
    - `episodes (+0.0300)`: `TV coordinate anchored to work title`
    - `creator (+0.0100)`: `verified channel`
    - `episodes (+0.1200)`: `extracted season target S01 (season 1)`
  - **Root Cause (v1):** `FROM` (`124364`) was imported from `data/shows.staging.yaml` with `require_disambiguation: false`, and v1 lacked prepositional syntax filtering on `"From <NP> to <NP>"` while normalizing `"From"` identically to `"FROM"`. As stored in `matching_evidence`, `FROM` received `media_conf=0.9800` (`0.9400 + 0.0300 + 0.0100`), `target_conf=0.9500` (`+0.1200` for `season 1`), and `cat_conf=0.9700`, producing `composite_confidence=0.9672` (`high_confidence`) and winning despite `res#065` having seed work `Fallout`.
  - **v2 Behavior (measured on scratch copy):** v2 disqualifies `FROM` via prepositional syntax (`from X to Y` / non-title usage) and correctly matches `Fallout` (`106379`, `season:aired:1`, `manual_review` at `0.8924`).

### 3.2 `FROM` Cross-Franchise Collision Blocking Valid Works (False Negatives)
In v1, the exact same unguarded `"from"` -> `FROM` (`124364`) match collided with the real seed show in two other records, causing v1's multi-candidate collision check to reject both as `"ambiguous"`:
- **`res#099` (`The Lord of the Rings: The Rings of Power`)**: `"The Lord of the Rings: The Rings of Power — Stories from the Legendarium Featurette"` (`https://www.youtube.com/watch?v=xaSZNPscvFU`) -> rejected by v1 with `cross-franchise collision between "The Lord of the Rings: The Rings of Power" and "FROM" without clear primary show`. (v2 matches `The Lord of the Rings: The Rings of Power`, `series:aired`, `0.9436` `manual_review`).
- **`res#202` (`Oppenheimer`)**: `"Cillian Murphy drew inspiration from David Bowie to play Oppenheimer | EE BAFTA Film Awards 2024 [Featurette]"` (`https://www.youtube.com/watch?v=4BefYJQWxoU`) -> rejected by v1 with `cross-franchise collision between "Oppenheimer" and "FROM" without clear primary show`. (v2 matches `Oppenheimer`, `movie:aired`, `0.9700` `high_confidence`).

### 3.3 False Episode-Level Narrowing via Fuzzy Episode Title Match
- **Record:** `res#079` (`remote_mapping_id=map_687ab7a84d2f42eaac1958a696348e0a`)
  - **Video Title:** `"Fallout Season 1 Fallout — Walton Goggins Becoming The Ghoul (Featurette)"` (`https://www.youtube.com/watch?v=pW02WpC8y0o`)
  - **Predicted Target:** `episode:aired:1:4` (`through_episode`, `s=1, e=4`, `comp_conf=0.9651`, `approved`)
  - **Signal:** `episodes (+0.1500): season 1 narrowed to S01E04 via fuzzy phrase episode title match "The Ghouls" (0.87)`
  - **Issue:** "The Ghoul" is the lead character played by Walton Goggins across the entire season; S01E04 happens to be titled *"The Ghouls"*. Fuzzy-matching `"The Ghoul"` -> `"The Ghouls"` falsely narrows a season-wide character makeup/featurette video to Episode 4 (still present in v2 at `0.9651`).

### 3.4 v2 Regression Observed During Audit (`res#057`)
- **Record:** `res#057` (`Fallout`, `pending_local` under v1 at `0.9304`)
  - **Video Title:** `"Ella Purnell was just a little jealous of Aaron Moten's Fallout Power Armour [Featurette]"` (`https://www.youtube.com/watch?v=PpbFSjMZcbs`)
  - **Issue:** Under v2 `reindex --dry-run`, `res#057` drops to `unmatched` because `syntax.go`'s `detectLongerCapitalizedPhrase` sees capitalized `"Fallout Power Armour"` and disqualifies `"Fallout"` even though `"Ella Purnell"` is a confirmed `Fallout` show cue (`hasShowCue=true`). Reported honestly as a v2 over-filtering regression.

---

## 4. Classification False Positives (`featurette` Over-Tagging)

TMDB video titles commonly append `[Featurette]` or `(Featurette)` to promotional announcements, award speeches, Q&As, interviews, and trailers. In v1, `classificationRules` matched `"featurette"` (`0.95`) before `trailer` (`0.95`/`0.92`), `teaser`/`announcement`, `interview`/`q&a`, `breakdown`, and `theory`, resulting in **134/221 (60.6%)** matched records being labeled `featurette` (and mapped to ExtrasDB `category=breakdown` under `map_all_compatible`, `deferred_v1=0`):

| Misclassified Group | Count (Matched / Pending) | Verbatim Examples (Mapping ID, Title, URL, v1 -> Expected) |
| --- | ---: | --- |
| **Book / Promo Trailers** | 1 approved | `map_e9e3d32ff4a24f9d9a5b1e8090b157a7` (`0.968`): *"Severance Season 2 Severance — The You You Are Book Trailer (Featurette)"* (`18tEP1gqHEY`) — `featurette` -> should be `trailer` (`deferred_v1=1`; fixed in v2). |
| **Renewals & Cast Announcements** | 3 approved + 6 pending | `map_dd74e679ce53415996343450d3ae7c08` (`0.976`): *"Severance — Season 3 Renewal [Featurette]"* (`Ydp7cNF5p74`); `map_b7424c3896f94aa980ff53ef6dce4a5b` (`0.976`): *"Dexter: Resurrection — Season 2 Special Announcement from Michael C. Hall [Featurette]"* (`syzDZLrt4yU`); `map_80b1d092836d4b919afd7b200236e099` (`0.976`): *"FROM — Season 4 Announcement [Featurette]"* (`UEFbQxdZu_Y`); plus `res#145–150` (`Dexter: Resurrection` cast announcements, `pending_local`). Should be `teaser`/`other` (`deferred_v1=1`). |
| **Release / Streaming Promos** | 2 approved | `map_9a8b7a90affd4ae7a211df9731c9b5bd` (`0.976`): *"Severance — Why don't we get more acquainted? Now, it's your turn - Season 2 Now Streaming [Featurette]"* (`jcsDTUxpc_g`); `map_c863e93ff16446aaa0a38cbd2f92ed02` (`0.976`): *"The Lord of the Rings: The Rings of Power Season 1 ... — Out Now (Featurette)"* (`4EnUL0ZMeRw`). Should be `teaser` (`deferred_v1=1`). |
| **Interviews & Cast Q&As** | 7 approved (`6` `featurette`, `1` `behind_the_scenes`) + 1 pending | `map_f77accd307884dc0a165ea6c76ce93ad` (`0.968`): *"The Last of Us — Pedro Pascal & Bella Ramsey Interview With Kareem Rahma - Season 2 [Featurette]"* (`Wp6GNVGC4q8`); `map_116616f48bcc4c138cfc9f8888394624` (`0.968`): *"...Rapid Fire Q&A with the Cast (Featurette)"* (`g7kJ3byjOtA`); `map_11c79a5c51f148458ff308195c83ba9f` (`0.968`): *"...MobLand Interview (Featurette)"* (`jiKgOZyUvpc`); `map_31c3948d112a4851a581607d3723c3f3` (`0.9708`): *"Zendaya, Timothée Chalamet, & The Cast Of Dune: Part Two Q&A [Featurette]"* (`lXg_fpfAlaE`); `map_c03b547cf5a7411f972543df4e68478c` (`0.962`): *"Oppenheimer — Christopher Nolan & Cast Interviews [Featurette]"* (`wearzXv7WIE`); `map_b18317e8bbae44d189e78288cd2b08ba` (`0.976`) & `res#032` (*Troy Baker Talks...*); `map_cb647b76f9724cf7b7d2ebc17bd3b45c` (`0.968`, *"Interview with Director Jonathan Nolan (Behind the Scenes)"* -> `behind_the_scenes`). Should be `interview` (`deferred_v1=1`; v2 fixes 5 explicit `interview`/`q&a` titles). |
| **Fan Theories & Scene Breakdowns** | 2 approved | `map_29fc7364b7124c998785a16825b1e38f` (`0.968`): *"Severance Season 2 Severance — The Cast Breaks Down Fan Theories - Theoretically (Featurette)"* (`Vo_E3TsWvys`) -> should be `theory`; `map_4994476ecb5a4291ba55504a297ca886` (`0.9708`): *"Dune: Part Two — Scene Breakdown with Denis Villeneuve [Featurette]"* (`QzQynLEyzKA`) -> should be `breakdown` (both fixed in v2). |
| **Award Speeches / Press Room Clips** | 20 approved + 1 pending | `Dune: Part Two` Oscars/BAFTA speeches (`map_5f028a8fb8f74b43a3afd88c3fe618df`, `map_564426d492974a798a20a607c1cd4dc0`, `map_58627e9393484856ab42ab6e38864ba3`, `map_ed84626d8d63478c9d672f9c58801224`); `Oppenheimer` Oscars/BAFTA speeches (`res#195–201`, `res#203–208`); BAFTA clips (`map_16295f6ff76d46d78e99f1035848487c`, `map_8ffb655d50c5425c87164d5176ca3882`, `map_1af09d80467942dd855c12727a8f3d1d`, `res#115`). Should be `other` or `interview` (`deferred_v1=1`). |
| **Promotional Skits / Social Games** | 20 approved | `Fallout` *Fake Talkshow* (`res#088–090,094–095`), *Favorite Holiday Movies* (`res#091`), *Cast Plays Pictionary/Quiz/This or That* (`res#111,113,132,185`), *Try Mushrooms* (`res#055`), *Get To Know Me* (`res#035,039,041,050`), *Guess That Line* (`res#034,036`), *Today is hot* (`res#006`), *IMAX Behind the Frame Clip* (`map_dc753a0295574fc5b9906c9e3711083c`), *In Conversation With Nolan & Villeneuve* (`map_24a00d7503d3494cb0346be74c79c823`). |

---

## 5. Spoiler Boundary & Target Scope Bugs

| Severity | Remote Mapping / Res | Video Title & URL | Stored Prediction (`live_staging.db`) | Defect Description |
| --- | --- | --- | --- | --- |
| **Critical** | `map_16295f6ff76d46d78e99f1035848487c` (`res#045`) | *"The Last of Us Season 2 Craig Mazin on why Kaitlyn Dever was the perfect Abby & The Last of Us Part III... \| BAFTA (Featurette)"* (`__flfZc9JCc`) | `season:aired:2`, `through_season: 2`, `conf=0.976` (`approved`) | Discusses *The Last of Us Part III* (future storyline / unadapted installment beyond Season 2); must be `spoiler_status=unknown` (`manual_review`). Fixed in v2 (`unknown`, `0.92`). |
| **High** | `map_7130387681dd4d66a0ecd8222ed6fb11` (`res#023`) | *"The Last of Us Season 1 The Last of Us Behind the Scenes Compilation - From Video Game to Show (Behind the Scenes)"* (`D0ketyV3k8U`) | `season:aired:1`, `through_season: 1`, `conf=0.976` (`approved`) | Cross-medium compilation (`From Video Game to Show` + `Compilation`, published `2025-04-13` during S2); may spoil game/later arcs. Must be `spoiler_status=unknown`. Fixed in v2 (`unknown`, `0.92`). |
| **High** | `map_c8727b30be014df491b5bbf7151c8fd7` (`res#038`) | *"The Last of Us Season 1 Troy Baker Answers The Last Of Us Questions Part 2 (Featurette)"* (`6_kEgflx4yQ`) | `season:aired:1`, `through_season: 1`, `conf=0.976` (`approved`) | References `Part 2` (game Part II / TV Season 2) while tagged `through_season: 1`. Fixed in v2 (`unknown`, `0.92`). |
| **High** | `map_dab3b9815e1948a5951dc2729d0139e8` (`res#162`) | *"MobLand — Get Ready For Season 2 - Recap"* (`OqrftADDx_A`, pub `2026-09-17`) | `season:aired:2`, `through_season: 2`, `conf=0.974` (`approved`) | Published 1 day **before** Season 2 premiered (`2026-09-18`); `"Get Ready For Season 2 - Recap"` recaps **Season 1** (`season:aired:1` / `through_season: 1`), NOT Season 2. Still unresolved in v2. |
| **High** | `map_dd74e679ce53415996343450d3ae7c08` (`res#021`) | *"Severance — Season 3 Renewal [Featurette]"* (`Ydp7cNF5p74`, pub `2025-03-21`) | `season:aired:3`, `through_season: 3`, `conf=0.976` (`approved`) | `Severance` Season 3 has `episode_count=0`, `is_complete=0` in `seasons_episodes` (renewal notice only). |
| **Medium** | `map_b7424c3896f94aa980ff53ef6dce4a5b` (`res#155`) | *"Dexter: Resurrection — Season 2 Special Announcement from Michael C. Hall [Featurette]"* (`syzDZLrt4yU`, pub `2025-10-08`) | `season:aired:2`, `through_season: 2`, `conf=0.976` (`approved`) | Season 2 announcement released 13 months before S2 (`2026-11-01..2027-01-03`). v2 demotes to `manual_review` (`0.92`) via `teaser` category. |
| **Medium** | `map_80b1d092836d4b919afd7b200236e099` (`res#159`) | *"FROM — Season 4 Announcement [Featurette]"* (`UEFbQxdZu_Y`, pub `2024-11-22`) | `season:aired:4`, `through_season: 4`, `conf=0.976` (`approved`) | Season 4 announcement published 17 months before S4 premiere (`2026-04-19`). v2 demotes to `manual_review` (`0.92`) via `teaser` category. |
| **Low** | `res#115` (unlocked `manual_review`) | *"The Lord of the Rings: The Rings of Power — Chitty Chitty Bang Bang has a surprising influence on Rings of Power Season 2's Sauron \| BAFTA [Featurette]"* (`Z9tAX-94UPs`) | `series:aired`, `spoiler=unknown`, `conf=0.9436` | Possessive `"Season 2's"` broke `reSeasonOnly` token boundary, falling back to `series:aired` instead of `season:aired:2`. |

---

## 6. Unmatched False Negatives (All 16 Records in `live_staging.db`)

Every single one of the **16** unmatched rows in `data/live_staging.db` is a genuine official TMDB video for its seed work that v1 wrongly dropped:

| Res ID | Seed Work | Title & YouTube ID | Measured v1 Rejection Reason (`4399f65`) | v2 Result (`reindex`) |
| --- | --- | --- | --- | --- |
| `res#087` | Fallout | *"Fallout — Season Two - New Vegas Featurette"* (`0hKMusMQ7AE`) | `video game content cue ("new vegas")` | `Fallout` `season:aired:2` (`0.976`, `high_conf`) |
| `res#099` | Rings of Power | *"The Lord of the Rings: The Rings of Power — Stories from the Legendarium Featurette"* (`xaSZNPscvFU`) | `cross-franchise collision between "...Rings of Power" and "FROM" without clear primary show` | `Rings of Power` `series:aired` (`0.9436`, `manual_review`) |
| `res#202` | Oppenheimer | *"Cillian Murphy drew inspiration from David Bowie to play Oppenheimer \| EE BAFTA Film Awards 2024 [Featurette]"* (`4BefYJQWxoU`) | `cross-franchise collision between "Oppenheimer" and "FROM" without clear primary show` | `Oppenheimer` `movie:aired` (`0.9700`, `high_conf`) |
| `res#019` | Severance | *"Severance Season 2 Severance — An Elevator Pitch with Adam Scott, Britt Lower & Ben Stiller (Featurette)"* (`zJ0XWPHlo9M`) | `pre-air mismatch: 2024-12-20 is 27 days before Season 2 premiere (2025-01-16)` | `Severance` `season:aired:2` (`0.976`, `high_conf`) |
| `res#097` | Fallout | *"Fallout Season 2 ... Fav Halloween Movies - S2 (Featurette)"* (`paZZnuLvwJs`) | `pre-air mismatch: 2025-10-31 is 46 days before Season 2 premiere (2025-12-16)` | `Fallout` `season:aired:2` (`0.976`, `high_conf`) |
| `res#098` | Fallout | *"Fallout — Nothing's ever felt this ghoul'd. Season 2 is a wrap. [Behind the Scenes]"* (`m3BIswlSut8`) | `pre-air mismatch: 2025-05-08 is 222 days before Season 2 premiere (2025-12-16)` | `Fallout` `season:aired:2` (`0.976`, `high_conf`) |
| `res#121` | Rings of Power | *"The Lord of the Rings: The Rings of Power Season 2 ... — The Ballad of Damrod (Behind the Scenes)"* (`MBYUs0u3r2w`) | `pre-air mismatch: 2024-08-08 is 21 days before Season 2 premiere (2024-08-29)` | `Rings of Power` `season:aired:2` (`0.976`, `high_conf`) |
| `res#122` | Rings of Power | *"The Lord of the Rings: The Rings of Power Season 2 ... — Forging The Rings (Behind the Scenes)"* (`7WYJKfMHX7s`) | `pre-air mismatch: 2024-07-30 is 30 days before Season 2 premiere (2024-08-29)` | `Rings of Power` `season:aired:2` (`0.976`, `high_conf`) |
| `res#123` | Rings of Power | *"The Lord of the Rings: The Rings of Power Season 2 ... — Call To Adventure (Behind the Scenes)"* (`MJHNc8Ht7QE`) | `pre-air mismatch: 2024-07-29 is 31 days before Season 2 premiere (2024-08-29)` | `Rings of Power` `season:aired:2` (`0.976`, `high_conf`) |
| `res#124` | Rings of Power | *"The Lord of the Rings: The Rings of Power — A Look Inside Season 2 [Behind the Scenes]"* (`pL02_uTRBKw`) | `pre-air mismatch: 2024-05-14 is 107 days before Season 2 premiere (2024-08-29)` | `Rings of Power` `season:aired:2` (`0.976`, `high_conf`) |
| `res#125` | Rings of Power | *"The Lord of the Rings: The Rings of Power Season 3 ... — "Many Faces" Featurette (Featurette)"* (`4h_mLMqThQE`) | `pre-air mismatch: 2026-10-22 is 20 days before Season 3 premiere (2026-11-11)` | `Rings of Power` `season:aired:3` (`0.976`, `high_conf`) |
| `res#126` | Rings of Power | *"The Lord of the Rings: The Rings of Power — The Creatures of Season 3 [Behind the Scenes]"* (`kbl2owGSo7A`) | `pre-air mismatch: 2026-07-27 is 107 days before Season 3 premiere (2026-11-11)` | `Rings of Power` `season:aired:3` (`0.976`, `high_conf`) |
| `res#127` | Rings of Power | *"The Lord of the Rings: The Rings of Power — Something stirs on set. Season 3 is underway. [Featurette]"* (`0nLz8OU3U4k`) | `pre-air mismatch: 2025-08-01 is 467 days before Season 3 premiere (2026-11-11)` | `Rings of Power` `season:aired:3` (`0.976`, `high_conf`) |
| `res#135` | Tulsa King | *"Tulsa King — Get Ready for Season 4 - Recap"* (`N7qyG6XR__w`) | `pre-air mismatch: 2026-09-27 is 19 days before Season 4 premiere (2026-10-16)` | `Tulsa King` `season:aired:4` (`0.974`, `high_conf` — target inversion remains) |
| `res#153` | Dexter: Resurrection | *"Dexter: Resurrection Season 1 Get Ready For Dexter: Resurrection - Recap (Recap)"* (`FLRi0mqcej4`) | `pre-air mismatch: 2025-06-25 is 18 days before Season 1 premiere (2025-07-13)` | `Dexter: Resurrection` `season:aired:1` (`0.974`, `high_conf`) |
| `res#154` | Dexter: Resurrection | *"Dexter: Resurrection Season 2 Dexter: Resurrection — New York Comic Con Panel (Featurette)"* (`fA1RIbB-0XE`) | `pre-air mismatch: 2026-10-08 is 24 days before Season 2 premiere (2026-11-01)` | `Dexter: Resurrection` `season:aired:2` (`0.976`, `high_conf`) |

---

## 7. Duplicate & Near-Duplicate Audit

- **Exact URL duplicates:** `0` (`canonical_url` is unique across all 237 resources).
- **Exact title duplicates (distinct YouTube video IDs on TMDB):**
  - `res#210` (`https://www.youtube.com/watch?v=kyXNephyqL0`, pub `2024-01-09`, `map_f7aeccea8ee34e3a873a3b9c1eccb3ab`) vs `res#223` (`https://www.youtube.com/watch?v=mG5rlu6LTO0`, pub `2023-12-11`, `map_205199a9c4eb4bca92e39bff8a0b74cf`) — both titled `"Oppenheimer — Director [Behind the Scenes]"` and both approved on staging (`0.97`).
- **Near-duplicate titles (distinct YouTube video IDs):**
  - `res#227` (`HkHWSvZUPy8`, `"Oppenheimer — Score [Behind the Scenes]"`, `map_f2a68b755e32432eb5c6f4da293295df`) vs `res#231` (`SJXNUJS5TU8`, `"Oppenheimer — The Score [Behind the Scenes]"`, `map_a45f5774171743aa98eaaeda9221034b`).
  - `res#015` (`DtSv9DiZOUA`, `"Severance — Season 1 Recap, Courtesy of Lumon"`, `map_248dd60d70724ea589e89885d46f6999`) vs `res#020` (`ycnZy5I32Io`, `"Severance — Season 1 Recap"`, `map_358bb1f93f4240a384bc8cdfd5162f2f`) — legitimately distinct videos, though one is a shorter/alternate recap.

---

## 8. Confidence Calibration Notes

In `data/live_staging.db` (v1), `composite_confidence` values are sharply bimodal and over-confident:
- **198/221 (89.6%)** matched candidates landed in `[0.9620, 0.9788]`, including `map_79516bf341ca4d3eb20168836ce07e02` (`FROM` stealing `Fallout` at `0.9672`), `map_16295f6ff76d46d78e99f1035848487c` (`TLOU Part III` at `0.9760`), and `map_e9e3d32ff4a24f9d9a5b1e8090b157a7` (`Book Trailer` at `0.9680`).
- **Why v1 over-scored:**
  1. `FROM` (`124364`) lacked `require_disambiguation` and prepositional syntax filtering, so matching lowercase `"From"` yielded `media_conf=0.9800`.
  2. `composite = 0.80 * (0.55*media + 0.45*target) + 0.20 * category` had no per-dimension gate on `media_conf`, `coord_conf`, `category_conf`, or `spoiler_conf` (`0.95` was exceeded whenever `season` or `movie` target resolved cleanly).
  3. TMDB's `[Featurette]` suffix gave `category_conf=0.97` even when competing cues (`Trailer`, `Announcement`, `Q&A`, `Interview`, `Theories`) were present in the title.
- **v2 Calibration Improvement (`reindex --dry-run` on unlocked scratch copy):**
  - `res#065` clears `FROM` and recovers `Fallout` in `manual_review` (`0.8924`).
  - `res#023`, `res#038`, `res#045` drop from `high_confidence` (`0.976`) to `manual_review` (`0.9200`) with `spoiler_status=unknown`.
  - `res#011`, `res#013`, `res#155`, `res#159` drop from `high_confidence` (`0.968–0.976`) to `manual_review` (`0.9200`) with corrected subcategories (`trailer`, `theory`, `teaser`).
  - **15 of 16** unmatched v1 false negatives are recovered (`14` `high_confidence`, `1` `manual_review`).
  - Remaining gaps to track honestly: `res#057` drops unmatched in v2; `res#079` still fuzzy-narrows to `S01E04`; `res#162` & `res#135` still target the upcoming season in `"Get Ready for Season N - Recap"`; `res#168–171, 195–201, 203–208` awards clips still classify as `featurette` due to TMDB's literal `[Featurette]` suffix.

---

## 9. Reversible Moderation Remediation Plan

> [!CAUTION]
> **Non-Destructive Policy:** NEVER permanently delete records or remote mappings from staging/production D1 or local SQLite. All remediation MUST use reversible status transitions (`withdrawn` / `rejected` / moderation edits) plus `human_override_locked=1` synchronization so future indexing runs cannot resurrect bad associations.

1. **Quarantine / Withdraw False Show Match (Immediate):**
   - Withdraw `map_79516bf341ca4d3eb20168836ce07e02` (`res#065`, `"Fallout — From Vaults to Wasteland..."` wrongly attached to `FROM` `124364`) on ExtrasDB via reviewer moderation (`review_state='withdrawn'` or `'rejected'`).
   - Run `extrasdb-indexer sync` so `live_staging.db` marks that mapping `human_override_locked=1`.
   - Submit the corrected `Fallout` (`106379`) `season:aired:1` association under a distinct idempotency key after v2 validation.
2. **Demote / Correct Spoiler Boundaries on Approved `TLOU` & Un-Aired Records:**
   - Update `map_16295f6ff76d46d78e99f1035848487c` (`res#045`, *Part III*), `map_7130387681dd4d66a0ecd8222ed6fb11` (`res#023`, *Compilation*), and `map_c8727b30be014df491b5bbf7151c8fd7` (`res#038`, *Part 2*) to `spoiler_status='unknown'` (or withdraw pending human review).
   - Correct `map_dab3b9815e1948a5951dc2729d0139e8` (`res#162`, *MobLand Get Ready For Season 2 - Recap*) target & spoiler boundary from `season:aired:2` -> `season:aired:1` (`through_season=1`).
   - Withdraw or set `spoiler_status='unknown'` on unreleased renewal/announcement targets (`map_dd74e679ce53415996343450d3ae7c08` *Severance S3 Renewal*, `map_b7424c3896f94aa980ff53ef6dce4a5b` *Dexter S2 Announcement*, `map_80b1d092836d4b919afd7b200236e099` *FROM S4 Announcement*), and reclassify `map_e9e3d32ff4a24f9d9a5b1e8090b157a7` (`The You You Are Book Trailer`) as `trailer` (`deferred_v1` / non-breakdown).
   - Review `map_687ab7a84d2f42eaac1958a696348e0a` (`res#079`, *Becoming The Ghoul*) and widen target from `episode:aired:1:4` -> `season:aired:1`.
3. **Sync Reviewer Locks & Reindex Unlocked Queue with Matching v2:**
   - Run `extrasdb-indexer sync` to lock all reviewer-moderated rows (`human_override_locked=1`).
   - Run `extrasdb-indexer reindex --dry-run` to inspect diffs on all remaining unlocked rows (including the 16 previously unmatched rows and 23 `manual_review` rows), then apply with `extrasdb-indexer reindex --apply` and validate via `extrasdb-indexer submit` (dry-run first).
4. **Deduplicate & Triage Promo/Award Clips:**
   - Keep `map_205199a9c4eb4bca92e39bff8a0b74cf` / withdraw duplicate `map_f7aeccea8ee34e3a873a3b9c1eccb3ab` (or verify whether `kyXNephyqL0` vs `mG5rlu6LTO0` is a distinct video) and withdraw non-extra awards press-room clips (`map_5f028a8...`, `res#195–208`) or reclassify them to `other` (`deferred_v1`) per editorial policy.
