package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/catalogue"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestCanonicalizeYouTubeURL(t *testing.T) {
	validCases := []struct {
		raw      string
		wantID   string
		wantURL  string
		wantShrt bool
	}{
		{"https://youtu.be/dQw4w9WgXcQ?si=track123", "dQw4w9WgXcQ", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", false},
		{"https://m.youtube.com/watch?v=M7lc1UVf-VE&feature=share", "M7lc1UVf-VE", "https://www.youtube.com/watch?v=M7lc1UVf-VE", false},
		{"https://www.youtube.com/shorts/JGwWNGJdvx8?feature=share", "JGwWNGJdvx8", "https://www.youtube.com/watch?v=JGwWNGJdvx8", true},
	}
	for _, tc := range validCases {
		got, err := CanonicalizeYouTubeURL(tc.raw)
		if err != nil {
			t.Fatalf("CanonicalizeYouTubeURL(%q) error: %v", tc.raw, err)
		}
		if got.ProviderItemID != tc.wantID || got.CanonicalURL != tc.wantURL || got.IsShort != tc.wantShrt {
			t.Fatalf("CanonicalizeYouTubeURL(%q) = %+v", tc.raw, got)
		}
	}

	invalidCases := []string{
		"http://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ",
		"https://user:pass@www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?v=other123456",
		"https://www.youtube.com/watch?v=short",
		"https://example.org/watch/fixture-1",
	}
	for _, bad := range invalidCases {
		if _, err := CanonicalizeYouTubeURL(bad); err == nil {
			t.Fatalf("expected CanonicalizeYouTubeURL(%q) to fail", bad)
		}
	}
}

func TestYouTubeLiveAndSearchDefaultDisabledAndQuotaAndWebSub(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yt.db"), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Disabled by default fails closed with ErrYouTubeLiveDisabled.
	disabledYT := NewYouTubeClient(struct {
		BaseURL               string
		APIKey                string
		LiveEnabled           bool
		TargetedSearchEnabled bool
		DailyQuotaLimit       int
		DailySearchLimit      int
		NonAuthorizedTTL      time.Duration
		RPS                   float64
		Burst                 int
		HTTPClient            *http.Client
		Store                 *store.Store
	}{Store: st})
	if _, err := disabledYT.DiscoverCreatorUploads(ctx, DefaultCreatorSeeds()[0], 1); !errors.Is(err, ErrYouTubeLiveDisabled) {
		t.Fatalf("expected ErrYouTubeLiveDisabled, got %v", err)
	}

	// Mock YouTube Data API v3 verifying channel resolution + uploads + 30-day TTL + quota tracking.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/channels":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":      "UC1234567890abcdef",
					"snippet": map[string]any{"title": "Think Story", "customUrl": "@ThinkStory"},
					"contentDetails": map[string]any{
						"relatedPlaylists": map[string]any{"uploads": "UU1234567890abcdef"},
					},
				}},
			})
		case "/playlistItems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"snippet": map[string]any{
						"publishedAt": "2025-02-08T15:00:00Z",
						"channelId":   "UC1234567890abcdef",
						"title":       "Severance S02E04 Breakdown",
						"resourceId":  map[string]any{"videoId": "dQw4w9WgXcQ"},
					},
				}},
			})
		case "/videos":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id": "dQw4w9WgXcQ",
					"snippet": map[string]any{
						"publishedAt":          "2025-02-08T15:00:00Z",
						"channelId":            "UC1234567890abcdef",
						"channelTitle":         "Think Story",
						"title":                "Severance S02E04 Breakdown",
						"description":          "Frame-by-frame analysis of Woe's Hollow.",
						"defaultAudioLanguage": "en",
					},
					"contentDetails": map[string]any{"duration": "PT14M20S"},
				}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	liveYT := NewYouTubeClient(struct {
		BaseURL               string
		APIKey                string
		LiveEnabled           bool
		TargetedSearchEnabled bool
		DailyQuotaLimit       int
		DailySearchLimit      int
		NonAuthorizedTTL      time.Duration
		RPS                   float64
		Burst                 int
		HTTPClient            *http.Client
		Store                 *store.Store
	}{
		BaseURL:          srv.URL,
		APIKey:           "mock-api-key",
		LiveEnabled:      true,
		DailyQuotaLimit:  1000,
		DailySearchLimit: 10,
		NonAuthorizedTTL: 720 * time.Hour,
		RPS:              50,
		Burst:            10,
		HTTPClient:       srv.Client(),
		Store:            st,
	})

	created, err := liveYT.DiscoverCreatorUploads(ctx, CreatorSource{Key: "ThinkStory", DisplayName: "Think Story", Handle: "@ThinkStory"}, 1)
	if err != nil || created != 1 {
		t.Fatalf("DiscoverCreatorUploads created=%d err=%v", created, err)
	}
	// Targeted search still blocked even when liveEnabled=true if targetedSearchEnabled=false.
	if _, err := liveYT.DiscoverTargetedSearch(ctx, domain.CatalogueItem{ExternalID: "95396"}, []string{"Severance"}, 5); !errors.Is(err, ErrYouTubeSearchOff) {
		t.Fatalf("expected ErrYouTubeSearchOff, got %v", err)
	}

	reqGen, unitGen, err := st.GetTodayAPIUsage(ctx, "youtube", "general")
	if err != nil || reqGen != 3 || unitGen != 3 {
		t.Fatalf("unexpected api_usage: req=%d units=%d err=%v", reqGen, unitGen, err)
	}

	// Test WebSub Atom XML parser cleanly.
	atom := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <yt:videoId>M7lc1UVf-VE</yt:videoId>
    <yt:channelId>UC1234567890abcdef</yt:channelId>
    <title>Severance S02E05 Breakdown</title>
    <link rel="alternate" href="https://www.youtube.com/watch?v=M7lc1UVf-VE"/>
    <author><name>Think Story</name></author>
    <published>2025-02-15T12:00:00Z</published>
  </entry>
