package extrasdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestCandidatePayloadConformsToExtrasDBSchema(t *testing.T) {
	schemaPath := filepath.Join("..", "..", "testdata", "contracts", "candidate.v1.schema.json")
	rawSchema, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read schema %s: %v", schemaPath, err)
	}
	var schemaDoc struct {
		AdditionalProperties bool     `json:"additionalProperties"`
		Required             []string `json:"required"`
		Properties           map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(rawSchema, &schemaDoc); err != nil {
		t.Fatal(err)
	}

	s2, e4 := 2, 4
	samples := []struct {
		name string
		cv   store.CandidateView
	}{
		{
			name: "tv_episode",
			cv: store.CandidateView{
				Candidate: domain.CandidateAssociation{
					ResourceID:          1,
					Target:              domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: &s2, Episode: &e4, Ordering: "aired"},
					Category:            domain.ExtrasCategoryBreakdown,
					Subcategory:         domain.SubcategoryEndingExplained,
					Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughEpisode, Season: &s2, Episode: &e4},
					CompositeConfidence: 0.96,
				},
				WorkExternalID:  "95396",
				WorkKind:        domain.MediaKindTV,
				ResourceURL:     "https://www.youtube.com/watch?v=xEQP4VVuyrY",
				ResourceLang:    "en",
				ResourceCreator: "Think Story",
				SourceKind:      "curator",
				SourceRef:       "pilot-1",
				PermissionBasis: "curator verified",
			},
		},
		{
			name: "movie_bloopers",
			cv: store.CandidateView{
				Candidate: domain.CandidateAssociation{
					ResourceID:          2,
					Target:              domain.TargetSpec{Scope: domain.TargetScopeMovie, Ordering: "aired"},
					Category:            domain.ExtrasCategoryBloopers,
					Subcategory:         domain.SubcategoryBloopers,
					Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughMovie},
					CompositeConfidence: 0.92,
				},
				WorkExternalID:  "900002",
				WorkKind:        domain.MediaKindMovie,
				ResourceURL:     "https://www.youtube.com/watch?v=M7lc1UVf-VE",
				ResourceLang:    "en-US",
				SourceKind:      "feed",
				SourceRef:       "feed-2",
				PermissionBasis: "feed verified",
			},
		},
	}

	urlRe := regexp.MustCompile(`^https://www\.youtube\.com/watch\?v=[A-Za-z0-9_-]{11}$`)
	for _, sample := range samples {
		payload := BuildCandidatePayload(sample.cv, []domain.MatchSignal{{Stage: "title", Text: "Exact match", Weight: 0.5}}, "extrasdb-indexer")
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) >= MaxPayloadBytes {
			t.Fatalf("%s exceeds 32 KiB", sample.name)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		for _, reqKey := range schemaDoc.Required {
			if _, ok := m[reqKey]; !ok {
				t.Fatalf("%s missing required key %q", sample.name, reqKey)
			}
		}
		// Ensure no extra unpermitted keys (matching additionalProperties: false).
		for k := range m {
			if _, ok := schemaDoc.Properties[k]; !ok {
				t.Fatalf("%s emitted disallowed extra field %q", sample.name, k)
			}
		}
		// Never emit review/publication keys.
		for _, forbidden := range []string{"review_state", "publish", "approved", "export_eligible", "public_link_eligible"} {
			if _, ok := m[forbidden]; ok {
				t.Fatalf("%s leaked forbidden field %q", sample.name, forbidden)
			}
		}
		resMap := m["resource"].(map[string]any)
		if !urlRe.MatchString(resMap["url"].(string)) {
			t.Fatalf("%s non-canonical URL: %v", sample.name, resMap["url"])
		}
		// Confirm subcategory is within schema enum.
		sub := m["subcategory"].(string)
		allowed := schemaDoc.Properties["subcategory"].Enum
		found := false
		for _, a := range allowed {
			if a == sub {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s invalid subcategory %q", sample.name, sub)
		}
		_ = strings.TrimSpace(sub)
	}
}

