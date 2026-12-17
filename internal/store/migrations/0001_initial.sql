-- ExtrasDB Indexer Local SQLite Schema v1
-- Enforces strict foreign keys, non-nullable target keys, and raw-vs-candidate separation.

CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS catalogue_items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  provider TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tv', 'movie')),
  external_id TEXT NOT NULL,
  title TEXT NOT NULL,
  original_title TEXT NOT NULL DEFAULT '',
  display_name TEXT NOT NULL,
  release_year INTEGER,
  origin_country TEXT NOT NULL DEFAULT '',
  original_language TEXT NOT NULL DEFAULT '',
  aliases_json TEXT NOT NULL DEFAULT '[]',
  exclude_terms_json TEXT NOT NULL DEFAULT '[]',
  external_ids_json TEXT NOT NULL DEFAULT '{}',
  require_disambiguation INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  metadata_source TEXT NOT NULL DEFAULT 'manual',
  metadata_fetched_at TEXT NOT NULL DEFAULT '',
  metadata_expires_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (provider, kind, external_id)
);

CREATE INDEX IF NOT EXISTS idx_catalogue_enabled ON catalogue_items(enabled, id);

CREATE TABLE IF NOT EXISTS seasons_episodes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  catalogue_item_id INTEGER NOT NULL REFERENCES catalogue_items(id) ON DELETE CASCADE,
  season_number INTEGER NOT NULL,
  episode_number INTEGER NOT NULL DEFAULT 0,
  is_season_record INTEGER NOT NULL DEFAULT 0 CHECK (is_season_record IN (0, 1)),
  is_special INTEGER NOT NULL DEFAULT 0 CHECK (is_special IN (0, 1)),
  title TEXT NOT NULL DEFAULT '',
  original_title TEXT NOT NULL DEFAULT '',
  air_date TEXT NOT NULL DEFAULT '',
  ordering TEXT NOT NULL DEFAULT 'aired',
  episode_count INTEGER NOT NULL DEFAULT 0,
  is_complete INTEGER NOT NULL DEFAULT 0 CHECK (is_complete IN (0, 1)),
  metadata_expires_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (catalogue_item_id, season_number, episode_number, is_season_record, ordering)
);

CREATE INDEX IF NOT EXISTS idx_seasons_episodes_lookup
  ON seasons_episodes(catalogue_item_id, is_season_record, season_number, episode_number);

CREATE TABLE IF NOT EXISTS sources (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_key TEXT NOT NULL UNIQUE,
  provider TEXT NOT NULL,
  kind TEXT NOT NULL,
  channel_id TEXT NOT NULL DEFAULT '',
  channel_verified INTEGER NOT NULL DEFAULT 0 CHECK (channel_verified IN (0, 1)),
  display_name TEXT NOT NULL,
  feed_url TEXT NOT NULL DEFAULT '',
  provenance TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  metadata_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS discovery_checkpoints (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  provider TEXT NOT NULL,
  source_key TEXT NOT NULL,
  scope_key TEXT NOT NULL,
  cursor_token TEXT NOT NULL DEFAULT '',
  last_published_at TEXT NOT NULL DEFAULT '',
  last_run_at TEXT NOT NULL,
  etag TEXT NOT NULL DEFAULT '',
  metadata_json TEXT NOT NULL DEFAULT '{}',
  UNIQUE (provider, source_key, scope_key)
);

CREATE TABLE IF NOT EXISTS discovered_resources (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  provider TEXT NOT NULL,
  provider_item_id TEXT NOT NULL,
  canonical_url TEXT NOT NULL,
  source_id INTEGER REFERENCES sources(id) ON DELETE SET NULL,
  source_kind TEXT NOT NULL,
  source_ref TEXT NOT NULL,
  permission_basis TEXT NOT NULL,
  seed_catalogue_item_id INTEGER REFERENCES catalogue_items(id) ON DELETE SET NULL,
  channel_id TEXT NOT NULL DEFAULT '',
  channel_title TEXT NOT NULL DEFAULT '',
  channel_verified INTEGER NOT NULL DEFAULT 0 CHECK (channel_verified IN (0, 1)),
  title TEXT NOT NULL,
  description_excerpt TEXT NOT NULL DEFAULT '',
  language TEXT NOT NULL DEFAULT 'en',
  published_at TEXT NOT NULL DEFAULT '',
  duration_seconds INTEGER,
  is_short INTEGER NOT NULL DEFAULT 0 CHECK (is_short IN (0, 1)),
  raw_metadata_json TEXT NOT NULL DEFAULT '{}',
  raw_metadata_redacted INTEGER NOT NULL DEFAULT 0 CHECK (raw_metadata_redacted IN (0, 1)),
  metadata_fetched_at TEXT NOT NULL DEFAULT '',
  metadata_expires_at TEXT NOT NULL DEFAULT '',
  processing_status TEXT NOT NULL DEFAULT 'new' CHECK (processing_status IN ('new', 'matched', 'unmatched', 'quarantined')),
  match_version INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (provider, provider_item_id)
);

CREATE INDEX IF NOT EXISTS idx_discovered_resources_status_id
  ON discovered_resources(processing_status, id);
CREATE INDEX IF NOT EXISTS idx_discovered_resources_expires
  ON discovered_resources(raw_metadata_redacted, metadata_expires_at);

CREATE TABLE IF NOT EXISTS candidate_associations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  resource_id INTEGER NOT NULL REFERENCES discovered_resources(id) ON DELETE CASCADE,
  catalogue_item_id INTEGER NOT NULL REFERENCES catalogue_items(id) ON DELETE CASCADE,
  target_scope TEXT NOT NULL CHECK (target_scope IN ('movie', 'series', 'season', 'episode')),
  target_season INTEGER,
  target_episode INTEGER,
  target_ordering TEXT NOT NULL DEFAULT 'aired',
  target_key TEXT NOT NULL,
  extra_targets_json TEXT NOT NULL DEFAULT '[]',
  category TEXT NOT NULL CHECK (category IN ('breakdown', 'recap', 'bloopers')),
  subcategory TEXT NOT NULL,
  deferred_v1_category INTEGER NOT NULL DEFAULT 0 CHECK (deferred_v1_category IN (0, 1)),
  spoiler_status TEXT NOT NULL CHECK (spoiler_status IN ('unknown', 'through_movie', 'through_season', 'through_episode')),
  spoiler_season INTEGER,
  spoiler_episode INTEGER,
  spoiler_uncertainty TEXT NOT NULL DEFAULT '',
  media_confidence REAL NOT NULL,
  target_confidence REAL NOT NULL,
  category_confidence REAL NOT NULL,
  spoiler_confidence REAL NOT NULL,
  composite_confidence REAL NOT NULL,
  decision_bucket TEXT NOT NULL CHECK (decision_bucket IN ('high_confidence', 'manual_review', 'unresolved')),
  submission_state TEXT NOT NULL DEFAULT 'pending_local' CHECK (
    submission_state IN ('pending_local', 'dry_run_ok', 'submitted', 'duplicate_remote', 'deferred_v1', 'skipped_unresolved', 'quarantined')
  ),
  remote_mapping_id TEXT NOT NULL DEFAULT '',
  remote_review_state TEXT NOT NULL DEFAULT '',
  remote_version INTEGER NOT NULL DEFAULT 0,
  remote_resource_disabled INTEGER NOT NULL DEFAULT 0 CHECK (remote_resource_disabled IN (0, 1)),
  human_override_locked INTEGER NOT NULL DEFAULT 0 CHECK (human_override_locked IN (0, 1)),
  lock_reason TEXT NOT NULL DEFAULT '',
  match_version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (resource_id, catalogue_item_id, target_key, category)
);

