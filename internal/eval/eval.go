package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/catalogue"
	"github.com/applifted/extrasdb-indexer/internal/classify"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/match"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// Dataset represents the ground-truth evaluation JSON format.
type Dataset struct {
	Version     int        `json:"version"`
	Description string     `json:"description"`
	Cases       []EvalCase `json:"cases"`
}

// EvalCase describes a single human-labelled evaluation example.
type EvalCase struct {
	ID                   string `json:"id"`
	URL                  string `json:"url"`
	Title                string `json:"title"`
	Creator              string `json:"creator"`
	Description          string `json:"description,omitempty"`
	PublishedAt          string `json:"published_at,omitempty"`
	ExpectMatch          bool   `json:"expect_match"`
	TMDBID               string `json:"tmdb_id,omitempty"`
	Scope                string `json:"scope,omitempty"`
	Season               *int   `json:"season,omitempty"`
	Episode              *int   `json:"episode,omitempty"`
	Category             string `json:"category,omitempty"`
	Subcategory          string `json:"subcategory,omitempty"`
	ExpectSpoilerStatus  string `json:"expect_spoiler_status,omitempty"`
	ExpectSpoilerSeason  *int   `json:"expect_spoiler_season,omitempty"`
	ExpectSpoilerEpisode *int   `json:"expect_spoiler_episode,omitempty"`
	Note                 string `json:"note,omitempty"`
}

// Mismatch captures a discrepancy between predicted output and ground-truth expectation.
type Mismatch struct {
	CaseID         string  `json:"case_id"`
	Title          string  `json:"title"`
	Kind           string  `json:"kind"` // false_positive | false_negative | wrong_work | wrong_target | wrong_subcategory | wrong_category | wrong_spoiler
	Expected       string  `json:"expected"`
	Predicted      string  `json:"predicted"`
	Confidence     float64 `json:"confidence"`
	Bucket         string  `json:"bucket"`
	NegativeReason string  `json:"negative_reason,omitempty"`
	SpoilerUncert  string  `json:"spoiler_uncertainty,omitempty"`
}

// EvalReport holds exact quantitative precision, recall, classification, and spoiler accuracy results.
type EvalReport struct {
	DatasetPath                string     `json:"dataset_path"`
	EvaluatedAt                string     `json:"evaluated_at"`
	DurationMS                 int64      `json:"duration_ms"`
	TotalCases                 int        `json:"total_cases"`
	PositiveCases              int        `json:"positive_cases"`
	NegativeCases              int        `json:"negative_cases"`
	PredictedMatches           int        `json:"predicted_matches"`
	HighConfPredicted          int        `json:"high_conf_predicted"`
	HighConfMediaCorrect       int        `json:"high_conf_media_correct"`
	HighConfPrecision          float64    `json:"high_conf_media_precision"`
	MediaTruePositives         int        `json:"media_true_positives"`
	MediaFalsePositives        int        `json:"media_false_positives"`
	MediaFalseNegatives        int        `json:"media_false_negatives"`
	MediaPrecision             float64    `json:"media_precision"`
	MediaRecall                float64    `json:"media_recall"`
	ExplicitEpPredicted        int        `json:"explicit_episode_predicted"`
	ExplicitEpCorrect          int        `json:"explicit_episode_correct"`
	ExplicitEpPrecision        float64    `json:"explicit_episode_precision"`
	TargetMatchedTotal         int        `json:"target_matched_total"`
	TargetCorrectStrictPrimary int        `json:"target_correct_strict_primary"`
	TargetCorrectWithMulti     int        `json:"target_correct_with_multi"`
	TargetAccuracyWithMulti    float64    `json:"target_accuracy_with_multi"`
	SubcategoryTotal           int        `json:"subcategory_total"`
	SubcategoryCorrect         int        `json:"subcategory_correct"`
	SubcategoryAccuracy        float64    `json:"subcategory_accuracy"`
	ExtrasDBCategoryCorrect    int        `json:"extrasdb_category_correct"`
	ExtrasDBCategoryAccuracy   float64    `json:"extrasdb_category_accuracy"`
	NegativeRejected           int        `json:"negative_rejected"`
	NegativeRejectionRate      float64    `json:"negative_rejection_rate"`
	SpoilerChecked             int        `json:"spoiler_checked"`
	SpoilerCorrect             int        `json:"spoiler_correct"`
	SpoilerAccuracy            float64    `json:"spoiler_accuracy"`
	Mismatches                 []Mismatch `json:"mismatches,omitempty"`
}

