package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// JSONLRecord represents one line in an independent submission / authorized creator feed JSONL file.
type JSONLRecord struct {
	Provider        string `json:"provider"`
	URL             string `json:"url"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	Language        string `json:"language"`
	Creator         string `json:"creator"`
	ChannelID       string `json:"channel_id"`
	ChannelVerified bool   `json:"channel_verified"`
	PublishedAt     string `json:"published_at"`
	DurationSeconds *int   `json:"duration_seconds"`
	ThumbnailURL    string `json:"thumbnail_url"`
	SourceKind      string `json:"source_kind"`
	SourceRef       string `json:"source_ref"`
	PermissionBasis string `json:"permission_basis"`
	SeedTMDBID      string `json:"seed_tmdb_id"`
	SeedKind        string `json:"seed_kind"`
}

// ImportJSONLFeed reads an offline JSONL feed of candidate video leads (independent links or authorized feeds)
// and stores valid canonicalized resources into SQLite idempotently.
func ImportJSONLFeed(ctx context.Context, st *store.Store, path string, defaultTTL time.Duration) (imported int, skippedInvalid int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, fmt.Errorf("open jsonl feed %q: %w", path, err)
	}
	defer f.Close()

	now := time.Now().UTC()
	nowISO := now.Format(time.RFC3339Nano)
	expISO := ""
	if defaultTTL > 0 {
		expISO = now.Add(defaultTTL).Format(time.RFC3339Nano)
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec JSONLRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			skippedInvalid++
			_ = st.RecordFailure(ctx, "jsonl_parse", "file", int64(lineNo), "", "INVALID_JSON", err.Error(), true, time.Hour)
			continue
		}

		canon, err := CanonicalizeYouTubeURL(rec.URL)
		if err != nil {
			skippedInvalid++
			_ = st.RecordFailure(ctx, "jsonl_url", "file", int64(lineNo), line, "INVALID_URL", err.Error(), true, time.Hour)
			continue
		}

		var seedID *int64
		if rec.SeedTMDBID != "" {
			k := domain.MediaKind(rec.SeedKind)
			if k == "" {
				k = domain.MediaKindTV
			}
			if w, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", k, rec.SeedTMDBID); err == nil && w != nil {
				id := w.ID
				seedID = &id
			}
		}

		srcKind := strings.TrimSpace(rec.SourceKind)
		if srcKind == "" {
			srcKind = "feed"
		}
		srcRef := strings.TrimSpace(rec.SourceRef)
		if srcRef == "" {
			srcRef = fmt.Sprintf("feed:%s:line:%d", path, lineNo)
		}
		perm := strings.TrimSpace(rec.PermissionBasis)
		if perm == "" {
			perm = "authorized creator feed or independent link"
		}
		lang := strings.ToLower(strings.TrimSpace(rec.Language))
		if lang == "" {
			lang = "en"
		}

		res := domain.DiscoveredResource{
			Provider:            canon.Provider,
			ProviderItemID:      canon.ProviderItemID,
			CanonicalURL:        canon.CanonicalURL,
			SourceKind:          srcKind,
			SourceRef:           srcRef,
			PermissionBasis:     perm,
			SeedCatalogueItemID: seedID,
			ChannelID:           strings.TrimSpace(rec.ChannelID),
			ChannelTitle:        strings.TrimSpace(rec.Creator),
			ChannelVerified:     rec.ChannelVerified,
			Title:               strings.TrimSpace(rec.Title),
			DescriptionExcerpt:  strings.TrimSpace(rec.Description),
			Language:            lang,
			PublishedAt:         strings.TrimSpace(rec.PublishedAt),
			DurationSeconds:     rec.DurationSeconds,
			ThumbnailURL:        firstHTTPS(rec.ThumbnailURL),
			IsShort:             canon.IsShort,
			RawMetadataJSON:     "{}",
			MetadataFetchedAt:   nowISO,
			MetadataExpiresAt:   expISO,
			ProcessingStatus:    "new",
		}
		if _, err := st.UpsertDiscoveredResource(ctx, &res); err != nil {
			return imported, skippedInvalid, err
		}
		imported++
	}
	if err := scanner.Err(); err != nil {
		return imported, skippedInvalid, err
	}
	return imported, skippedInvalid, nil
}
