package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store encapsulates pure-Go SQLite persistence for extrasdb-indexer.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens or creates a SQLite database with low-memory WAL settings and applies migrations.
func Open(ctx context.Context, dbPath string, busyTimeoutMS int) (*Store, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create sqlite parent dir %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	// SQLite executes writes sequentially per connection; keeping one pooled handle
	// eliminates multi-conn lock thrashing and caps resident SQLite cache memory.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if busyTimeoutMS <= 0 {
		busyTimeoutMS = 5000
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		fmt.Sprintf("PRAGMA busy_timeout = %d;", busyTimeoutMS),
		"PRAGMA cache_size = -4000;", // Cap SQLite page cache ~4 MB for <30 MB idle RSS
		"PRAGMA temp_store = FILE;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply sqlite pragma %q: %w", p, err)
		}
	}

	s := &Store{db: db, path: dbPath}
	if err := s.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the SQLite handle cleanly.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the underlying sql.DB for low-level checks/diagnostics.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Migrate applies all embedded SQL migrations in numerical order idempotently.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	);`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		prefix := strings.SplitN(name, "_", 2)[0]
		ver, err := strconv.Atoi(prefix)
		if err != nil {
			return fmt.Errorf("parse migration version %q: %w", name, err)
		}

		var exists int
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, ver).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %d: %w", ver, err)
		}
		if exists > 0 {
			continue
		}

		raw, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("read migration %q: %w", name, err)
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration tx %d: %w", ver, err)
		}
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %q: %w", name, err)
		}
		now := nowUTC()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			ver, name, now,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %q: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %q: %w", name, err)
		}
	}
	return nil
}

// UpsertCatalogueItem inserts or updates a catalogue work cleanly without resetting created_at.
func (s *Store) UpsertCatalogueItem(ctx context.Context, item *domain.CatalogueItem) error {
	now := nowUTC()
	if item.CreatedAt == "" {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if item.Provider == "" {
		item.Provider = "tmdb"
	}
	if item.DisplayName == "" {
		item.DisplayName = item.Title
	}
	if item.MetadataSource == "" {
		item.MetadataSource = "manual"
	}

	aliasesJSON, err := json.Marshal(nonNilStrings(item.Aliases))
	if err != nil {
		return err
	}
	excludeJSON, err := json.Marshal(nonNilStrings(item.ExcludeTerms))
	if err != nil {
		return err
	}
	extMap := item.ExternalIDs
	if extMap == nil {
		extMap = map[string]string{}
	}
	extJSON, err := json.Marshal(extMap)
	if err != nil {
		return err
	}
	kwJSON, err := json.Marshal(nonNilStrings(item.ContextKeywords))
	if err != nil {
		return err
	}

	var releaseYear sql.NullInt64
	if item.ReleaseYear != nil {
		releaseYear = sql.NullInt64{Int64: int64(*item.ReleaseYear), Valid: true}
	}
	var disambigOverride sql.NullInt64
	if item.RequireDisambiguationOverride != nil {
		disambigOverride = sql.NullInt64{Int64: int64(boolToInt(*item.RequireDisambiguationOverride)), Valid: true}
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO catalogue_items (
			provider, kind, external_id, title, original_title, display_name, release_year,
			origin_country, original_language, aliases_json, exclude_terms_json, external_ids_json,
			require_disambiguation, require_disambiguation_override,
			poster_path, backdrop_path, overview, vote_average, popularity, status, context_keywords_json,
			enabled, metadata_source, metadata_fetched_at, metadata_expires_at,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, kind, external_id) DO UPDATE SET
			title = excluded.title,
			original_title = COALESCE(NULLIF(excluded.original_title, ''), catalogue_items.original_title),
			display_name = excluded.display_name,
			release_year = COALESCE(excluded.release_year, catalogue_items.release_year),
			origin_country = COALESCE(NULLIF(excluded.origin_country, ''), catalogue_items.origin_country),
			original_language = COALESCE(NULLIF(excluded.original_language, ''), catalogue_items.original_language),
			aliases_json = excluded.aliases_json,
			exclude_terms_json = excluded.exclude_terms_json,
			external_ids_json = CASE
				WHEN excluded.external_ids_json != '{}' THEN excluded.external_ids_json
				ELSE catalogue_items.external_ids_json
			END,
			require_disambiguation = excluded.require_disambiguation,
			require_disambiguation_override = COALESCE(excluded.require_disambiguation_override, catalogue_items.require_disambiguation_override),
			poster_path = COALESCE(NULLIF(excluded.poster_path, ''), catalogue_items.poster_path),
			backdrop_path = COALESCE(NULLIF(excluded.backdrop_path, ''), catalogue_items.backdrop_path),
			overview = COALESCE(NULLIF(excluded.overview, ''), catalogue_items.overview),
			vote_average = CASE WHEN excluded.vote_average > 0 THEN excluded.vote_average ELSE catalogue_items.vote_average END,
			popularity = CASE WHEN excluded.popularity > 0 THEN excluded.popularity ELSE catalogue_items.popularity END,
			status = COALESCE(NULLIF(excluded.status, ''), catalogue_items.status),
			context_keywords_json = CASE
				WHEN excluded.context_keywords_json != '[]' THEN excluded.context_keywords_json
				ELSE catalogue_items.context_keywords_json
			END,
			enabled = excluded.enabled,
			metadata_source = excluded.metadata_source,
			metadata_fetched_at = COALESCE(NULLIF(excluded.metadata_fetched_at, ''), catalogue_items.metadata_fetched_at),
			metadata_expires_at = COALESCE(NULLIF(excluded.metadata_expires_at, ''), catalogue_items.metadata_expires_at),
			updated_at = excluded.updated_at
	`,
		item.Provider, string(item.Kind), item.ExternalID, item.Title, item.OriginalTitle, item.DisplayName,
		releaseYear, item.OriginCountry, item.OriginalLanguage, string(aliasesJSON), string(excludeJSON),
		string(extJSON), boolToInt(item.RequireDisambiguation), disambigOverride,
		item.PosterPath, item.BackdropPath, item.Overview, item.VoteAverage, item.Popularity, item.Status, string(kwJSON),
		boolToInt(item.Enabled), item.MetadataSource,
		item.MetadataFetchedAt, item.MetadataExpiresAt, item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert catalogue_item %s/%s: %w", item.Kind, item.ExternalID, err)
	}

	return s.db.QueryRowContext(ctx,
		`SELECT id FROM catalogue_items WHERE provider = ? AND kind = ? AND external_id = ?`,
		item.Provider, string(item.Kind), item.ExternalID,
	).Scan(&item.ID)
}

// ListCatalogueItems returns enabled (or all) works ordered by id ascending.
func (s *Store) ListCatalogueItems(ctx context.Context, enabledOnly bool, limit int) ([]domain.CatalogueItem, error) {
	query := `
		SELECT id, provider, kind, external_id, title, original_title, display_name, release_year,
		       origin_country, original_language, aliases_json, exclude_terms_json, external_ids_json,
		       require_disambiguation, require_disambiguation_override,
		       poster_path, backdrop_path, overview, vote_average, popularity, status, context_keywords_json,
		       enabled, metadata_source, metadata_fetched_at, metadata_expires_at,
		       created_at, updated_at
		FROM catalogue_items`
	var args []any
	if enabledOnly {
		query += ` WHERE enabled = 1`
	}
	query += ` ORDER BY id ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.CatalogueItem
	for rows.Next() {
		item, err := scanCatalogueItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetCatalogueItemByExternalID loads one work by provider/kind/external_id.
func (s *Store) GetCatalogueItemByExternalID(ctx context.Context, provider string, kind domain.MediaKind, extID string) (*domain.CatalogueItem, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, provider, kind, external_id, title, original_title, display_name, release_year,
		       origin_country, original_language, aliases_json, exclude_terms_json, external_ids_json,
		       require_disambiguation, require_disambiguation_override,
		       poster_path, backdrop_path, overview, vote_average, popularity, status, context_keywords_json,
		       enabled, metadata_source, metadata_fetched_at, metadata_expires_at,
		       created_at, updated_at
		FROM catalogue_items
		WHERE provider = ? AND kind = ? AND external_id = ?`,
		provider, string(kind), extID,
	)
	item, err := scanCatalogueItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// UpsertEpisodesBatch writes season summary and episode records in one transaction.