// RunDataset evaluates the deterministic match, classify, and spoiler engine on `datasetPath`.
func RunDataset(ctx context.Context, showsPath, metadataPath, datasetPath string, highConfThresh, manualThresh float64) (*EvalReport, error) {
	if highConfThresh <= 0 {
		highConfThresh = 0.95
	}
	if manualThresh <= 0 {
		manualThresh = 0.75
	}

	raw, err := os.ReadFile(datasetPath)
	if err != nil {
		return nil, err
	}
	var ds Dataset
	if err := json.Unmarshal(raw, &ds); err != nil {
		return nil, fmt.Errorf("parse evaluation dataset: %w", err)
	}

	tmpDB := filepath.Join(os.TempDir(), fmt.Sprintf("extrasdb-eval-%d.db", time.Now().UnixNano()))
	defer func() {
		_ = os.Remove(tmpDB)
		_ = os.Remove(tmpDB + "-wal")
		_ = os.Remove(tmpDB + "-shm")
	}()

	st, err := store.Open(ctx, tmpDB, 5000)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()

	sf, err := catalogue.LoadShowsFile(showsPath)
	if err != nil {
		return nil, err
	}
	if _, err := catalogue.ImportShows(ctx, st, sf, len(sf.Shows)); err != nil {
		return nil, err
	}
	resolver, err := catalogue.LoadFixtureMetadataResolver(metadataPath)
	if err != nil {
		return nil, err
	}
	if _, _, err := catalogue.Bootstrap(ctx, st, resolver, len(sf.Shows), 7*24*time.Hour); err != nil {
		return nil, err
	}

	items, err := st.ListCatalogueItems(ctx, true, 0)
	if err != nil {
		return nil, err
	}
	allEps, err := st.ListEpisodesForWork(ctx, 0)
	if err != nil {
		return nil, err
	}
	epsByWork := make(map[int64][]domain.EpisodeRecord, len(items))
	worksByDBID := make(map[int64]domain.CatalogueItem, len(items))
	workData := make([]match.CatalogueWorkData, 0, len(items))
	for _, item := range items {
		worksByDBID[item.ID] = item
	}
	for _, ep := range allEps {
		epsByWork[ep.CatalogueItemID] = append(epsByWork[ep.CatalogueItemID], ep)
	}
	for _, item := range items {
		workData = append(workData, match.CatalogueWorkData{
			Item:     item,
			Episodes: epsByWork[item.ID],
		})
	}

	engine := match.NewEngine(workData)
	started := time.Now()

	rep := &EvalReport{
		DatasetPath: datasetPath,
		EvaluatedAt: time.Now().UTC().Format(time.RFC3339),
		TotalCases:  len(ds.Cases),
	}

	for _, c := range ds.Cases {
		if c.ExpectMatch {
			rep.PositiveCases++
		} else {
			rep.NegativeCases++
		}

		res := domain.DiscoveredResource{
			Provider:           "youtube",
			ProviderItemID:     c.ID,
			CanonicalURL:       c.URL,
			SourceKind:         "creator_feed",
			SourceRef:          c.Creator,
			PermissionBasis:    "independent_link",
			ChannelTitle:       c.Creator,
			Title:              c.Title,
			DescriptionExcerpt: c.Description,
			Language:           "en",
			PublishedAt:        c.PublishedAt,
		}

		mRes := engine.Match(res)
		cRes := classify.Classify(res, "map_all_compatible")

		var predWork domain.CatalogueItem
		var spRes classify.SpoilerResult
		composite := 0.0
		bucket := string(domain.DecisionUnresolved)
		if mRes.Matched {
			predWork = worksByDBID[mRes.CatalogueItemID]
			spRes = classify.AssessSpoilers(res, mRes.PrimaryTarget, mRes.ExtraTargets, epsByWork[mRes.CatalogueItemID], cRes.Subcategory)
			composite = 0.80*mRes.CompositeConfidence + 0.20*cRes.CategoryConfidence
			if spRes.Uncertainty != "" && composite >= highConfThresh {
				composite = highConfThresh - 0.03
			}
			switch {
			case composite >= highConfThresh:
				bucket = string(domain.DecisionHighConfidence)
			case composite >= manualThresh:
				bucket = string(domain.DecisionManualReview)
			}
		}

		// Negative rejection vs false positive checks:
		if !c.ExpectMatch {
			if !mRes.Matched || composite < manualThresh {
				rep.NegativeRejected++
			} else {
				rep.PredictedMatches++
				rep.MediaFalsePositives++
				if composite >= highConfThresh {
					rep.HighConfPredicted++
				}
				rep.Mismatches = append(rep.Mismatches, Mismatch{
					CaseID:     c.ID,
					Title:      c.Title,
					Kind:       "false_positive",
					Expected:   "reject (" + c.Note + ")",
					Predicted:  fmt.Sprintf("%s (%s) %s", predWork.DisplayName, predWork.ExternalID, formatTarget(mRes.PrimaryTarget)),
					Confidence: composite,
					Bucket:     bucket,
				})
			}
			continue
		}

		// Positive case accounting:
		if !mRes.Matched || composite < manualThresh {
			rep.MediaFalseNegatives++
			rep.Mismatches = append(rep.Mismatches, Mismatch{
				CaseID:         c.ID,
				Title:          c.Title,
				Kind:           "false_negative",
				Expected:       fmt.Sprintf("tmdb:%s %s", c.TMDBID, formatExpectedTarget(c)),
				Predicted:      "unmatched",
				Confidence:     composite,
				Bucket:         bucket,
				NegativeReason: mRes.NegativeReason,
			})
			continue
		}

		rep.PredictedMatches++
		workCorrect := predWork.ExternalID == c.TMDBID
		if workCorrect {
			rep.MediaTruePositives++
		} else {
			rep.MediaFalsePositives++
			rep.Mismatches = append(rep.Mismatches, Mismatch{
				CaseID:     c.ID,
				Title:      c.Title,
				Kind:       "wrong_work",
				Expected:   "tmdb:" + c.TMDBID,
				Predicted:  "tmdb:" + predWork.ExternalID + " (" + predWork.DisplayName + ")",
				Confidence: composite,
				Bucket:     bucket,
			})
		}

		if composite >= highConfThresh {
			rep.HighConfPredicted++
			if workCorrect {
				rep.HighConfMediaCorrect++
			}
		}

		// Target evaluation (only on true work match)
		strictOK := workCorrect && targetEquals(mRes.PrimaryTarget, c.Scope, c.Season, c.Episode)
		multiOK := strictOK
		if workCorrect && !multiOK {
			for _, ex := range mRes.ExtraTargets {
				if targetEquals(ex, c.Scope, c.Season, c.Episode) {
					multiOK = true
					break
				}
			}
		}
		rep.TargetMatchedTotal++
		if strictOK {
			rep.TargetCorrectStrictPrimary++
		}
		if multiOK {
			rep.TargetCorrectWithMulti++
		} else if workCorrect {
			rep.Mismatches = append(rep.Mismatches, Mismatch{
				CaseID:     c.ID,
				Title:      c.Title,
				Kind:       "wrong_target",
				Expected:   formatExpectedTarget(c),
				Predicted:  formatTarget(mRes.PrimaryTarget),
				Confidence: composite,
				Bucket:     bucket,
			})
		}

		if mRes.PrimaryTarget.Scope == domain.TargetScopeEpisode {
			rep.ExplicitEpPredicted++
			if strictOK {
				rep.ExplicitEpCorrect++
			}
		}

		// Category & Subcategory evaluation on positives
		rep.SubcategoryTotal++
		if string(cRes.Subcategory) == c.Subcategory {
			rep.SubcategoryCorrect++
		} else {
			rep.Mismatches = append(rep.Mismatches, Mismatch{
				CaseID:     c.ID,
				Title:      c.Title,
				Kind:       "wrong_subcategory",
				Expected:   c.Subcategory,
				Predicted:  string(cRes.Subcategory),
				Confidence: composite,
				Bucket:     bucket,
			})
		}
		if string(cRes.ExtrasDBCategory) == c.Category {
			rep.ExtrasDBCategoryCorrect++
		} else {
			rep.Mismatches = append(rep.Mismatches, Mismatch{
				CaseID:     c.ID,
				Title:      c.Title,
				Kind:       "wrong_category",
				Expected:   c.Category,
				Predicted:  string(cRes.ExtrasDBCategory),
				Confidence: composite,
				Bucket:     bucket,
			})
		}

		if c.ExpectSpoilerStatus != "" {
			rep.SpoilerChecked++
			spOK := string(spRes.Spoilers.Status) == c.ExpectSpoilerStatus &&
				intPtrEq(spRes.Spoilers.Season, c.ExpectSpoilerSeason) &&
				intPtrEq(spRes.Spoilers.Episode, c.ExpectSpoilerEpisode)
			if spOK {
				rep.SpoilerCorrect++
			} else {
				rep.Mismatches = append(rep.Mismatches, Mismatch{
					CaseID:        c.ID,
					Title:         c.Title,
					Kind:          "wrong_spoiler",
					Expected:      fmt.Sprintf("%s s=%v e=%v", c.ExpectSpoilerStatus, intStr(c.ExpectSpoilerSeason), intStr(c.ExpectSpoilerEpisode)),
					Predicted:     fmt.Sprintf("%s s=%v e=%v", spRes.Spoilers.Status, intStr(spRes.Spoilers.Season), intStr(spRes.Spoilers.Episode)),
					Confidence:    composite,
					Bucket:        bucket,
					SpoilerUncert: spRes.Uncertainty,
				})
			}
		}
	}

	rep.DurationMS = time.Since(started).Milliseconds()
	rep.HighConfPrecision = ratio(rep.HighConfMediaCorrect, rep.HighConfPredicted)
	rep.MediaPrecision = ratio(rep.MediaTruePositives, rep.PredictedMatches)
	rep.MediaRecall = ratio(rep.MediaTruePositives, rep.PositiveCases)
	rep.ExplicitEpPrecision = ratio(rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	rep.TargetAccuracyWithMulti = ratio(rep.TargetCorrectWithMulti, rep.TargetMatchedTotal)
	rep.SubcategoryAccuracy = ratio(rep.SubcategoryCorrect, rep.SubcategoryTotal)
	rep.ExtrasDBCategoryAccuracy = ratio(rep.ExtrasDBCategoryCorrect, rep.SubcategoryTotal)
	rep.NegativeRejectionRate = ratio(rep.NegativeRejected, rep.NegativeCases)
	rep.SpoilerAccuracy = ratio(rep.SpoilerCorrect, rep.SpoilerChecked)

	return rep, nil
}

// FormatTerminal renders a concise readable summary table of evaluation results.
func FormatTerminal(w io.Writer, rep *EvalReport) error {
	_, err := fmt.Fprintf(w,
		"Evaluation (%s, %d cases: %d pos / %d neg, %dms)\n"+
			"  High-Confidence Media Precision : %.2f%% (%d/%d) [target >= 98%%]\n"+
			"  Overall Media Precision / Recall: %.2f%% (%d/%d) / %.2f%% (%d/%d)\n"+
			"  Explicit Episode Precision      : %.2f%% (%d/%d) [target >= 95%%]\n"+
			"  Target Accuracy (incl multi)    : %.2f%% (%d/%d; strict primary %d/%d)\n"+
			"  Subcategory / v1 Cat Accuracy   : %.2f%% (%d/%d) / %.2f%% (%d/%d)\n"+
			"  Negative Rejection Rate         : %.2f%% (%d/%d)\n"+
			"  Spoiler Expectation Accuracy    : %.2f%% (%d/%d)\n"+
			"  Total Mismatches                : %d\n",
		rep.DatasetPath, rep.TotalCases, rep.PositiveCases, rep.NegativeCases, rep.DurationMS,
		rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted,
		rep.MediaPrecision*100, rep.MediaTruePositives, rep.PredictedMatches,
		rep.MediaRecall*100, rep.MediaTruePositives, rep.PositiveCases,
		rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted,
		rep.TargetAccuracyWithMulti*100, rep.TargetCorrectWithMulti, rep.TargetMatchedTotal, rep.TargetCorrectStrictPrimary, rep.TargetMatchedTotal,
		rep.SubcategoryAccuracy*100, rep.SubcategoryCorrect, rep.SubcategoryTotal,
		rep.ExtrasDBCategoryAccuracy*100, rep.ExtrasDBCategoryCorrect, rep.SubcategoryTotal,
		rep.NegativeRejectionRate*100, rep.NegativeRejected, rep.NegativeCases,
		rep.SpoilerAccuracy*100, rep.SpoilerCorrect, rep.SpoilerChecked,
		len(rep.Mismatches),
	)
	return err
}

// WriteMarkdown saves a Markdown evaluation report containing exact measured metrics and mismatches.
func WriteMarkdown(path string, rep *EvalReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Evaluation Results\n\n")
	fmt.Fprintf(&b, "- Dataset: `%s` (%d cases: %d positive, %d negative)\n", rep.DatasetPath, rep.TotalCases, rep.PositiveCases, rep.NegativeCases)
	fmt.Fprintf(&b, "- Evaluated at: %s (%d ms)\n\n", rep.EvaluatedAt, rep.DurationMS)
	b.WriteString("| Metric | Measured | Target |\n| --- | ---: | ---: |\n")
	fmt.Fprintf(&b, "| High-confidence media precision | %.2f%% (%d/%d) | >= 98%% |\n", rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted)
	fmt.Fprintf(&b, "| Overall media precision | %.2f%% (%d/%d) | — |\n", rep.MediaPrecision*100, rep.MediaTruePositives, rep.PredictedMatches)
	fmt.Fprintf(&b, "| Media recall | %.2f%% (%d/%d) | — |\n", rep.MediaRecall*100, rep.MediaTruePositives, rep.PositiveCases)
	fmt.Fprintf(&b, "| Explicit episode precision | %.2f%% (%d/%d) | >= 95%% |\n", rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	fmt.Fprintf(&b, "| Target accuracy (incl multi-season) | %.2f%% (%d/%d) | — |\n", rep.TargetAccuracyWithMulti*100, rep.TargetCorrectWithMulti, rep.TargetMatchedTotal)
	fmt.Fprintf(&b, "| Subcategory accuracy | %.2f%% (%d/%d) | — |\n", rep.SubcategoryAccuracy*100, rep.SubcategoryCorrect, rep.SubcategoryTotal)
	fmt.Fprintf(&b, "| v1 ExtrasDB category accuracy | %.2f%% (%d/%d) | — |\n", rep.ExtrasDBCategoryAccuracy*100, rep.ExtrasDBCategoryCorrect, rep.SubcategoryTotal)
	fmt.Fprintf(&b, "| Negative rejection rate | %.2f%% (%d/%d) | — |\n", rep.NegativeRejectionRate*100, rep.NegativeRejected, rep.NegativeCases)
	fmt.Fprintf(&b, "| Explicit spoiler check accuracy | %.2f%% (%d/%d) | — |\n\n", rep.SpoilerAccuracy*100, rep.SpoilerCorrect, rep.SpoilerChecked)

	if len(rep.Mismatches) > 0 {
		b.WriteString("## Mismatches\n\n")
		b.WriteString("| Case | Kind | Expected | Predicted | Confidence |\n| --- | --- | --- | --- | ---: |\n")
		for _, m := range rep.Mismatches {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %.3f |\n", m.CaseID, m.Kind, m.Expected, m.Predicted, m.Confidence)
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o640)
}

func targetEquals(t domain.TargetSpec, scope string, season, episode *int) bool {
	if string(t.Scope) != scope {
		return false
	}
	switch scope {
	case "season":
		return intPtrEq(t.Season, season)
	case "episode":
		return intPtrEq(t.Season, season) && intPtrEq(t.Episode, episode)
	default:
		return true
	}
}

func intPtrEq(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func intStr(p *int) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprintf("%d", *p)
}

func formatTarget(t domain.TargetSpec) string {
	return fmt.Sprintf("%s(s=%s,e=%s)", t.Scope, intStr(t.Season), intStr(t.Episode))
}

func formatExpectedTarget(c EvalCase) string {
	return fmt.Sprintf("%s(s=%s,e=%s)", c.Scope, intStr(c.Season), intStr(c.Episode))
}

func ratio(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}