func TestV3WorkAndCandidatePayloadsAndModerationMappings(t *testing.T) {
	y2024 := 2024
	item := domain.CatalogueItem{
		Provider:         "tmdb",
		ExternalID:       "106379",
		Kind:             domain.MediaKindTV,
		Title:            "Fallout",
		DisplayName:      "Fallout",
		ReleaseYear:      &y2024,
		OriginalLanguage: "en",
		Overview:         "Post-apocalyptic Los Angeles.",
		PosterPath:       "/fallout_poster.jpg",
		BackdropPath:     "/fallout_backdrop.jpg",
		VoteAverage:      8.4,
		Popularity:       320.5,
		Status:           "Returning Series",
	}
	episodes := []domain.EpisodeRecord{
		{
			SeasonNumber:   1,
			IsSeasonRecord: true,
			Title:          "Season 1",
			Overview:       "Out of the vault.",
			PosterPath:     "/s1.jpg",
			AirDate:        "2024-04-10",
			EpisodeCount:   8,
		},
		{
			SeasonNumber:  1,
			EpisodeNumber: 1,
			Title:         "The End",
			Overview:      "Lucy leaves Vault 33.",
			StillPath:     "/s1e1.jpg",
			AirDate:       "2024-04-10",
			Runtime:       domain.IntPtr(74),
		},
	}

	workPayload := BuildWorkPayload(item, episodes)
	if workPayload.PosterPath == nil || *workPayload.PosterPath != "/fallout_poster.jpg" ||
		workPayload.BackdropPath == nil || *workPayload.BackdropPath != "/fallout_backdrop.jpg" ||
		workPayload.Overview == nil || *workPayload.Overview == "" ||
		len(workPayload.Seasons) != 1 || len(workPayload.Episodes) != 1 ||
		workPayload.Episodes[0].StillPath == nil || *workPayload.Episodes[0].StillPath != "/s1e1.jpg" {
		t.Fatalf("unexpected v3 work payload: %+v", workPayload)
	}

	s1 := 1
	dur := 845
	cv := store.CandidateView{
		WorkExternalID:          "106379",
		WorkKind:                domain.MediaKindTV,
		WorkTitle:               "Fallout",
		ResourceURL:             "https://www.youtube.com/watch?v=falV3abc123",
		ResourceTitle:           "Fallout Season 1 Breakdown",
		ResourceThumbnailURL:    "https://i.ytimg.com/vi/falV3abc123/hqdefault.jpg",
		ResourceDurationSeconds: &dur,
		ResourceLang:            "en",
		ResourceCreator:         "New Rockstars",
		ResourceCreatorID:       "UC_NR_1",
		ResourcePublishedAt:     "2024-04-15T12:00:00Z",
		SourceKind:              "creator_feed",
		SourceRef:               "new-rockstars",
		PermissionBasis:         "independent_link",
		Candidate: domain.CandidateAssociation{
			CatalogueItemID:     1,
			Target:              domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: &s1, Ordering: "aired"},
			Category:            domain.ExtrasCategoryBreakdown,
			Subcategory:         domain.SubcategoryBreakdown,
			Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughSeason, Season: &s1},
			MediaConfidence:     0.97,
			TargetConfidence:    0.95,
			CategoryConfidence:  0.94,
			SpoilerConfidence:   0.92,
			CompositeConfidence: 0.96,
			MatchVersion:        domain.MatchVersion,
			MatchOutcome:        domain.MatchOutcomeSingle,
			MatchTrace: &domain.MatchTrace{
				MatchVersion:         domain.MatchVersion,
				Outcome:              domain.MatchOutcomeSingle,
				MediaConfidence:      0.97,
				CoordinateConfidence: 0.95,
			},
		},
	}

	sigs := []domain.MatchSignal{{Stage: "title", Text: "Exact work phrase match", Weight: 0.55}}
	candPayload := BuildCandidatePayload(cv, sigs, "extrasdb-indexer")
	rawCand, err := json.Marshal(candPayload)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(rawCand, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"match_version", "match_outcome", "media_confidence", "coordinate_confidence", "classification_confidence", "spoiler_confidence", "match_signals"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("expected v3 candidate key %q in %s", k, string(rawCand))
		}
	}
	resObj := m["resource"].(map[string]any)
	for _, rk := range []string{"title", "thumbnail_url", "duration_seconds", "creator_name", "creator_id", "published_at"} {
		if _, ok := resObj[rk]; !ok {
			t.Fatalf("expected v3 resource key %q in %v", rk, resObj)
		}
	}

	// Verify RegisterWorkWithEpisodes and ListModerationMappings HTTP calls.
	var sawModQuery string
	var sawWorkStillPath bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/internal/v1/works" && r.Method == http.MethodPost:
			var req WorkPayload
			_ = json.NewDecoder(r.Body).Decode(&req)
			if len(req.Episodes) == 1 && req.Episodes[0].StillPath != nil && *req.Episodes[0].StillPath == "/s1e1.jpg" {
				sawWorkStillPath = true
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"created":true,"work":{"id":"w1","media_kind":"tv","display_name":"Fallout"},"request_id":"req_w"}`))
		case r.URL.Path == "/internal/v1/candidates" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":                "map_list_1",
					"review_state":      "pending",
					"version":           2,
					"human_corrected":   true,
					"corrected_from_id": "map_list_0",
					"superseded_by_id":  nil,
					"spoilers":          map[string]any{"status": "unknown"},
					"work":              map[string]any{"id": "w1", "provider": "tmdb", "kind": "tv", "tmdb_id": "106379", "display_name": "Fallout"},
					"target":            map[string]any{"id": "t1", "scope": "series", "ordering": "aired"},
					"resource":          map[string]any{"id": "res_1", "kind": "video", "provider": "youtube", "canonical_url": "https://www.youtube.com/watch?v=abc", "language": "en", "availability": "available"},
				}},
				"next_cursor": nil,
				"request_id":  "req_list",
			})
		case r.URL.Path == "/internal/v1/candidates/map_det_1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mapping": map[string]any{
					"id":                "map_det_1",
					"review_state":      "withdrawn",
					"version":           4,
					"human_corrected":   true,
					"corrected_from_id": nil,
					"superseded_by_id":  "map_det_2",
					"spoilers":          map[string]any{"status": "unknown"},
					"work":              map[string]any{"id": "w1", "provider": "tmdb", "kind": "tv", "tmdb_id": "106379", "display_name": "Fallout"},
					"target":            map[string]any{"id": "t1", "scope": "series", "ordering": "aired"},
					"resource":          map[string]any{"id": "res_2", "kind": "video", "provider": "youtube", "canonical_url": "https://www.youtube.com/watch?v=def", "language": "en", "availability": "available"},
				},
				"request_id": "req_det",
			})
		case r.URL.Path == "/internal/v1/moderation/mappings" && r.Method == http.MethodGet:
			sawModQuery = r.URL.RawQuery
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":                "map_mod_2",
					"review_state":      "approved",
					"version":           3,
					"human_corrected":   true,
					"corrected_from_id": "map_mod_1",
					"resource":          map[string]any{"id": "res_1", "availability": "available"},
				}},
				"next_offset": nil,
				"request_id":  "req_mod",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli, err := NewClient(struct {
		BaseURL    string
		Token      string
		HTTPClient *http.Client
		RPS        float64
		Burst      int
		MaxRetries int
		Timeout    time.Duration
	}{
		BaseURL: srv.URL, Token: "tok", HTTPClient: srv.Client(), RPS: 50, Burst: 10, Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cli.RegisterWorkWithEpisodes(ctx, item, episodes); err != nil {
		t.Fatalf("RegisterWorkWithEpisodes failed: %v", err)
	}
	if !sawWorkStillPath {
		t.Fatal("expected RegisterWorkWithEpisodes to serialize episode still_path in v3 work payload")
	}

	modResp, err := cli.ListModerationMappings(ctx, ModerationMappingsQuery{Status: "all", Limit: 50, Offset: 10})
	if err != nil {
		t.Fatalf("ListModerationMappings failed: %v", err)
	}
	if !strings.Contains(sawModQuery, "limit=50") || !strings.Contains(sawModQuery, "offset=10") || !strings.Contains(sawModQuery, "status=all") {
		t.Fatalf("unexpected moderation query string: %q", sawModQuery)
	}
	if len(modResp.Items) != 1 || !modResp.Items[0].HumanCorrected || modResp.Items[0].CorrectedFromID == nil || *modResp.Items[0].CorrectedFromID != "map_mod_1" {
		t.Fatalf("unexpected moderation response: %+v", modResp)
	}

	listResp, err := cli.ListExistingCandidates(ctx, "tv", "106379", "", 20, "")
	if err != nil {
		t.Fatalf("ListExistingCandidates failed: %v", err)
	}
	if len(listResp.Items) != 1 || !listResp.Items[0].HumanCorrected || listResp.Items[0].CorrectedFromID == nil || *listResp.Items[0].CorrectedFromID != "map_list_0" {
		t.Fatalf("unexpected ListExistingCandidates human_corrected decoding: %+v", listResp)
	}

	detResp, err := cli.GetCandidateStatus(ctx, "map_det_1")
	if err != nil {
		t.Fatalf("GetCandidateStatus failed: %v", err)
	}
	if !detResp.HumanCorrected || detResp.SupersededByID == nil || *detResp.SupersededByID != "map_det_2" {
		t.Fatalf("unexpected GetCandidateStatus superseded_by_id decoding: %+v", detResp)
	}
}