</feed>`)
	leads, err := ParseWebSubAtomFeed(atom, 720*time.Hour)
	if err != nil || len(leads) != 1 || leads[0].ProviderItemID != "M7lc1UVf-VE" || !leads[0].ChannelVerified {
		t.Fatalf("ParseWebSubAtomFeed failed: leads=%+v err=%v", leads, err)
	}
}

func TestTMDBFixtureVideosAndMockHTTP(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "tmdb.db"), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sf, err := catalogue.LoadShowsFile(filepath.Join("..", "..", "shows.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogue.ImportShows(ctx, st, sf, 10); err != nil {
		t.Fatal(err)
	}
	resolver, err := catalogue.LoadFixtureMetadataResolver(filepath.Join("..", "..", "testdata", "pilot", "catalogue_metadata.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := catalogue.Bootstrap(ctx, st, resolver, 10, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}

	tmdbCli := NewTMDBClient(struct {
		BaseURL    string
		APIKey     string
		Enabled    bool
		CacheTTL   time.Duration
		RPS        float64
		Burst      int
		HTTPClient *http.Client
		Store      *store.Store
	}{Store: st})

	works, err := st.ListCatalogueItems(ctx, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := tmdbCli.DiscoverVideosFromFixture(ctx, st, resolver, works)
	if err != nil || inserted < 4 {
		t.Fatalf("DiscoverVideosFromFixture inserted=%d err=%v", inserted, err)
	}

	// Verify live HTTP mock path when explicitly enabled.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tv/95396" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                95396,
				"name":              "Severance",
				"original_name":     "Severance",
				"original_language": "en",
				"origin_country":    []string{"US"},
				"first_air_date":    "2022-02-18",
				"seasons":           []any{},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	liveTMDB := NewTMDBClient(struct {
		BaseURL    string
		APIKey     string
		Enabled    bool
		CacheTTL   time.Duration
		RPS        float64
		Burst      int
		HTTPClient *http.Client
		Store      *store.Store
	}{BaseURL: srv.URL, APIKey: "mock-key", Enabled: true, RPS: 50, Burst: 10, HTTPClient: srv.Client(), Store: st})

	meta, err := liveTMDB.ResolveWorkMetadata(ctx, domain.CatalogueItem{Kind: domain.MediaKindTV, ExternalID: "95396"})
	if err != nil || meta.Title != "Severance" {
		t.Fatalf("ResolveWorkMetadata failed: meta=%+v err=%v", meta, err)
	}
}
