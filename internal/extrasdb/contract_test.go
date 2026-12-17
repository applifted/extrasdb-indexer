package extrasdb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