func (s *Store) UpsertEpisodesBatch(ctx context.Context, records []domain.EpisodeRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO seasons_episodes (
			catalogue_item_id, season_number, episode_number, is_season_record, is_special,
			title, original_title, overview, still_path, poster_path, runtime,
			air_date, ordering, episode_count, is_complete,
			metadata_expires_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (catalogue_item_id, season_number, episode_number, is_season_record, ordering) DO UPDATE SET
			is_special = excluded.is_special,
			title = excluded.title,
			original_title = excluded.original_title,
			overview = COALESCE(NULLIF(excluded.overview, ''), seasons_episodes.overview),
			still_path = COALESCE(NULLIF(excluded.still_path, ''), seasons_episodes.still_path),
			poster_path = COALESCE(NULLIF(excluded.poster_path, ''), seasons_episodes.poster_path),
			runtime = COALESCE(excluded.runtime, seasons_episodes.runtime),
			air_date = excluded.air_date,
			episode_count = excluded.episode_count,
			is_complete = excluded.is_complete,
			metadata_expires_at = excluded.metadata_expires_at,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	now := nowUTC()
	for _, r := range records {
		ord := r.Ordering
		if ord == "" {
			ord = "aired"
		}
		if _, err := stmt.ExecContext(ctx,
			r.CatalogueItemID, r.SeasonNumber, r.EpisodeNumber, boolToInt(r.IsSeasonRecord), boolToInt(r.IsSpecial),
			r.Title, r.OriginalTitle, r.Overview, r.StillPath, r.PosterPath, nullIntPtr(r.Runtime),
			r.AirDate, ord, r.EpisodeCount, boolToInt(r.IsComplete),
			r.MetadataExpires, now, now,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ListEpisodesForWork returns all season/episode records for one catalogue item, or all when catalogueItemID == 0.
func (s *Store) ListEpisodesForWork(ctx context.Context, catalogueItemID int64) ([]domain.EpisodeRecord, error) {
	query := `
		SELECT id, catalogue_item_id, season_number, episode_number, is_season_record, is_special,
		       title, original_title, overview, still_path, poster_path, runtime,
		       air_date, ordering, episode_count, is_complete, metadata_expires_at
		FROM seasons_episodes`
	var args []any
	if catalogueItemID > 0 {
		query += ` WHERE catalogue_item_id = ?`
		args = append(args, catalogueItemID)
	}
	query += ` ORDER BY catalogue_item_id ASC, is_season_record DESC, season_number ASC, episode_number ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.EpisodeRecord
	for rows.Next() {
		var r domain.EpisodeRecord
		var isSeason, isSpecial, isComplete int
		var rt sql.NullInt64
		if err := rows.Scan(
			&r.ID, &r.CatalogueItemID, &r.SeasonNumber, &r.EpisodeNumber, &isSeason, &isSpecial,
			&r.Title, &r.OriginalTitle, &r.Overview, &r.StillPath, &r.PosterPath, &rt,
			&r.AirDate, &r.Ordering, &r.EpisodeCount, &isComplete, &r.MetadataExpires,
		); err != nil {
			return nil, err
		}
		if rt.Valid {
			v := int(rt.Int64)
			r.Runtime = &v
		}
		r.IsSeasonRecord = isSeason == 1
		r.IsSpecial = isSpecial == 1
		r.IsComplete = isComplete == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertSource stores verified source/channel definitions cleanly.
func (s *Store) UpsertSource(ctx context.Context, src *domain.SourceConfig) error {
	now := nowUTC()
	if src.MetadataJSON == "" {
		src.MetadataJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sources (
			source_key, provider, kind, channel_id, channel_verified, display_name,
			feed_url, provenance, enabled, metadata_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source_key) DO UPDATE SET
			provider = excluded.provider,
			kind = excluded.kind,
			channel_id = COALESCE(NULLIF(excluded.channel_id, ''), sources.channel_id),
			channel_verified = CASE WHEN excluded.channel_verified = 1 THEN 1 ELSE sources.channel_verified END,
			display_name = excluded.display_name,
			feed_url = COALESCE(NULLIF(excluded.feed_url, ''), sources.feed_url),
			provenance = excluded.provenance,
			enabled = excluded.enabled,
			metadata_json = excluded.metadata_json,
			updated_at = excluded.updated_at
	`,
		src.SourceKey, src.Provider, src.Kind, src.ChannelID, boolToInt(src.ChannelVerified),
		src.DisplayName, src.FeedURL, src.Provenance, boolToInt(src.Enabled), src.MetadataJSON, now, now,
	)
	if err != nil {
		return err
	}
	return s.db.QueryRowContext(ctx, `SELECT id FROM sources WHERE source_key = ?`, src.SourceKey).Scan(&src.ID)
}

// ListSources returns configured sources.
func (s *Store) ListSources(ctx context.Context, providerFilter string) ([]domain.SourceConfig, error) {
	query := `
		SELECT id, source_key, provider, kind, channel_id, channel_verified, display_name,
		       feed_url, provenance, enabled, metadata_json
		FROM sources`
	var args []any
	if providerFilter != "" {
		query += ` WHERE provider = ?`
		args = append(args, providerFilter)
	}
	query += ` ORDER BY id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SourceConfig
	for rows.Next() {
		var sc domain.SourceConfig
		var verified, enabled int
		if err := rows.Scan(
			&sc.ID, &sc.SourceKey, &sc.Provider, &sc.Kind, &sc.ChannelID, &verified,
			&sc.DisplayName, &sc.FeedURL, &sc.Provenance, &enabled, &sc.MetadataJSON,
		); err != nil {
			return nil, err
		}
		sc.ChannelVerified = verified == 1
		sc.Enabled = enabled == 1
		out = append(out, sc)
	}
	return out, rows.Err()
}

// DiscoveryCheckpoint records incremental crawl cursor state.
type DiscoveryCheckpoint struct {
	Provider        string
	SourceKey       string
	ScopeKey        string
	CursorToken     string
	LastPublishedAt string
	LastRunAt       string
	ETag            string
	MetadataJSON    string
}

// GetCheckpoint reads a checkpoint or returns nil if missing.
func (s *Store) GetCheckpoint(ctx context.Context, provider, sourceKey, scopeKey string) (*DiscoveryCheckpoint, error) {
	var cp DiscoveryCheckpoint
	err := s.db.QueryRowContext(ctx, `
		SELECT provider, source_key, scope_key, cursor_token, last_published_at, last_run_at, etag, metadata_json
		FROM discovery_checkpoints
		WHERE provider = ? AND source_key = ? AND scope_key = ?`,
		provider, sourceKey, scopeKey,
	).Scan(&cp.Provider, &cp.SourceKey, &cp.ScopeKey, &cp.CursorToken, &cp.LastPublishedAt, &cp.LastRunAt, &cp.ETag, &cp.MetadataJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cp, nil
}

// SaveCheckpoint upserts a discovery checkpoint cleanly.
func (s *Store) SaveCheckpoint(ctx context.Context, cp DiscoveryCheckpoint) error {
	if cp.LastRunAt == "" {
		cp.LastRunAt = nowUTC()
	}
	if cp.MetadataJSON == "" {
		cp.MetadataJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO discovery_checkpoints (
			provider, source_key, scope_key, cursor_token, last_published_at, last_run_at, etag, metadata_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, source_key, scope_key) DO UPDATE SET
			cursor_token = excluded.cursor_token,
			last_published_at = excluded.last_published_at,
			last_run_at = excluded.last_run_at,
			etag = excluded.etag,
			metadata_json = excluded.metadata_json`,
		cp.Provider, cp.SourceKey, cp.ScopeKey, cp.CursorToken, cp.LastPublishedAt, cp.LastRunAt, cp.ETag, cp.MetadataJSON,
	)
	return err
}

// UpsertDiscoveredResource inserts or updates one discovered resource while avoiding re-resetting already matched state unless refreshed.
func (s *Store) UpsertDiscoveredResource(ctx context.Context, res *domain.DiscoveredResource) (created bool, err error) {
	now := nowUTC()
	if res.CreatedAt == "" {
		res.CreatedAt = now
	}
	res.UpdatedAt = now
	if res.ProcessingStatus == "" {
		res.ProcessingStatus = "new"
	}
	if res.Language == "" {
		res.Language = "en"
	}
	if res.RawMetadataJSON == "" {
		res.RawMetadataJSON = "{}"
	}

	var existingID int64
	err = s.db.QueryRowContext(ctx,
		`SELECT id FROM discovered_resources WHERE provider = ? AND provider_item_id = ?`,
		res.Provider, res.ProviderItemID,
	).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	created = errors.Is(err, sql.ErrNoRows)

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO discovered_resources (
			provider, provider_item_id, canonical_url, source_id, source_kind, source_ref, permission_basis,
			seed_catalogue_item_id, channel_id, channel_title, channel_verified, title, description_excerpt,
			language, published_at, duration_seconds, thumbnail_url, is_short, raw_metadata_json, raw_metadata_redacted,
			metadata_fetched_at, metadata_expires_at, processing_status, match_version, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, provider_item_id) DO UPDATE SET
			canonical_url = excluded.canonical_url,
			source_id = COALESCE(excluded.source_id, discovered_resources.source_id),
			seed_catalogue_item_id = COALESCE(excluded.seed_catalogue_item_id, discovered_resources.seed_catalogue_item_id),
			channel_id = COALESCE(NULLIF(excluded.channel_id, ''), discovered_resources.channel_id),
			channel_title = COALESCE(NULLIF(excluded.channel_title, ''), discovered_resources.channel_title),
			channel_verified = CASE WHEN excluded.channel_verified = 1 THEN 1 ELSE discovered_resources.channel_verified END,
			title = excluded.title,
			description_excerpt = excluded.description_excerpt,
			language = excluded.language,
			published_at = COALESCE(NULLIF(excluded.published_at, ''), discovered_resources.published_at),
			duration_seconds = COALESCE(excluded.duration_seconds, discovered_resources.duration_seconds),
			thumbnail_url = COALESCE(NULLIF(excluded.thumbnail_url, ''), discovered_resources.thumbnail_url),
			is_short = excluded.is_short,
			raw_metadata_json = excluded.raw_metadata_json,
			raw_metadata_redacted = excluded.raw_metadata_redacted,
			metadata_fetched_at = COALESCE(NULLIF(excluded.metadata_fetched_at, ''), discovered_resources.metadata_fetched_at),
			metadata_expires_at = COALESCE(NULLIF(excluded.metadata_expires_at, ''), discovered_resources.metadata_expires_at),
			updated_at = excluded.updated_at`,
		res.Provider, res.ProviderItemID, res.CanonicalURL, nullInt64Ptr(res.SourceID), res.SourceKind, res.SourceRef,
		res.PermissionBasis, nullInt64Ptr(res.SeedCatalogueItemID), res.ChannelID, res.ChannelTitle,
		boolToInt(res.ChannelVerified), res.Title, res.DescriptionExcerpt, res.Language, res.PublishedAt,
		nullIntPtr(res.DurationSeconds), res.ThumbnailURL, boolToInt(res.IsShort), res.RawMetadataJSON, boolToInt(res.RawMetadataRedacted),
		res.MetadataFetchedAt, res.MetadataExpiresAt, res.ProcessingStatus, res.MatchVersion, res.CreatedAt, res.UpdatedAt,
	)
	if err != nil {
		return false, err
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT id FROM discovered_resources WHERE provider = ? AND provider_item_id = ?`,
		res.Provider, res.ProviderItemID,
	).Scan(&res.ID)
	return created, err
}

// UpsertDiscoveredResourcesBatch efficiently writes resources in a single SQLite transaction (used by large synthetic benchmarks & JSONL imports).
func (s *Store) UpsertDiscoveredResourcesBatch(ctx context.Context, items []domain.DiscoveredResource) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO discovered_resources (
			provider, provider_item_id, canonical_url, source_id, source_kind, source_ref, permission_basis,
			seed_catalogue_item_id, channel_id, channel_title, channel_verified, title, description_excerpt,
			language, published_at, duration_seconds, thumbnail_url, is_short, raw_metadata_json, raw_metadata_redacted,
			metadata_fetched_at, metadata_expires_at, processing_status, match_version, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, provider_item_id) DO UPDATE SET
			title = excluded.title,
			description_excerpt = excluded.description_excerpt,
			thumbnail_url = COALESCE(NULLIF(excluded.thumbnail_url, ''), discovered_resources.thumbnail_url),
			updated_at = excluded.updated_at
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	now := nowUTC()
	for i := range items {
		r := &items[i]
		status := r.ProcessingStatus
		if status == "" {
			status = "new"
		}
		lang := r.Language
		if lang == "" {
			lang = "en"
		}
		rawMeta := r.RawMetadataJSON
		if rawMeta == "" {
			rawMeta = "{}"
		}
		if _, err := stmt.ExecContext(ctx,
			r.Provider, r.ProviderItemID, r.CanonicalURL, nullInt64Ptr(r.SourceID), r.SourceKind, r.SourceRef,
			r.PermissionBasis, nullInt64Ptr(r.SeedCatalogueItemID), r.ChannelID, r.ChannelTitle,
			boolToInt(r.ChannelVerified), r.Title, r.DescriptionExcerpt, lang, r.PublishedAt,
			nullIntPtr(r.DurationSeconds), r.ThumbnailURL, boolToInt(r.IsShort), rawMeta, boolToInt(r.RawMetadataRedacted),
			r.MetadataFetchedAt, r.MetadataExpiresAt, status, r.MatchVersion, now, now,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ListResourcesAfterID streams resources in bounded pages ordered strictly by id ASC so memory stays O(limit).
func (s *Store) ListResourcesAfterID(ctx context.Context, afterID int64, limit int, includeAlreadyMatched bool) ([]domain.DiscoveredResource, error) {
	return s.listResourcesAfterIDFiltered(ctx, afterID, limit, includeAlreadyMatched, nil)
}

// ListResourcesForReindex streams non-quarantined resources optionally filtered to match_version == *onlyVersion.
func (s *Store) ListResourcesForReindex(ctx context.Context, afterID int64, limit int, onlyVersion *int) ([]domain.DiscoveredResource, error) {
	return s.listResourcesAfterIDFiltered(ctx, afterID, limit, true, onlyVersion)
}

func (s *Store) listResourcesAfterIDFiltered(ctx context.Context, afterID int64, limit int, includeAlreadyMatched bool, onlyVersion *int) ([]domain.DiscoveredResource, error) {
	if limit <= 0 {
		limit = 250
	}
	query := `
		SELECT id, provider, provider_item_id, canonical_url, source_id, source_kind, source_ref, permission_basis,
		       seed_catalogue_item_id, channel_id, channel_title, channel_verified, title, description_excerpt,
		       language, published_at, duration_seconds, thumbnail_url, is_short, raw_metadata_json, raw_metadata_redacted,
		       metadata_fetched_at, metadata_expires_at, processing_status, match_version, created_at, updated_at
		FROM discovered_resources
		WHERE id > ?`
	args := []any{afterID}
	if !includeAlreadyMatched {
		query += ` AND processing_status = 'new'`
	} else {
		query += ` AND processing_status != 'quarantined'`
	}
	if onlyVersion != nil {
		query += ` AND match_version = ?`
		args = append(args, *onlyVersion)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.DiscoveredResource
	for rows.Next() {
		var r domain.DiscoveredResource
		var sourceID, seedID, dur sql.NullInt64
		var verified, isShort, redacted int
		if err := rows.Scan(
			&r.ID, &r.Provider, &r.ProviderItemID, &r.CanonicalURL, &sourceID, &r.SourceKind, &r.SourceRef, &r.PermissionBasis,
			&seedID, &r.ChannelID, &r.ChannelTitle, &verified, &r.Title, &r.DescriptionExcerpt,
			&r.Language, &r.PublishedAt, &dur, &r.ThumbnailURL, &isShort, &r.RawMetadataJSON, &redacted,
			&r.MetadataFetchedAt, &r.MetadataExpiresAt, &r.ProcessingStatus, &r.MatchVersion, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if sourceID.Valid {
			v := sourceID.Int64
			r.SourceID = &v
		}
		if seedID.Valid {
			v := seedID.Int64
			r.SeedCatalogueItemID = &v
		}
		if dur.Valid {
			v := int(dur.Int64)
			r.DurationSeconds = &v
		}
		r.ChannelVerified = verified == 1
		r.IsShort = isShort == 1
		r.RawMetadataRedacted = redacted == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkResourceStatus updates processing_status and match_version on a discovered resource.
func (s *Store) MarkResourceStatus(ctx context.Context, resourceID int64, status string, matchVersion int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE discovered_resources SET processing_status = ?, match_version = ?, updated_at = ? WHERE id = ?`,
		status, matchVersion, nowUTC(), resourceID,
	)
	return err
}

// UpsertCandidateAssociation saves or updates a matched candidate UNLESS human_override_locked=1!
// Returns the persisted candidate ID and whether it was skipped due to human lock.
func (s *Store) UpsertCandidateAssociation(ctx context.Context, cand *domain.CandidateAssociation) (locked bool, err error) {
	now := nowUTC()
	if cand.TargetKey == "" {
		cand.TargetKey = domain.BuildTargetKey(cand.Target.Scope, cand.Target.Season, cand.Target.Episode, cand.Target.Ordering)
	}
	if cand.Target.Ordering == "" {
		cand.Target.Ordering = "aired"
	}

	var existingID int64
	var existingLocked, existingCorrected int
	err = s.db.QueryRowContext(ctx,
		`SELECT id, human_override_locked, human_corrected FROM candidate_associations
		 WHERE resource_id = ? AND catalogue_item_id = ? AND target_key = ? AND category = ?`,
		cand.ResourceID, cand.CatalogueItemID, cand.TargetKey, string(cand.Category),
	).Scan(&existingID, &existingLocked, &existingCorrected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil && (existingLocked == 1 || existingCorrected == 1) {
		cand.ID = existingID
		cand.HumanOverrideLocked = existingLocked == 1
		cand.HumanCorrected = existingCorrected == 1
		return true, nil
	}

	extraTargets := cand.ExtraTargets
	if extraTargets == nil {
		extraTargets = []domain.TargetSpec{}
	}
	extraJSON, err := json.Marshal(extraTargets)
	if err != nil {
		return false, err
	}

	matchOutcome := string(cand.MatchOutcome)
	if matchOutcome == "" {
		matchOutcome = string(domain.MatchOutcomeSingle)
	}
	traceJSON := resolveTraceJSON(cand)

	subState := cand.SubmissionState
	if subState == "" {
		if cand.DeferredV1Category {
			subState = "deferred_v1"
		} else if cand.DecisionBucket == domain.DecisionUnresolved {
			subState = "skipped_unresolved"
		} else {
			subState = "pending_local"
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO candidate_associations (
			resource_id, catalogue_item_id, target_scope, target_season, target_episode, target_ordering, target_key,
			extra_targets_json, category, subcategory, deferred_v1_category,
			spoiler_status, spoiler_season, spoiler_episode, spoiler_uncertainty,
			media_confidence, target_confidence, category_confidence, spoiler_confidence, composite_confidence,
			decision_bucket, submission_state, match_version, match_outcome, match_trace_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (resource_id, catalogue_item_id, target_key, category) DO UPDATE SET
			extra_targets_json = excluded.extra_targets_json,
			subcategory = excluded.subcategory,
			deferred_v1_category = excluded.deferred_v1_category,
			spoiler_status = excluded.spoiler_status,
			spoiler_season = excluded.spoiler_season,
			spoiler_episode = excluded.spoiler_episode,
			spoiler_uncertainty = excluded.spoiler_uncertainty,
			media_confidence = excluded.media_confidence,
			target_confidence = excluded.target_confidence,
			category_confidence = excluded.category_confidence,
			spoiler_confidence = excluded.spoiler_confidence,
			composite_confidence = excluded.composite_confidence,
			decision_bucket = excluded.decision_bucket,
			submission_state = CASE
				WHEN candidate_associations.submission_state IN ('submitted', 'duplicate_remote') THEN candidate_associations.submission_state
				ELSE excluded.submission_state
			END,
			match_version = excluded.match_version,
			match_outcome = excluded.match_outcome,
			match_trace_json = excluded.match_trace_json,
			updated_at = excluded.updated_at
		WHERE candidate_associations.human_override_locked = 0 AND candidate_associations.human_corrected = 0`,
		cand.ResourceID, cand.CatalogueItemID, string(cand.Target.Scope),
		nullIntPtr(cand.Target.Season), nullIntPtr(cand.Target.Episode), cand.Target.Ordering, cand.TargetKey,
		string(extraJSON), string(cand.Category), string(cand.Subcategory), boolToInt(cand.DeferredV1Category),
		string(cand.Spoilers.Status), nullIntPtr(cand.Spoilers.Season), nullIntPtr(cand.Spoilers.Episode), cand.SpoilerUncertainty,
		cand.MediaConfidence, cand.TargetConfidence, cand.CategoryConfidence, cand.SpoilerConfidence, cand.CompositeConfidence,
		string(cand.DecisionBucket), subState, cand.MatchVersion, matchOutcome, traceJSON, now, now,
	)
	if err != nil {
		_ = tx.Rollback()
		return false, err
	}

	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM candidate_associations WHERE resource_id = ? AND catalogue_item_id = ? AND target_key = ? AND category = ?`,
		cand.ResourceID, cand.CatalogueItemID, cand.TargetKey, string(cand.Category),
	).Scan(&cand.ID); err != nil {
		_ = tx.Rollback()
		return false, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM matching_evidence WHERE candidate_id = ?`, cand.ID); err != nil {
		_ = tx.Rollback()
		return false, err
	}
	if len(cand.Evidence) > 0 {
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO matching_evidence (candidate_id, signal_stage, signal_text, weight, created_at) VALUES (?, ?, ?, ?, ?)`,
		)
		if err != nil {
			_ = tx.Rollback()
			return false, err
		}
		for _, ev := range cand.Evidence {
			if _, err := stmt.ExecContext(ctx, cand.ID, ev.Stage, ev.Text, ev.Weight, now); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				return false, err
			}
		}
		_ = stmt.Close()
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return false, nil
}

// SaveMatchedBatch writes resource statuses, candidate associations, and matching evidence inside ONE transaction for high throughput.
type MatchedBatchItem struct {
	ResourceID   int64
	Status       string
	MatchVersion int
	Candidate    *domain.CandidateAssociation
}

func (s *Store) SaveMatchedBatch(ctx context.Context, batch []MatchedBatchItem) (lockedSkipped int, err error) {
	if len(batch) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	now := nowUTC()

	resStmt, err := tx.PrepareContext(ctx,
		`UPDATE discovered_resources SET processing_status = ?, match_version = ?, updated_at = ? WHERE id = ?`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer resStmt.Close()

	candCheckStmt, err := tx.PrepareContext(ctx,
		`SELECT id, human_override_locked, human_corrected FROM candidate_associations
		 WHERE resource_id = ? AND catalogue_item_id = ? AND target_key = ? AND category = ?`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer candCheckStmt.Close()

	candInsertFreshStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO candidate_associations (
			resource_id, catalogue_item_id, target_scope, target_season, target_episode, target_ordering, target_key,
			extra_targets_json, category, subcategory, deferred_v1_category,
			spoiler_status, spoiler_season, spoiler_episode, spoiler_uncertainty,
			media_confidence, target_confidence, category_confidence, spoiler_confidence, composite_confidence,
			decision_bucket, submission_state, match_version, match_outcome, match_trace_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer candInsertFreshStmt.Close()

	candUpsertStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO candidate_associations (
			resource_id, catalogue_item_id, target_scope, target_season, target_episode, target_ordering, target_key,
			extra_targets_json, category, subcategory, deferred_v1_category,
			spoiler_status, spoiler_season, spoiler_episode, spoiler_uncertainty,
			media_confidence, target_confidence, category_confidence, spoiler_confidence, composite_confidence,
			decision_bucket, submission_state, match_version, match_outcome, match_trace_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (resource_id, catalogue_item_id, target_key, category) DO UPDATE SET
			extra_targets_json = excluded.extra_targets_json,
			subcategory = excluded.subcategory,
			deferred_v1_category = excluded.deferred_v1_category,
			spoiler_status = excluded.spoiler_status,
			spoiler_season = excluded.spoiler_season,
			spoiler_episode = excluded.spoiler_episode,
			spoiler_uncertainty = excluded.spoiler_uncertainty,
			media_confidence = excluded.media_confidence,
			target_confidence = excluded.target_confidence,
			category_confidence = excluded.category_confidence,
			spoiler_confidence = excluded.spoiler_confidence,
			composite_confidence = excluded.composite_confidence,
			decision_bucket = excluded.decision_bucket,
			submission_state = CASE
				WHEN candidate_associations.submission_state IN ('submitted', 'duplicate_remote') THEN candidate_associations.submission_state
				ELSE excluded.submission_state
			END,
			match_version = excluded.match_version,
			match_outcome = excluded.match_outcome,
			match_trace_json = excluded.match_trace_json,
			updated_at = excluded.updated_at
		WHERE candidate_associations.human_override_locked = 0 AND candidate_associations.human_corrected = 0`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer candUpsertStmt.Close()

	delAllUnlockedStmt, err := tx.PrepareContext(ctx,
		`DELETE FROM candidate_associations
		 WHERE resource_id = ? AND human_override_locked = 0 AND human_corrected = 0
		   AND remote_mapping_id = '' AND submission_state NOT IN ('submitted', 'duplicate_remote')`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer delAllUnlockedStmt.Close()

	delStaleUnlockedStmt, err := tx.PrepareContext(ctx,
		`DELETE FROM candidate_associations
		 WHERE resource_id = ? AND NOT (catalogue_item_id = ? AND target_key = ? AND category = ?)
		   AND human_override_locked = 0 AND human_corrected = 0
		   AND remote_mapping_id = '' AND submission_state NOT IN ('submitted', 'duplicate_remote')`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer delStaleUnlockedStmt.Close()

	supersedeSubmittedStmt, err := tx.PrepareContext(ctx,
		`UPDATE candidate_associations
		 SET submission_state = 'skipped_unresolved',
		     match_version = ?,
		     lock_reason = 'superseded by reindex',
		     updated_at = ?
		 WHERE resource_id = ? AND human_override_locked = 0 AND human_corrected = 0
		   AND NOT (catalogue_item_id = ? AND target_key = ? AND category = ?)
		   AND (remote_mapping_id != '' OR submission_state IN ('submitted', 'duplicate_remote'))`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer supersedeSubmittedStmt.Close()

	candIDStmt, err := tx.PrepareContext(ctx,
		`SELECT id FROM candidate_associations WHERE resource_id = ? AND catalogue_item_id = ? AND target_key = ? AND category = ?`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer candIDStmt.Close()

	delEvStmt, err := tx.PrepareContext(ctx, `DELETE FROM matching_evidence WHERE candidate_id = ?`)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer delEvStmt.Close()

	insEvStmt, err := tx.PrepareContext(ctx,
		`INSERT INTO matching_evidence (candidate_id, signal_stage, signal_text, weight, created_at) VALUES (?, ?, ?, ?, ?)`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer insEvStmt.Close()

	resStateStmt, err := tx.PrepareContext(ctx,
		`SELECT COUNT(*), COALESCE(MAX(CASE WHEN human_override_locked = 1 OR human_corrected = 1 THEN 1 ELSE 0 END), 0)
		 FROM candidate_associations WHERE resource_id = ?`,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	defer resStateStmt.Close()

	for _, item := range batch {
		var existingCount, hasAnyLock int
		if err := resStateStmt.QueryRowContext(ctx, item.ResourceID).Scan(&existingCount, &hasAnyLock); err != nil {
			_ = tx.Rollback()
			return lockedSkipped, err
		}
		if hasAnyLock == 1 {
			lockedSkipped++
			continue
		}
		if _, err := resStmt.ExecContext(ctx, item.Status, item.MatchVersion, now, item.ResourceID); err != nil {
			_ = tx.Rollback()
			return lockedSkipped, err
		}
		if item.Candidate == nil {
			if existingCount > 0 {
				if _, err := delAllUnlockedStmt.ExecContext(ctx, item.ResourceID); err != nil {
					_ = tx.Rollback()
					return lockedSkipped, err
				}
				if _, err := supersedeSubmittedStmt.ExecContext(ctx, item.MatchVersion, now, item.ResourceID, -1, "", ""); err != nil {
					_ = tx.Rollback()
					return lockedSkipped, err
				}
			}
			continue
		}
		c := item.Candidate
		if c.TargetKey == "" {
			c.TargetKey = domain.BuildTargetKey(c.Target.Scope, c.Target.Season, c.Target.Episode, c.Target.Ordering)
		}
		if c.Target.Ordering == "" {
			c.Target.Ordering = "aired"
		}

		if existingCount > 0 {
			var exID int64
			var exLocked, exCorrected int
			err := candCheckStmt.QueryRowContext(ctx, c.ResourceID, c.CatalogueItemID, c.TargetKey, string(c.Category)).Scan(&exID, &exLocked, &exCorrected)
			if err == nil && (exLocked == 1 || exCorrected == 1) {
				c.ID = exID
				c.HumanOverrideLocked = exLocked == 1
				c.HumanCorrected = exCorrected == 1
				lockedSkipped++
				continue
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				_ = tx.Rollback()
				return lockedSkipped, err
			}

			if _, err := delStaleUnlockedStmt.ExecContext(ctx, c.ResourceID, c.CatalogueItemID, c.TargetKey, string(c.Category)); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
			if _, err := supersedeSubmittedStmt.ExecContext(ctx, item.MatchVersion, now, c.ResourceID, c.CatalogueItemID, c.TargetKey, string(c.Category)); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
		}

		extraJSON := "[]"
		if len(c.ExtraTargets) > 0 {
			b, err := json.Marshal(c.ExtraTargets)
			if err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
			extraJSON = string(b)
		}
		matchOutcome := string(c.MatchOutcome)
		if matchOutcome == "" {
			matchOutcome = string(domain.MatchOutcomeSingle)
		}
		traceJSON := resolveTraceJSON(c)

		subState := c.SubmissionState
		if subState == "" {
			if c.DeferredV1Category {
				subState = "deferred_v1"
			} else if c.DecisionBucket == domain.DecisionUnresolved {
				subState = "skipped_unresolved"
			} else {
				subState = "pending_local"
			}
		}

		if existingCount == 0 {
			sqlRes, err := candInsertFreshStmt.ExecContext(ctx,
				c.ResourceID, c.CatalogueItemID, string(c.Target.Scope),
				nullIntPtr(c.Target.Season), nullIntPtr(c.Target.Episode), c.Target.Ordering, c.TargetKey,
				extraJSON, string(c.Category), string(c.Subcategory), boolToInt(c.DeferredV1Category),
				string(c.Spoilers.Status), nullIntPtr(c.Spoilers.Season), nullIntPtr(c.Spoilers.Episode), c.SpoilerUncertainty,
				c.MediaConfidence, c.TargetConfidence, c.CategoryConfidence, c.SpoilerConfidence, c.CompositeConfidence,
				string(c.DecisionBucket), subState, c.MatchVersion, matchOutcome, traceJSON, now, now,
			)
			if err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
			c.ID, err = sqlRes.LastInsertId()
			if err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
		} else {
			if _, err := candUpsertStmt.ExecContext(ctx,
				c.ResourceID, c.CatalogueItemID, string(c.Target.Scope),
				nullIntPtr(c.Target.Season), nullIntPtr(c.Target.Episode), c.Target.Ordering, c.TargetKey,
				extraJSON, string(c.Category), string(c.Subcategory), boolToInt(c.DeferredV1Category),
				string(c.Spoilers.Status), nullIntPtr(c.Spoilers.Season), nullIntPtr(c.Spoilers.Episode), c.SpoilerUncertainty,
				c.MediaConfidence, c.TargetConfidence, c.CategoryConfidence, c.SpoilerConfidence, c.CompositeConfidence,
				string(c.DecisionBucket), subState, c.MatchVersion, matchOutcome, traceJSON, now, now,
			); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}

			if err := candIDStmt.QueryRowContext(ctx, c.ResourceID, c.CatalogueItemID, c.TargetKey, string(c.Category)).Scan(&c.ID); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}

			if _, err := delEvStmt.ExecContext(ctx, c.ID); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
		}

		for _, ev := range c.Evidence {
			if _, err := insEvStmt.ExecContext(ctx, c.ID, ev.Stage, ev.Text, ev.Weight, now); err != nil {
				_ = tx.Rollback()
				return lockedSkipped, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return lockedSkipped, err
	}
	return lockedSkipped, nil
}

// CandidateView combines CandidateAssociation with joined resource + work metadata needed for submission and reporting.
type CandidateView struct {
	Candidate               domain.CandidateAssociation
	WorkExternalID          string
	WorkKind                domain.MediaKind
	WorkTitle               string
	ResourceURL             string
	ResourceTitle           string
	ResourceThumbnailURL    string
	ResourceDurationSeconds *int
	ResourceLang            string
	ResourceCreator         string
	ResourceCreatorID       string
	ResourcePublishedAt     string
	SourceKind              string
	SourceRef               string
	PermissionBasis         string
}

// ListCandidatesAfterID streams candidates ordered by id ASC with joined metadata.
func (s *Store) ListCandidatesAfterID(ctx context.Context, afterID int64, limit int, states []string) ([]CandidateView, error) {
	if limit <= 0 {
		limit = 250
	}
	query := candidateViewSelectSQL() + ` WHERE c.id > ?`
	args := []any{afterID}
	if len(states) > 0 {
		placeholders := make([]string, len(states))
		for i, st := range states {
			placeholders[i] = "?"
			args = append(args, st)
		}
		query += ` AND c.submission_state IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY c.id ASC LIMIT ?`
	args = append(args, limit)

	return s.queryCandidateViews(ctx, query, args...)
}

// ListCandidatesForResource loads existing candidate associations for one resource ordered by id ASC.
func (s *Store) ListCandidatesForResource(ctx context.Context, resourceID int64) ([]CandidateView, error) {
	query := candidateViewSelectSQL() + ` WHERE c.resource_id = ? ORDER BY c.id ASC`
	return s.queryCandidateViews(ctx, query, resourceID)
}

func candidateViewSelectSQL() string {
	return `
		SELECT c.id, c.resource_id, c.catalogue_item_id, c.target_scope, c.target_season, c.target_episode, c.target_ordering, c.target_key,
		       c.extra_targets_json, c.category, c.subcategory, c.deferred_v1_category,
		       c.spoiler_status, c.spoiler_season, c.spoiler_episode, c.spoiler_uncertainty,
		       c.media_confidence, c.target_confidence, c.category_confidence, c.spoiler_confidence, c.composite_confidence,
		       c.decision_bucket, c.submission_state, c.remote_mapping_id, c.remote_review_state, c.remote_version,
		       c.remote_resource_disabled, c.human_override_locked, c.human_corrected, c.lock_reason,
		       c.match_version, c.match_outcome, c.match_trace_json, c.created_at, c.updated_at,
		       w.external_id, w.kind, w.display_name,
		       r.canonical_url, r.title, r.thumbnail_url, r.duration_seconds, r.language,
		       r.channel_title, r.channel_id, r.published_at, r.source_kind, r.source_ref, r.permission_basis
		FROM candidate_associations c
		JOIN catalogue_items w ON w.id = c.catalogue_item_id
		JOIN discovered_resources r ON r.id = c.resource_id`
}

func (s *Store) queryCandidateViews(ctx context.Context, query string, args ...any) ([]CandidateView, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CandidateView
	for rows.Next() {
		var cv CandidateView
		var c = &cv.Candidate
		var tSeason, tEpisode, sSeason, sEpisode, resDur sql.NullInt64
		var extraJSON, matchOutcome, traceJSON string
		var deferred, disabled, locked, corrected int
		if err := rows.Scan(
			&c.ID, &c.ResourceID, &c.CatalogueItemID, &c.Target.Scope, &tSeason, &tEpisode, &c.Target.Ordering, &c.TargetKey,
			&extraJSON, &c.Category, &c.Subcategory, &deferred,
			&c.Spoilers.Status, &sSeason, &sEpisode, &c.SpoilerUncertainty,
			&c.MediaConfidence, &c.TargetConfidence, &c.CategoryConfidence, &c.SpoilerConfidence, &c.CompositeConfidence,
			&c.DecisionBucket, &c.SubmissionState, &c.RemoteMappingID, &c.RemoteReviewState, &c.RemoteVersion,
			&disabled, &locked, &corrected, &c.LockReason,
			&c.MatchVersion, &matchOutcome, &traceJSON, &c.CreatedAt, &c.UpdatedAt,
			&cv.WorkExternalID, &cv.WorkKind, &cv.WorkTitle,
			&cv.ResourceURL, &cv.ResourceTitle, &cv.ResourceThumbnailURL, &resDur, &cv.ResourceLang,
			&cv.ResourceCreator, &cv.ResourceCreatorID, &cv.ResourcePublishedAt, &cv.SourceKind, &cv.SourceRef, &cv.PermissionBasis,
		); err != nil {
			return nil, err
		}
		c.DeferredV1Category = deferred == 1
		c.RemoteResourceDisabled = disabled == 1
		c.HumanOverrideLocked = locked == 1
		c.HumanCorrected = corrected == 1
		c.MatchOutcome = domain.MatchOutcome(matchOutcome)
		c.MatchTraceJSON = traceJSON
		if traceJSON != "" && traceJSON != "{}" {
			var tr domain.MatchTrace
			if json.Unmarshal([]byte(traceJSON), &tr) == nil {
				c.MatchTrace = &tr
			}
		}
		if resDur.Valid {
			v := int(resDur.Int64)
			cv.ResourceDurationSeconds = &v
		}
		if tSeason.Valid {
			v := int(tSeason.Int64)
			c.Target.Season = &v
		}
		if tEpisode.Valid {
			v := int(tEpisode.Int64)
			c.Target.Episode = &v
		}
		if sSeason.Valid {
			v := int(sSeason.Int64)
			c.Spoilers.Season = &v
		}
		if sEpisode.Valid {
			v := int(sEpisode.Int64)
			c.Spoilers.Episode = &v
		}
		if extraJSON != "" && extraJSON != "[]" {
			_ = json.Unmarshal([]byte(extraJSON), &c.ExtraTargets)
		}
		out = append(out, cv)
	}
	return out, rows.Err()
}

// LoadCandidateEvidence returns stored signal descriptions for one candidate.
func (s *Store) LoadCandidateEvidence(ctx context.Context, candidateID int64) ([]domain.MatchSignal, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT signal_stage, signal_text, weight FROM matching_evidence WHERE candidate_id = ? ORDER BY id ASC`,
		candidateID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MatchSignal
	for rows.Next() {
		var sig domain.MatchSignal
		if err := rows.Scan(&sig.Stage, &sig.Text, &sig.Weight); err != nil {
			return nil, err
		}
		out = append(out, sig)
	}
	return out, rows.Err()
}

// RecordSubmission updates candidate submission state and appends immutable submission_history.
func (s *Store) RecordSubmission(ctx context.Context, params struct {
	CandidateID     int64
	IdempotencyKey  string
	PayloadHash     string
	DryRun          bool
	HTTPStatus      int
	Outcome         string
	RemoteMappingID string
	SubmissionState string
	RequestID       string
	ResponseExcerpt string
}) error {
	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO submission_history (
			candidate_id, idempotency_key, payload_hash, dry_run, http_status, outcome,
			remote_mapping_id, request_id, response_excerpt, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		params.CandidateID, params.IdempotencyKey, params.PayloadHash, boolToInt(params.DryRun),
		params.HTTPStatus, params.Outcome, params.RemoteMappingID, params.RequestID, params.ResponseExcerpt, now,
	); err != nil {
		_ = tx.Rollback()
		return err
	}

	if !params.DryRun || params.SubmissionState != "" {
		_, err = tx.ExecContext(ctx, `
			UPDATE candidate_associations
			SET submission_state = CASE WHEN ? != '' THEN ? ELSE submission_state END,
			    remote_mapping_id = CASE WHEN ? != '' THEN ? ELSE remote_mapping_id END,
			    updated_at = ?
			WHERE id = ?`,
			params.SubmissionState, params.SubmissionState, params.RemoteMappingID, params.RemoteMappingID, now, params.CandidateID,
		)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
	}

	return tx.Commit()
}

// ApplyRemoteSyncState synchronizes ExtrasDB review_state / version / disabled state onto local candidates and locks human decisions!
func (s *Store) ApplyRemoteSyncState(ctx context.Context, remoteMappingID string, reviewState string, version int, resourceDisabled bool) (int64, error) {
	return s.applyRemoteSyncState(ctx, remoteMappingID, reviewState, version, resourceDisabled, false)
}

// MarkCandidateHumanCorrected locks a remote-moderated/corrected mapping so reindex/reprocess never overwrites human decisions.
func (s *Store) MarkCandidateHumanCorrected(ctx context.Context, remoteMappingID string, reviewState string, version int, resourceDisabled bool) (int64, error) {
	return s.applyRemoteSyncState(ctx, remoteMappingID, reviewState, version, resourceDisabled, true)
}

func (s *Store) applyRemoteSyncState(ctx context.Context, remoteMappingID string, reviewState string, version int, resourceDisabled, humanCorrected bool) (int64, error) {
	lock := 0
	reason := ""
	switch reviewState {
	case "approved", "rejected", "withdrawn":
		lock = 1
		reason = "synced remote review_state=" + reviewState
	}
	if humanCorrected {
		lock = 1
		if reason == "" {
			reason = "synced remote human correction"
		}
	}
	if resourceDisabled {
		lock = 1
		reason = "synced remote resource disabled"
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE candidate_associations
		SET remote_review_state = ?,
		    remote_version = ?,
		    remote_resource_disabled = ?,
		    human_override_locked = CASE WHEN ? = 1 THEN 1 ELSE human_override_locked END,
		    human_corrected = CASE WHEN ? = 1 THEN 1 ELSE human_corrected END,
		    lock_reason = CASE WHEN ? = 1 THEN ? ELSE lock_reason END,
		    submission_state = CASE
		      WHEN ? = 1 THEN 'quarantined'
		      WHEN submission_state = 'pending_local' THEN 'submitted'
		      ELSE submission_state
		    END,
		    updated_at = ?
		WHERE remote_mapping_id = ?`,
		reviewState, version, boolToInt(resourceDisabled), lock, boolToInt(humanCorrected), lock, reason, boolToInt(resourceDisabled), nowUTC(), remoteMappingID,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecordFailure records or increments a failed operation, quarantining when permanent or max_retries reached.
func (s *Store) RecordFailure(ctx context.Context, opType, objectType string, objectID int64, payloadJSON, errCode, errMsg string, permanent bool, backoff time.Duration) error {
	now := nowUTC()
	nextRetry := time.Now().UTC().Add(backoff).Format(time.RFC3339Nano)
	if payloadJSON == "" {
		payloadJSON = "{}"
	}

	var existingRetries, maxRetries int
	err := s.db.QueryRowContext(ctx,
		`SELECT retry_count, max_retries FROM failed_operations WHERE op_type = ? AND object_type = ? AND object_id = ?`,
		opType, objectType, objectID,
	).Scan(&existingRetries, &maxRetries)
	if errors.Is(err, sql.ErrNoRows) {
		quarantined := 0
		if permanent {
			quarantined = 1
		}
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO failed_operations (
				op_type, object_type, object_id, payload_json, error_code, error_message,
				retry_count, max_retries, next_retry_at, quarantined, last_failed_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, 1, 5, ?, ?, ?, ?)`,
			opType, objectType, objectID, payloadJSON, errCode, errMsg, nextRetry, quarantined, now, now,
		)
		return err
	}
	if err != nil {
		return err
	}

	newRetries := existingRetries + 1
	quarantined := 0
	if permanent || newRetries >= maxRetries {
		quarantined = 1
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE failed_operations
		SET error_code = ?, error_message = ?, retry_count = ?, next_retry_at = ?, quarantined = ?, last_failed_at = ?
		WHERE op_type = ? AND object_type = ? AND object_id = ?`,
		errCode, errMsg, newRetries, nextRetry, quarantined, now, opType, objectType, objectID,
	)
	return err
}

// ClearFailure removes a recovered failed_operations entry cleanly.
func (s *Store) ClearFailure(ctx context.Context, opType, objectType string, objectID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM failed_operations WHERE op_type = ? AND object_type = ? AND object_id = ?`,
		opType, objectType, objectID,
	)
	return err
}

// FailedOperation represents one retryable or quarantined task.
type FailedOperation struct {
	ID           int64
	OpType       string
	ObjectType   string
	ObjectID     int64
	PayloadJSON  string
	ErrorCode    string
	ErrorMessage string
	RetryCount   int
	MaxRetries   int
	NextRetryAt  string
	Quarantined  bool
}

// ListRetryableFailures returns unquarantined failures eligible before `nowISO`.
func (s *Store) ListRetryableFailures(ctx context.Context, nowISO string, limit int) ([]FailedOperation, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, op_type, object_type, object_id, payload_json, error_code, error_message, retry_count, max_retries, next_retry_at, quarantined
		FROM failed_operations
		WHERE quarantined = 0 AND next_retry_at <= ?
		ORDER BY id ASC LIMIT ?`,
		nowISO, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FailedOperation
	for rows.Next() {
		var f FailedOperation
		var q int
		if err := rows.Scan(&f.ID, &f.OpType, &f.ObjectType, &f.ObjectID, &f.PayloadJSON, &f.ErrorCode, &f.ErrorMessage, &f.RetryCount, &f.MaxRetries, &f.NextRetryAt, &q); err != nil {
			return nil, err
		}
		f.Quarantined = q == 1
		out = append(out, f)
	}
	return out, rows.Err()
}

// RecordAPIUsage increments provider API call/unit counters per UTC day.
func (s *Store) RecordAPIUsage(ctx context.Context, provider, bucket string, requestsDelta, unitsDelta int) error {
	dateUTC := time.Now().UTC().Format("2006-01-02")
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO api_usage (provider, bucket, date_utc, requests_count, units_used, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, bucket, date_utc) DO UPDATE SET
			requests_count = api_usage.requests_count + excluded.requests_count,
			units_used = api_usage.units_used + excluded.units_used,
			updated_at = excluded.updated_at`,
		provider, bucket, dateUTC, requestsDelta, unitsDelta, nowUTC(),
	)
	return err
}

// GetTodayAPIUsage returns request and unit counts consumed today (UTC) for provider+bucket.
func (s *Store) GetTodayAPIUsage(ctx context.Context, provider, bucket string) (requests int, units int, err error) {
	dateUTC := time.Now().UTC().Format("2006-01-02")
	err = s.db.QueryRowContext(ctx,
		`SELECT requests_count, units_used FROM api_usage WHERE provider = ? AND bucket = ? AND date_utc = ?`,
		provider, bucket, dateUTC,
	).Scan(&requests, &units)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return requests, units, err
}

// PruneExpiredProviderMetadata scrubs expired raw provider metadata (e.g., >30-day YouTube non-authorized data)
// while preserving canonical outbound URLs, candidate associations, and locked review state.
func (s *Store) PruneExpiredProviderMetadata(ctx context.Context, nowISO string) (resourcesRedacted int64, episodesCleared int64, err error) {
	if nowISO == "" {
		nowISO = nowUTC()
	}
	res1, err := s.db.ExecContext(ctx, `
		UPDATE discovered_resources
		SET title = '[redacted: expired provider metadata]',
		    description_excerpt = '',
		    channel_title = '',
		    thumbnail_url = '',
		    raw_metadata_json = '{}',
		    raw_metadata_redacted = 1,
		    updated_at = ?
		WHERE raw_metadata_redacted = 0
		  AND metadata_expires_at != ''
		  AND metadata_expires_at <= ?`,
		nowISO, nowISO,
	)
	if err != nil {
		return 0, 0, err
	}
	resourcesRedacted, _ = res1.RowsAffected()

	res2, err := s.db.ExecContext(ctx, `
		UPDATE seasons_episodes
		SET metadata_expires_at = '',
		    updated_at = ?
		WHERE metadata_expires_at != ''
		  AND metadata_expires_at <= ?`,
		nowISO, nowISO,
	)
	if err != nil {
		return resourcesRedacted, 0, err
	}
	episodesCleared, _ = res2.RowsAffected()
	return resourcesRedacted, episodesCleared, nil
}

// StartJob records the start of a resumable processing job.
func (s *Store) StartJob(ctx context.Context, jobType string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO processing_jobs (job_type, status, started_at) VALUES (?, 'running', ?)`,
		jobType, nowUTC(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishJob updates a processing job's final state and cursor.
func (s *Store) FinishJob(ctx context.Context, jobID int64, status string, lastProcessedID int64, processed, matched, submitted, errCount int, details string) error {
	if details == "" {
		details = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE processing_jobs
		SET status = ?, last_processed_id = ?, processed_count = ?, matched_count = ?,
		    submitted_count = ?, error_count = ?, finished_at = ?, details_json = ?
		WHERE id = ?`,
		status, lastProcessedID, processed, matched, submitted, errCount, nowUTC(), details, jobID,
	)
	return err
}

// StatusSummary captures high-level store telemetry.
type StatusSummary struct {
	CatalogueWorks       int            `json:"catalogue_works"`
	SeasonsEpisodes      int            `json:"seasons_episodes"`
	Sources              int            `json:"sources"`
	DiscoveredResources  int            `json:"discovered_resources"`
	CandidatesTotal      int            `json:"candidates_total"`
	CandidatesByBucket   map[string]int `json:"candidates_by_bucket"`
	CandidatesBySubState map[string]int `json:"candidates_by_submission_state"`
	HumanLockedCount     int            `json:"human_locked_count"`
	FailedRetryable      int            `json:"failed_retryable"`
	FailedQuarantined    int            `json:"failed_quarantined"`
	RedactedResources    int            `json:"redacted_resources"`
}

// GetStatusSummary computes concise counts across local SQLite tables.
func (s *Store) GetStatusSummary(ctx context.Context) (StatusSummary, error) {
	out := StatusSummary{
		CandidatesByBucket:   map[string]int{},
		CandidatesBySubState: map[string]int{},
	}
	queries := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(1) FROM catalogue_items`, &out.CatalogueWorks},
		{`SELECT COUNT(1) FROM seasons_episodes`, &out.SeasonsEpisodes},
		{`SELECT COUNT(1) FROM sources`, &out.Sources},
		{`SELECT COUNT(1) FROM discovered_resources`, &out.DiscoveredResources},
		{`SELECT COUNT(1) FROM candidate_associations`, &out.CandidatesTotal},
		{`SELECT COUNT(1) FROM candidate_associations WHERE human_override_locked = 1`, &out.HumanLockedCount},
		{`SELECT COUNT(1) FROM failed_operations WHERE quarantined = 0`, &out.FailedRetryable},
		{`SELECT COUNT(1) FROM failed_operations WHERE quarantined = 1`, &out.FailedQuarantined},
		{`SELECT COUNT(1) FROM discovered_resources WHERE raw_metadata_redacted = 1`, &out.RedactedResources},
	}
	for _, q := range queries {
		if err := s.db.QueryRowContext(ctx, q.sql).Scan(q.dest); err != nil {
			return out, err
		}
	}

	bRows, err := s.db.QueryContext(ctx, `SELECT decision_bucket, COUNT(1) FROM candidate_associations GROUP BY decision_bucket`)
	if err != nil {
		return out, err
	}
	for bRows.Next() {
		var k string
		var cnt int
		if err := bRows.Scan(&k, &cnt); err != nil {
			_ = bRows.Close()
			return out, err
		}
		out.CandidatesByBucket[k] = cnt
	}
	_ = bRows.Close()

	sRows, err := s.db.QueryContext(ctx, `SELECT submission_state, COUNT(1) FROM candidate_associations GROUP BY submission_state`)
	if err != nil {
		return out, err
	}
	for sRows.Next() {
		var k string
		var cnt int
		if err := sRows.Scan(&k, &cnt); err != nil {
			_ = sRows.Close()
			return out, err
		}
		out.CandidatesBySubState[k] = cnt
	}
	_ = sRows.Close()

	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCatalogueItem(row rowScanner) (domain.CatalogueItem, error) {
	var item domain.CatalogueItem
	var releaseYear, disambigOverride sql.NullInt64
	var aliasesJSON, excludeJSON, extJSON, kwJSON string
	var reqDisambig, enabled int
	err := row.Scan(
		&item.ID, &item.Provider, &item.Kind, &item.ExternalID, &item.Title, &item.OriginalTitle, &item.DisplayName,
		&releaseYear, &item.OriginCountry, &item.OriginalLanguage, &aliasesJSON, &excludeJSON, &extJSON,
		&reqDisambig, &disambigOverride,
		&item.PosterPath, &item.BackdropPath, &item.Overview, &item.VoteAverage, &item.Popularity, &item.Status, &kwJSON,
		&enabled, &item.MetadataSource, &item.MetadataFetchedAt, &item.MetadataExpiresAt,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return domain.CatalogueItem{}, err
	}
	if releaseYear.Valid {
		v := int(releaseYear.Int64)
		item.ReleaseYear = &v
	}
	item.RequireDisambiguation = reqDisambig == 1
	if disambigOverride.Valid {
		v := disambigOverride.Int64 == 1
		item.RequireDisambiguationOverride = &v
	}
	item.Enabled = enabled == 1
	_ = json.Unmarshal([]byte(aliasesJSON), &item.Aliases)
	_ = json.Unmarshal([]byte(excludeJSON), &item.ExcludeTerms)
	_ = json.Unmarshal([]byte(extJSON), &item.ExternalIDs)
	_ = json.Unmarshal([]byte(kwJSON), &item.ContextKeywords)
	if item.Aliases == nil {
		item.Aliases = []string{}
	}
	if item.ExcludeTerms == nil {
		item.ExcludeTerms = []string{}
	}
	if item.ExternalIDs == nil {
		item.ExternalIDs = map[string]string{}
	}
	if item.ContextKeywords == nil {
		item.ContextKeywords = []string{}
	}
	return item, nil
}

func resolveTraceJSON(c *domain.CandidateAssociation) string {
	if c == nil {
		return "{}"
	}
	if strings.TrimSpace(c.MatchTraceJSON) != "" {
		return c.MatchTraceJSON
	}
	if c.MatchTrace != nil {
		if b, err := json.Marshal(c.MatchTrace); err == nil {
			return string(b)
		}
	}
	return "{}"
}

func nowUTC() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// IsCandidateSubmitBlocked reports whether a candidate is locked or remotely disabled and must not be retried.
func (s *Store) IsCandidateSubmitBlocked(ctx context.Context, candidateID int64) (bool, error) {
	var locked, corrected, disabled int
	err := s.db.QueryRowContext(ctx,
		`SELECT human_override_locked, human_corrected, remote_resource_disabled FROM candidate_associations WHERE id = ?`,
		candidateID,
	).Scan(&locked, &corrected, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return locked == 1 || corrected == 1 || disabled == 1, nil
}

// ListLockedResourceIDs returns the set of resource IDs that have at least one human-locked or human-corrected candidate.
func (s *Store) ListLockedResourceIDs(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT resource_id FROM candidate_associations WHERE human_override_locked = 1 OR human_corrected = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullIntPtr(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullInt64Ptr(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
