-- ExtrasDB Indexer Local SQLite Schema v2 (additive migration)
-- Preserves all v1 data and adds Matching v2 traces, calibrated outcome metadata,
-- TMDB artwork/context metadata, resource thumbnails, and human correction locks.

ALTER TABLE catalogue_items ADD COLUMN require_disambiguation_override INTEGER;
ALTER TABLE catalogue_items ADD COLUMN poster_path TEXT NOT NULL DEFAULT '';
ALTER TABLE catalogue_items ADD COLUMN backdrop_path TEXT NOT NULL DEFAULT '';
ALTER TABLE catalogue_items ADD COLUMN overview TEXT NOT NULL DEFAULT '';
ALTER TABLE catalogue_items ADD COLUMN vote_average REAL NOT NULL DEFAULT 0;
ALTER TABLE catalogue_items ADD COLUMN popularity REAL NOT NULL DEFAULT 0;
ALTER TABLE catalogue_items ADD COLUMN status TEXT NOT NULL DEFAULT '';
ALTER TABLE catalogue_items ADD COLUMN context_keywords_json TEXT NOT NULL DEFAULT '[]';

ALTER TABLE seasons_episodes ADD COLUMN overview TEXT NOT NULL DEFAULT '';
ALTER TABLE seasons_episodes ADD COLUMN still_path TEXT NOT NULL DEFAULT '';
ALTER TABLE seasons_episodes ADD COLUMN poster_path TEXT NOT NULL DEFAULT '';
ALTER TABLE seasons_episodes ADD COLUMN runtime INTEGER;

ALTER TABLE discovered_resources ADD COLUMN thumbnail_url TEXT NOT NULL DEFAULT '';

ALTER TABLE candidate_associations ADD COLUMN match_outcome TEXT NOT NULL DEFAULT 'single';
ALTER TABLE candidate_associations ADD COLUMN match_trace_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE candidate_associations ADD COLUMN human_corrected INTEGER NOT NULL DEFAULT 0 CHECK (human_corrected IN (0, 1));

ALTER TABLE api_usage ADD COLUMN cost_usd REAL NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_candidates_match_version ON candidate_associations(match_version, id);
CREATE INDEX IF NOT EXISTS idx_resources_match_version ON discovered_resources(match_version, id);
