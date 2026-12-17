package extrasdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestClientRetryAndEndpoints(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer prod-token-123" && r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/candidates/validate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":             true,
				"would_outcome":     "create",
				"canonical_url":     "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
				"work_registered":   true,
				"resource_disabled": false,
				"request_id":        "req_val",
			})
		case "/internal/v1/candidates":
			if r.Method == http.MethodPost {
				n := attempts.Add(1)
				if n == 1 {
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":{"code":"RATE_LIMITED","message":"slow down"},"request_id":"req_429"}`))
					return
				}
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"outcome": "created",
					"mapping": map[string]any{
						"id":            "map_abc",
						"review_state":  "pending",
						"version":       1,
						"category":      "breakdown",
						"subcategory":   "ending_explained",
						"canonical_url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
					},
					"request_id": "req_201",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":           "map_abc",
					"review_state": "approved",
					"version":      2,
					"category":     "breakdown",
					"subcategory":  "ending_explained",
				}},
				"next_cursor": nil,
				"request_id":  "req_list",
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
	}{BaseURL: srv.URL, Token: "prod-token-123", HTTPClient: srv.Client(), RPS: 100, Burst: 10, MaxRetries: 2})
	if err != nil {
		t.Fatal(err)
	}

	s2, e4 := 2, 4
	cv := store.CandidateView{
		Candidate: domain.CandidateAssociation{
			ResourceID:          1,
			Target:              domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: &s2, Episode: &e4, Ordering: "aired"},
			Category:            domain.ExtrasCategoryBreakdown,
			Subcategory:         domain.SubcategoryEndingExplained,
			Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughEpisode, Season: &s2, Episode: &e4},
			MediaConfidence:     0.98,
			TargetConfidence:    0.96,
			CategoryConfidence:  0.94,
			SpoilerConfidence:   0.90,
			CompositeConfidence: 0.96,
		},
		WorkExternalID:  "95396",
		WorkKind:        domain.MediaKindTV,
		WorkTitle:       "Severance",
		ResourceURL:     "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		ResourceLang:    "en",
		ResourceCreator: "Think Story",
		SourceKind:      "curator",
		SourceRef:       "ref-1",
		PermissionBasis: "curator verified",
	}
	payload := BuildCandidatePayload(cv, []domain.MatchSignal{{Stage: "title", Text: "Exact series title", Weight: 0.4}}, "extrasdb-indexer")
	key, _, err := ComputeIdempotencyKey("idx", payload)
	if err != nil {
		t.Fatal(err)
	}

	valRes, err := cli.ValidateCandidate(context.Background(), payload)
	if err != nil || !valRes.Valid || valRes.WouldOutcome != "create" {
		t.Fatalf("ValidateCandidate = %+v err=%v", valRes, err)
	}

	subRes, err := cli.SubmitCandidate(context.Background(), key, payload)
	if err != nil || subRes.Mapping.ID != "map_abc" || attempts.Load() != 2 {
		t.Fatalf("SubmitCandidate = %+v attempts=%d err=%v", subRes, attempts.Load(), err)
	}

	listRes, err := cli.ListExistingCandidates(context.Background(), "tv", "95396", "", 20, "")
	if err != nil || len(listRes.Items) != 1 || listRes.Items[0].ReviewState != "approved" {
		t.Fatalf("ListExistingCandidates = %+v err=%v", listRes, err)
	}
}