CREATE INDEX IF NOT EXISTS idx_candidates_bucket_id ON candidate_associations(decision_bucket, id);
CREATE INDEX IF NOT EXISTS idx_candidates_submit_id ON candidate_associations(submission_state, id);
CREATE INDEX IF NOT EXISTS idx_candidates_work_id ON candidate_associations(catalogue_item_id, id);
CREATE INDEX IF NOT EXISTS idx_candidates_remote_id ON candidate_associations(remote_mapping_id);

CREATE TABLE IF NOT EXISTS matching_evidence (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  candidate_id INTEGER NOT NULL REFERENCES candidate_associations(id) ON DELETE CASCADE,
  signal_stage TEXT NOT NULL,
  signal_text TEXT NOT NULL,
  weight REAL NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_matching_evidence_candidate ON matching_evidence(candidate_id, id);

CREATE TABLE IF NOT EXISTS processing_jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_type TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'interrupted', 'failed')),
  last_processed_id INTEGER NOT NULL DEFAULT 0,
  processed_count INTEGER NOT NULL DEFAULT 0,
  matched_count INTEGER NOT NULL DEFAULT 0,
  submitted_count INTEGER NOT NULL DEFAULT 0,
  error_count INTEGER NOT NULL DEFAULT 0,
  started_at TEXT NOT NULL,
  finished_at TEXT NOT NULL DEFAULT '',
  details_json TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS submission_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  candidate_id INTEGER NOT NULL REFERENCES candidate_associations(id) ON DELETE CASCADE,
  idempotency_key TEXT NOT NULL,
  payload_hash TEXT NOT NULL,
  dry_run INTEGER NOT NULL DEFAULT 1 CHECK (dry_run IN (0, 1)),
  http_status INTEGER NOT NULL,
  outcome TEXT NOT NULL,
  remote_mapping_id TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT '',
  response_excerpt TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_submission_history_candidate ON submission_history(candidate_id, id);

CREATE TABLE IF NOT EXISTS failed_operations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  op_type TEXT NOT NULL,
  object_type TEXT NOT NULL,
  object_id INTEGER NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '{}',
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL,
  retry_count INTEGER NOT NULL DEFAULT 0,
  max_retries INTEGER NOT NULL DEFAULT 5,
  next_retry_at TEXT NOT NULL,
  quarantined INTEGER NOT NULL DEFAULT 0 CHECK (quarantined IN (0, 1)),
  last_failed_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE (op_type, object_type, object_id)
);

CREATE INDEX IF NOT EXISTS idx_failed_operations_retry
  ON failed_operations(quarantined, next_retry_at, id);

CREATE TABLE IF NOT EXISTS api_usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  provider TEXT NOT NULL,
  bucket TEXT NOT NULL,
  date_utc TEXT NOT NULL,
  requests_count INTEGER NOT NULL DEFAULT 0,
  units_used INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  UNIQUE (provider, bucket, date_utc)
);
