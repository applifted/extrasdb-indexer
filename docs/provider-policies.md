# External Provider Compliance & Policies

This document records verified terms, quota mechanics, data retention rules, and architectural safeguards for external data sources integrated with `extrasdb-indexer`. Live external discovery paths remain **disabled by default** (`providers.tmdb.enabled: false`, `providers.youtube.live_enabled: false`, `providers.youtube.targeted_search_enabled: false`) until credentials, attribution UI, and explicit operator sign-off are verified.

---

## 1. TMDB API (The Movie Database)

### Verified Policy Terms
- **Mandatory attribution**: Applications using TMDB API data must prominently credit TMDB with the official notice (`"This product uses the TMDB API but is not endorsed or certified by TMDB."`) and display any approved TMDB mark less prominently than the application's own branding. Third-party sub-feeds (e.g., watch providers from JustWatch) carry separate attribution requirements where displayed.
- **Caching & periodic refresh**: Short-to-medium-term caching of API responses is permitted and encouraged to avoid redundant requests, provided cached metadata is refreshed periodically so it stays aligned with community updates. Permanent mirroring of the full TMDB database is prohibited.
- **No bulk redistribution or AI/ML training**: TMDB data may not be packaged, dumped, or redistributed as a standalone downloadable dataset to third parties, nor used to train machine learning / LLM corpora without explicit commercial licensing.
- **Rate limits & commercial licensing**: TMDB enforces rate-limiting protections (historically a ~50 requests/second soft ceiling; applications must throttle and handle `429 Too Many Requests` / `Retry-After`). Standard API keys are free strictly for non-commercial use; commercial usage requires contacting TMDB (`sales@themoviedb.org`).

### Safeguards Implemented in `extrasdb-indexer`
- **Disabled by default**: `providers.tmdb.enabled` defaults to `false`; `TMDB_API_KEY` is read strictly from environment variables and redacted in all logs.
- **Bounded rate limiting & caching**: Configurable token-bucket rate limit (default conservative `4 req/s`, burst `8`), response expiry markers (`metadata_expires_at` via `catalogue.metadata_ttl_hours`, default `168h` / 7 days) so cached metadata refreshes cleanly without bulk archival.
- **Minimal metadata footprint & no bulk dumps**: Only the explicitly configured catalogue works (`initial_limit: 10`, `auto_expand: false`) are fetched and normalized locally (`works`, `seasons_episodes`, TMDB videos). Raw TMDB payloads are excluded from CSV/Markdown/JSON pilot reports.
- **Never shipped to public ExtrasDB endpoints**: Public ExtrasDB `/v1/*` APIs and static pages store only curator-supplied `display_name`, `release_year`, and canonical outbound video URLs—not TMDB synopses, posters, ratings, or bulk episode dumps.

---

## 2. YouTube Data API v3 & WebSub Services

### Verified Policy Terms
- **30-calendar-day limit on Non-Authorized Data (Policy III.E.4)**: API clients may temporarily store non-authorized YouTube API data (public video titles, descriptions, channel names, view statistics, publish dates) only as long as necessary and **for no longer than 30 calendar days (`720` hours)**. After 30 calendar days, stored API data must either be deleted/redacted or refreshed via an API request.
- **Aggregation prohibition**: Developers must not aggregate or combine YouTube API data across independent channels/content owners into a unified public database or index without explicit authorization from YouTube or matching single-owner licensing.
- **No mirroring, downloading, or offline playback**: Downloading, caching, or re-hosting audio/video streams from YouTube is strictly prohibited. Storing only a video ID does not by itself satisfy aggregation or retention rules.
- **Quota accounting & isolated `search.list` bucket**: New Google Cloud projects default to `10,000` quota units/day resetting at midnight Pacific Time, with **`search.list` constrained to a separate restrictive daily bucket** (~100 calls/day default) compared with `1` unit/call from the general pool for `channels.list`, `playlistItems.list`, and `videos.list`. Pagination pages incur full per-call quota costs. Creating multiple projects to multiply quota violates Google Cloud / YouTube Developer Terms.
- **Official WebSub push notifications**: Rather than polling `search.list`, channel monitoring uses YouTube's WebSub topic (`https://www.youtube.com/xml/feeds/videos.xml?channel_id={CHANNEL_ID}` on `https://pubsubhubbub.appspot.com`) pushed to `/webhooks/youtube` during `serve`, combined with low-cost `playlistItems.list` reconciliation when `YOUTUBE_API_KEY` is configured. Note: direct HTTP `GET` requests to `/xml/feeds/videos.xml?channel_id=...` currently return a static WebSub topic stub without `<entry>` items, so WebSub push callbacks or YouTube Data API v3 are required for live channel updates.

### Safeguards Implemented in `extrasdb-indexer`
- **Restricted paths off by default**: Both `providers.youtube.live_enabled` and `providers.youtube.targeted_search_enabled` default to `false`.
- **Hard 30-day retention cap (`1..720` hours)**: `config.Validate()` rejects `non_authorized_ttl_hours > 720`. Every YouTube resource row sets `metadata_expires_at`, and `PruneExpiredProviderMetadata` redacts expired raw YouTube titles, descriptions, channel labels, and JSON payloads automatically on `prune-expired` and `serve` cycles—while keeping independently verified `canonical_url` pointers, `candidate_associations` review locks, and `matching_evidence` intact.
- **Raw metadata isolated from exports**: Pilot review CSV (`review-candidates.csv`) and reports exclude raw YouTube API blobs (`raw_metadata_json`, `description_excerpt`) so restricted provider fields are never exported.
- **Channel verification & quota guards**: Creator-first discovery resolves and verifies canonical `UC...` channel IDs (`channels.list` + uploads `playlistItems.list`), refusing to trust unverified display-name matches. `api_usage` tracks daily UTC calls/units per bucket (`general`, `search`) and halts before exceeding configured ceilings (`daily_quota_limit`, `daily_search_call_limit`).
- **Compliant alternative sources**: Always supports offline/local JSONL submissions (`providers.jsonl`) and independently curated creator feeds without touching YouTube API quotas or scraping webpages.
