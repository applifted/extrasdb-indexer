package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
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
	Version     int             `json:"version"`
	Description string          `json:"description"`
	ExtraWorks  []ExtraWorkSpec `json:"extra_works,omitempty"`
	Cases       []EvalCase      `json:"cases"`
}

// ExtraEpisodeSpec defines a synthetic/fixture episode for an ExtraWorkSpec.
type ExtraEpisodeSpec struct {
	Season        int    `json:"season"`
	Episode       int    `json:"episode"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title,omitempty"`
	AirDate       string `json:"air_date,omitempty"`
}

// ExtraWorkSpec defines an optional additional catalogue work used for "expanded" catalogue cases.
type ExtraWorkSpec struct {
	Provider              string             `json:"provider,omitempty"`
	Kind                  domain.MediaKind   `json:"kind"`
	TMDBID                string             `json:"tmdb_id"`
	Title                 string             `json:"title"`
	OriginalTitle         string             `json:"original_title,omitempty"`
	DisplayName           string             `json:"display_name,omitempty"`
	ReleaseYear           *int               `json:"release_year,omitempty"`
	OriginalLanguage      string             `json:"original_language,omitempty"`
	OriginCountry         string             `json:"origin_country,omitempty"`
	Aliases               []string           `json:"aliases,omitempty"`
	ExcludeTerms          []string           `json:"exclude_terms,omitempty"`
	RequireDisambiguation *bool              `json:"require_disambiguation,omitempty"`
	ContextKeywords       []string           `json:"context_keywords,omitempty"`
	Seasons               []int              `json:"seasons,omitempty"`
	Episodes              []ExtraEpisodeSpec `json:"episodes,omitempty"`
}

// EvalCase describes a single human-labelled evaluation example.
type EvalCase struct {
	ID                   string   `json:"id"`
	URL                  string   `json:"url"`
	Title                string   `json:"title"`
	Creator              string   `json:"creator"`
	ChannelVerified      bool     `json:"channel_verified,omitempty"`
	Description          string   `json:"description,omitempty"`
	PublishedAt          string   `json:"published_at,omitempty"`
	SourceKind           string   `json:"source_kind,omitempty"`
	SourceRef            string   `json:"source_ref,omitempty"`
	SeedTMDBID           string   `json:"seed_tmdb_id,omitempty"`
	Catalogue            string   `json:"catalogue,omitempty"` // ""|"pilot_10" (default) or "expanded"
	ExpectMatch          bool     `json:"expect_match"`
	ExpectOutcome        string   `json:"expect_outcome,omitempty"` // ""|"single"|"multi"|"ambiguous"|"none"
	TMDBID               string   `json:"tmdb_id,omitempty"`
	ExpectedTMDBIDs      []string `json:"expected_tmdb_ids,omitempty"`
	Scope                string   `json:"scope,omitempty"`
	Season               *int     `json:"season,omitempty"`
	Episode              *int     `json:"episode,omitempty"`
	Category             string   `json:"category,omitempty"`
	Subcategory          string   `json:"subcategory,omitempty"`
	ExpectSpoilerStatus  string   `json:"expect_spoiler_status,omitempty"`
	ExpectSpoilerSeason  *int     `json:"expect_spoiler_season,omitempty"`
	ExpectSpoilerEpisode *int     `json:"expect_spoiler_episode,omitempty"`
	Tags                 []string `json:"tags,omitempty"`
	Note                 string   `json:"note,omitempty"`
}

// Mismatch captures a discrepancy between predicted output and ground-truth expectation.
type Mismatch struct {
	CaseID         string  `json:"case_id"`
	Title          string  `json:"title"`
	Kind           string  `json:"kind"` // false_positive | false_negative | wrong_work | wrong_target | wrong_subcategory | wrong_category | wrong_spoiler | wrong_outcome | wrong_multi
	Expected       string  `json:"expected"`
	Predicted      string  `json:"predicted"`
	Outcome        string  `json:"outcome,omitempty"`
	Confidence     float64 `json:"confidence"`
	Bucket         string  `json:"bucket"`
	NegativeReason string  `json:"negative_reason,omitempty"`
	SpoilerUncert  string  `json:"spoiler_uncertainty,omitempty"`
}

// EvalReport holds exact quantitative precision, recall, outcome-rate, classification, and spoiler accuracy results.
type EvalReport struct {
	DatasetPath                string     `json:"dataset_path"`
	EvaluatedAt                string     `json:"evaluated_at"`
	DurationMS                 int64      `json:"duration_ms"`
	TotalCases                 int        `json:"total_cases"`
	PositiveCases              int        `json:"positive_cases"`
	NegativeCases              int        `json:"negative_cases"`
	MultiCases                 int        `json:"multi_cases"`
	MultiCorrect               int        `json:"multi_correct"`
	MultiMatchAccuracy         float64    `json:"multi_match_accuracy"`
	OutcomeSingleCount         int        `json:"outcome_single_count"`
	OutcomeMultiCount          int        `json:"outcome_multi_count"`
	OutcomeAmbiguousCount      int        `json:"outcome_ambiguous_count"`
	OutcomeNoneCount           int        `json:"outcome_none_count"`
	AmbiguousResultRate        float64    `json:"ambiguous_result_rate"`
	UnmatchedResultRate        float64    `json:"unmatched_result_rate"`
	PredictedMatches           int        `json:"predicted_matches"`
	HighConfPredicted          int        `json:"high_conf_predicted"`
	HighConfMediaCorrect       int        `json:"high_conf_media_correct"`
	HighConfPrecision          float64    `json:"high_conf_media_precision"`
	MediaTruePositives         int        `json:"media_true_positives"`
	MediaFalsePositives        int        `json:"media_false_positives"`
	NegativeFalsePositives     int        `json:"negative_false_positives"`
	FalsePositiveRate          float64    `json:"false_positive_rate"`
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

type evalContext struct {
	engine      *match.Engine
	worksByDBID map[int64]domain.CatalogueItem
	dbIDByTMDB  map[string]int64
	epsByWork   map[int64][]domain.EpisodeRecord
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

	baseWorks, err := LoadBaseCatalogueWorks(ctx, showsPath, metadataPath)
	if err != nil {
		return nil, err
	}
	baseCtx := buildEvalContext(baseWorks)

	var expCtx *evalContext
	if needsExpandedCatalogue(ds) {
		extraSpecs := ds.ExtraWorks
		if len(extraSpecs) == 0 {
			extraSpecs = DefaultExpandedAmbiguousWorks()
		}
		expandedWorks := BuildExpandedCatalogueWorks(baseWorks, extraSpecs)
		ec := buildEvalContext(expandedWorks)
		expCtx = &ec
	}

	started := time.Now()
	rep := &EvalReport{
		DatasetPath: datasetPath,
		EvaluatedAt: time.Now().UTC().Format(time.RFC3339),
		TotalCases:  len(ds.Cases),
	}

	for _, c := range ds.Cases {
		activeCtx := baseCtx
		if strings.EqualFold(strings.TrimSpace(c.Catalogue), "expanded") && expCtx != nil {
			activeCtx = *expCtx
		}

		res := buildResourceFromCase(c, activeCtx.dbIDByTMDB)
		mRes := activeCtx.engine.Match(res)
		cRes := classify.Classify(res, classify.PolicyMapAllCompatible)

		outcome := mRes.Outcome
		if outcome == "" {
			switch {
			case mRes.Matched:
				outcome = domain.MatchOutcomeSingle
			case mRes.Ambiguous:
				outcome = domain.MatchOutcomeAmbiguous
			default:
				outcome = domain.MatchOutcomeNone
			}
		}

		switch outcome {
		case domain.MatchOutcomeSingle:
			rep.OutcomeSingleCount++
		case domain.MatchOutcomeMulti:
			rep.OutcomeMultiCount++
		case domain.MatchOutcomeAmbiguous:
			rep.OutcomeAmbiguousCount++
		default:
			rep.OutcomeNoneCount++
		}

		var predWork domain.CatalogueItem
		var spRes classify.SpoilerResult
		composite := 0.0
		bucket := string(domain.DecisionUnresolved)
		if mRes.Matched {
			predWork = activeCtx.worksByDBID[mRes.CatalogueItemID]
			spRes = classify.AssessSpoilers(res, mRes.PrimaryTarget, mRes.ExtraTargets, activeCtx.epsByWork[mRes.CatalogueItemID], cRes.Subcategory)
			composite = computePipelineComposite(mRes, cRes, spRes, highConfThresh, manualThresh)
			switch {
			case composite >= highConfThresh:
				bucket = string(domain.DecisionHighConfidence)
			case composite >= manualThresh:
				bucket = string(domain.DecisionManualReview)
			}
		}

		if c.ExpectOutcome == string(domain.MatchOutcomeMulti) {
			rep.MultiCases++
		}
		if c.ExpectMatch {
			rep.PositiveCases++
		} else {
			rep.NegativeCases++
		}

		if !c.ExpectMatch {
			evaluateNegativeOrMultiCase(rep, c, activeCtx, mRes, predWork, outcome, composite, bucket, highConfThresh, manualThresh)
			continue
		}

		evaluatePositiveCase(rep, c, mRes, cRes, spRes, predWork, outcome, composite, bucket, highConfThresh, manualThresh)
	}

	rep.DurationMS = time.Since(started).Milliseconds()
	rep.HighConfPrecision = ratio(rep.HighConfMediaCorrect, rep.HighConfPredicted)
	rep.MediaPrecision = ratio(rep.MediaTruePositives, rep.PredictedMatches)
	rep.MediaRecall = ratio(rep.MediaTruePositives, rep.PositiveCases)
	rep.FalsePositiveRate = ratio(rep.NegativeFalsePositives, rep.NegativeCases)
	rep.AmbiguousResultRate = ratio(rep.OutcomeAmbiguousCount, rep.TotalCases)
	rep.UnmatchedResultRate = ratio(rep.OutcomeNoneCount, rep.TotalCases)
	rep.MultiMatchAccuracy = ratio(rep.MultiCorrect, rep.MultiCases)
	rep.ExplicitEpPrecision = ratio(rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	rep.TargetAccuracyWithMulti = ratio(rep.TargetCorrectWithMulti, rep.TargetMatchedTotal)
	rep.SubcategoryAccuracy = ratio(rep.SubcategoryCorrect, rep.SubcategoryTotal)
	rep.ExtrasDBCategoryAccuracy = ratio(rep.ExtrasDBCategoryCorrect, rep.SubcategoryTotal)
	rep.NegativeRejectionRate = ratio(rep.NegativeRejected, rep.NegativeCases)
	rep.SpoilerAccuracy = ratio(rep.SpoilerCorrect, rep.SpoilerChecked)

	return rep, nil
}

// LoadBaseCatalogueWorks loads and bootstraps works from showsPath + metadataPath via an isolated SQLite DB.
func LoadBaseCatalogueWorks(ctx context.Context, showsPath, metadataPath string) ([]match.CatalogueWorkData, error) {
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
	for _, ep := range allEps {
		epsByWork[ep.CatalogueItemID] = append(epsByWork[ep.CatalogueItemID], ep)
	}
	workData := make([]match.CatalogueWorkData, 0, len(items))
	for _, item := range items {
		workData = append(workData, match.CatalogueWorkData{
			Item:     item,
			Episodes: epsByWork[item.ID],
		})
	}
	return workData, nil
}

// BuildExpandedCatalogueWorks merges extraWorks onto baseWorks without duplicating existing TMDB works.
func BuildExpandedCatalogueWorks(baseWorks []match.CatalogueWorkData, extraWorks []ExtraWorkSpec) []match.CatalogueWorkData {
	out := make([]match.CatalogueWorkData, 0, len(baseWorks)+len(extraWorks))
	existing := make(map[string]struct{}, len(baseWorks))
	var maxID int64
	for _, bw := range baseWorks {
		out = append(out, bw)
		key := string(bw.Item.Kind) + ":" + bw.Item.ExternalID
		existing[key] = struct{}{}
		if bw.Item.ID > maxID {
			maxID = bw.Item.ID
		}
	}

	nextID := maxID + 100
	for _, ew := range extraWorks {
		kind := ew.Kind
		if kind == "" {
			kind = domain.MediaKindTV
		}
		key := string(kind) + ":" + ew.TMDBID
		if _, dup := existing[key]; dup {
			continue
		}
		existing[key] = struct{}{}
		nextID++
		id := nextID

		displayName := ew.DisplayName
		if displayName == "" {
			displayName = ew.Title
		}
		origTitle := ew.OriginalTitle
		if origTitle == "" {
			origTitle = ew.Title
		}
		prov := ew.Provider
		if prov == "" {
			prov = "tmdb"
		}
		origLang := ew.OriginalLanguage
		if origLang == "" {
			origLang = "en"
		}
		item := domain.CatalogueItem{
			ID:                            id,
			Provider:                      prov,
			Kind:                          kind,
			ExternalID:                    ew.TMDBID,
			Title:                         ew.Title,
			OriginalTitle:                 origTitle,
			DisplayName:                   displayName,
			ReleaseYear:                   ew.ReleaseYear,
			OriginCountry:                 ew.OriginCountry,
			OriginalLanguage:              origLang,
			Aliases:                       append([]string(nil), ew.Aliases...),
			ExcludeTerms:                  append([]string(nil), ew.ExcludeTerms...),
			RequireDisambiguationOverride: ew.RequireDisambiguation,
			ContextKeywords:               append([]string(nil), ew.ContextKeywords...),
			Enabled:                       true,
			MetadataSource:                "eval_fixture",
		}
		if ew.RequireDisambiguation != nil {
			item.RequireDisambiguation = *ew.RequireDisambiguation
		}

		maxEpBySeason := make(map[int]int)
		for _, ep := range ew.Episodes {
			if ep.Episode > maxEpBySeason[ep.Season] {
				maxEpBySeason[ep.Season] = ep.Episode
			}
		}

		var eps []domain.EpisodeRecord
		for _, s := range ew.Seasons {
			epCount := 10
			if maxEpBySeason[s] > epCount {
				epCount = maxEpBySeason[s]
			}
			eps = append(eps, domain.EpisodeRecord{
				CatalogueItemID: id,
				SeasonNumber:    s,
				IsSeasonRecord:  true,
				EpisodeCount:    epCount,
				IsComplete:      true,
				Ordering:        "aired",
			})
		}
		for _, ep := range ew.Episodes {
			eps = append(eps, domain.EpisodeRecord{
				CatalogueItemID: id,
				SeasonNumber:    ep.Season,
				EpisodeNumber:   ep.Episode,
				Title:           ep.Title,
				OriginalTitle:   ep.OriginalTitle,
				AirDate:         ep.AirDate,
				Ordering:        "aired",
			})
		}
		out = append(out, match.CatalogueWorkData{Item: item, Episodes: eps})
	}
	return out
}

// DefaultExpandedAmbiguousWorks returns the 9 non-pilot ambiguous/common-word shows used alongside
// the 10 pilot works to cover all 12 ambiguous titles (From, You, Dark, Lost, See, Evil, House,
// Friends, The Office, The Bear, Silo, Fallout).
func DefaultExpandedAmbiguousWorks() []ExtraWorkSpec {
	return []ExtraWorkSpec{
		{
			Kind: domain.MediaKindTV, TMDBID: "124364", Title: "FROM", ReleaseYear: domain.IntPtr(2022),
			OriginCountry: "US", ContextKeywords: []string{"mgm+", "epix", "boyd stevens", "town", "talismans"},
			Seasons: []int{1, 2, 3},
			Episodes: []ExtraEpisodeSpec{
				{Season: 1, Episode: 1, Title: "Long Day's Journey Into Night", AirDate: "2022-02-20"},
				{Season: 2, Episode: 10, Title: "Once Upon a Time?", AirDate: "2023-06-25"},
				{Season: 3, Episode: 5, Title: "The Light of Day", AirDate: "2024-10-20"},
				{Season: 3, Episode: 10, Title: "Revelations: Chapter Two", AirDate: "2024-11-24"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "78191", Title: "You", ReleaseYear: domain.IntPtr(2018),
			OriginCountry: "US", ContextKeywords: []string{"joe goldberg", "netflix", "penn badgley"},
			Seasons: []int{1, 2, 3, 4},
			Episodes: []ExtraEpisodeSpec{
				{Season: 4, Episode: 10, Title: "The Death of Jonathan Moore", AirDate: "2023-03-09"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "4607", Title: "Lost", ReleaseYear: domain.IntPtr(2004),
			OriginCountry: "US", ContextKeywords: []string{"oceanic 815", "dharma initiative", "jack shephard", "abc"},
			Seasons: []int{1, 2, 3, 4, 5, 6},
			Episodes: []ExtraEpisodeSpec{
				{Season: 1, Episode: 1, Title: "Pilot", AirDate: "2004-09-22"},
				{Season: 6, Episode: 17, Title: "The End", AirDate: "2010-05-23"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "80752", Title: "See", ReleaseYear: domain.IntPtr(2019),
			OriginCountry: "US", ContextKeywords: []string{"baba voss", "jason momoa", "apple tv"},
			Seasons: []int{1, 2, 3},
			Episodes: []ExtraEpisodeSpec{
				{Season: 1, Episode: 8, Title: "House of Enlightenment", AirDate: "2019-12-06"},
				{Season: 3, Episode: 8, Title: "I See You", AirDate: "2022-10-14"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "86848", Title: "Evil", ReleaseYear: domain.IntPtr(2019),
			OriginCountry: "US", ContextKeywords: []string{"kristen bouchard", "david acosta", "paramount+", "cbs"},
			Seasons: []int{1, 2, 3, 4},
			Episodes: []ExtraEpisodeSpec{
				{Season: 4, Episode: 14, Title: "Fear of the End", AirDate: "2024-08-22"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "1408", Title: "House", DisplayName: "House M.D.", ReleaseYear: domain.IntPtr(2004),
			OriginCountry: "US", Aliases: []string{"House MD", "House M.D."},
			ContextKeywords: []string{"gregory house", "hugh laurie", "princeton plainsboro", "fox"},
			Seasons:         []int{1, 2, 3, 4, 5, 6, 7, 8},
			Episodes: []ExtraEpisodeSpec{
				{Season: 4, Episode: 16, Title: "Wilson's Heart", AirDate: "2008-05-19"},
				{Season: 6, Episode: 1, Title: "Broken", AirDate: "2009-09-21"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "1668", Title: "Friends", ReleaseYear: domain.IntPtr(1994),
			OriginCountry: "US", ContextKeywords: []string{"central perk", "ross geller", "rachel green", "nbc"},
			Seasons: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			Episodes: []ExtraEpisodeSpec{
				{Season: 5, Episode: 14, Title: "The One Where Everybody Finds Out", AirDate: "1999-02-11"},
				{Season: 10, Episode: 17, Title: "The Last One", AirDate: "2004-05-06"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "136315", Title: "The Bear", ReleaseYear: domain.IntPtr(2022),
			OriginCountry: "US", ContextKeywords: []string{"carmy berzatto", "fx", "hulu", "chicago"},
			Seasons: []int{1, 2, 3},
			Episodes: []ExtraEpisodeSpec{
				{Season: 2, Episode: 7, Title: "Forks", AirDate: "2023-06-22"},
				{Season: 3, Episode: 1, Title: "Tomorrow", AirDate: "2024-06-26"},
			},
		},
		{
			Kind: domain.MediaKindTV, TMDBID: "125988", Title: "Silo", ReleaseYear: domain.IntPtr(2023),
			OriginCountry: "US", ContextKeywords: []string{"juliette nichols", "apple tv", "rebecca ferguson"},
			Seasons: []int{1, 2},
			Episodes: []ExtraEpisodeSpec{
				{Season: 1, Episode: 10, Title: "Outside", AirDate: "2023-06-30"},
				{Season: 2, Episode: 10, Title: "Into the Fire", AirDate: "2025-01-17"},
			},
		},
	}
}

func buildEvalContext(works []match.CatalogueWorkData) evalContext {
	worksByDBID := make(map[int64]domain.CatalogueItem, len(works))
	dbIDByTMDB := make(map[string]int64, len(works))
	epsByWork := make(map[int64][]domain.EpisodeRecord, len(works))
	for _, w := range works {
		worksByDBID[w.Item.ID] = w.Item
		dbIDByTMDB[w.Item.ExternalID] = w.Item.ID
		epsByWork[w.Item.ID] = w.Episodes
	}
	return evalContext{
		engine:      match.NewEngine(works),
		worksByDBID: worksByDBID,
		dbIDByTMDB:  dbIDByTMDB,
		epsByWork:   epsByWork,
	}
}

func needsExpandedCatalogue(ds Dataset) bool {
	if len(ds.ExtraWorks) > 0 {
		return true
	}
	for _, c := range ds.Cases {
		if strings.EqualFold(strings.TrimSpace(c.Catalogue), "expanded") {
			return true
		}
	}
	return false
}

func buildResourceFromCase(c EvalCase, dbIDByTMDB map[string]int64) domain.DiscoveredResource {
	srcKind := c.SourceKind
	if srcKind == "" {
		srcKind = "creator_feed"
	}
	srcRef := c.SourceRef
	if srcRef == "" {
		srcRef = c.Creator
	}
	var seedID *int64
	if c.SeedTMDBID != "" {
		if id, ok := dbIDByTMDB[c.SeedTMDBID]; ok {
			seedID = &id
		}
	}
	return domain.DiscoveredResource{
		Provider:            "youtube",
		ProviderItemID:      c.ID,
		CanonicalURL:        c.URL,
		SourceKind:          srcKind,
		SourceRef:           srcRef,
		PermissionBasis:     "independent_link",
		SeedCatalogueItemID: seedID,
		ChannelTitle:        c.Creator,
		ChannelVerified:     c.ChannelVerified,
		Title:               c.Title,
		DescriptionExcerpt:  c.Description,
		Language:            "en",
		PublishedAt:         c.PublishedAt,
	}
}

func computePipelineComposite(
	mRes match.Result,
	cRes classify.ClassResult,
	spRes classify.SpoilerResult,
	highConfThresh, manualThresh float64,
) float64 {
	composite := round4(0.80*mRes.CompositeConfidence + 0.20*cRes.CategoryConfidence)
	coordConf := mRes.CoordinateConfidence
	if coordConf == 0 {
		coordConf = mRes.TargetConfidence
	}
	if mRes.MediaConfidence < 0.90 || coordConf < 0.90 || cRes.CategoryConfidence < 0.70 || spRes.Confidence < 0.70 || spRes.Uncertainty != "" {
		if composite >= highConfThresh {
			composite = highConfThresh - 0.03
		}
	}
	if mRes.MediaConfidence < manualThresh || coordConf < manualThresh {
		if composite >= manualThresh {
			composite = manualThresh - 0.03
		}
	}
	if composite > 1.0 {
		return 1.0
	}
	if composite < 0 {
		return 0
	}
	return composite
}

func evaluateNegativeOrMultiCase(
	rep *EvalReport,
	c EvalCase,
	ctx evalContext,
	mRes match.Result,
	predWork domain.CatalogueItem,
	outcome domain.MatchOutcome,
	composite float64,
	bucket string,
	highConfThresh, manualThresh float64,
) {
	if mRes.Matched && composite >= manualThresh {
		rep.PredictedMatches++
		rep.MediaFalsePositives++
		rep.NegativeFalsePositives++
		if composite >= highConfThresh {
			rep.HighConfPredicted++
		}
		if mRes.PrimaryTarget.Scope == domain.TargetScopeEpisode {
			rep.ExplicitEpPredicted++
		}
		rep.Mismatches = append(rep.Mismatches, Mismatch{
			CaseID:     c.ID,
			Title:      c.Title,
			Kind:       "false_positive",
			Expected:   "reject (" + c.Note + ")",
			Predicted:  fmt.Sprintf("%s (%s) %s", predWork.DisplayName, predWork.ExternalID, formatTarget(mRes.PrimaryTarget)),
			Outcome:    string(outcome),
			Confidence: composite,
			Bucket:     bucket,
		})
		return
	}

	rep.NegativeRejected++

	if c.ExpectOutcome == string(domain.MatchOutcomeMulti) {
		okMulti, missing := checkMultiCandidates(c.ExpectedTMDBIDs, mRes, ctx.worksByDBID)
		if (outcome == domain.MatchOutcomeMulti || outcome == domain.MatchOutcomeAmbiguous) && okMulti {
			rep.MultiCorrect++
			return
		}
		reason := fmt.Sprintf("outcome=%s missing=%v", outcome, missing)
		rep.Mismatches = append(rep.Mismatches, Mismatch{
			CaseID:         c.ID,
			Title:          c.Title,
			Kind:           "wrong_multi",
			Expected:       fmt.Sprintf("multi/ambiguous %v", c.ExpectedTMDBIDs),
			Predicted:      reason,
			Outcome:        string(outcome),
			Confidence:     composite,
			Bucket:         bucket,
			NegativeReason: mRes.NegativeReason,
		})
		return
	}

	if c.ExpectOutcome != "" && string(outcome) != c.ExpectOutcome {
		// Accept ambiguous when none was requested? No, record exact outcome mismatch when explicitly specified.
		rep.Mismatches = append(rep.Mismatches, Mismatch{
			CaseID:         c.ID,
			Title:          c.Title,
			Kind:           "wrong_outcome",
			Expected:       c.ExpectOutcome,
			Predicted:      string(outcome),
			Outcome:        string(outcome),
			Confidence:     composite,
			Bucket:         bucket,
			NegativeReason: mRes.NegativeReason,
		})
	}
}

func evaluatePositiveCase(
	rep *EvalReport,
	c EvalCase,
	mRes match.Result,
	cRes classify.ClassResult,
	spRes classify.SpoilerResult,
	predWork domain.CatalogueItem,
	outcome domain.MatchOutcome,
	composite float64,
	bucket string,
	highConfThresh, manualThresh float64,
) {
	if !mRes.Matched || composite < manualThresh {
		rep.MediaFalseNegatives++
		rep.Mismatches = append(rep.Mismatches, Mismatch{
			CaseID:         c.ID,
			Title:          c.Title,
			Kind:           "false_negative",
			Expected:       fmt.Sprintf("tmdb:%s %s", c.TMDBID, formatExpectedTarget(c)),
			Predicted:      "unmatched",
			Outcome:        string(outcome),
			Confidence:     composite,
			Bucket:         bucket,
			NegativeReason: mRes.NegativeReason,
		})
		return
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
			Outcome:    string(outcome),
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
			Outcome:    string(outcome),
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

	if c.Subcategory != "" {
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
				Outcome:    string(outcome),
				Confidence: composite,
				Bucket:     bucket,
			})
		}
		if c.Category != "" {
			if string(cRes.ExtrasDBCategory) == c.Category {
				rep.ExtrasDBCategoryCorrect++
			} else {
				rep.Mismatches = append(rep.Mismatches, Mismatch{
					CaseID:     c.ID,
					Title:      c.Title,
					Kind:       "wrong_category",
					Expected:   c.Category,
					Predicted:  string(cRes.ExtrasDBCategory),
					Outcome:    string(outcome),
					Confidence: composite,
					Bucket:     bucket,
				})
			}
		}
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
				Outcome:       string(outcome),
				Confidence:    composite,
				Bucket:        bucket,
				SpoilerUncert: spRes.Uncertainty,
			})
		}
	}
}

func checkMultiCandidates(wantTMDBIDs []string, mRes match.Result, worksByDBID map[int64]domain.CatalogueItem) (bool, []string) {
	if len(wantTMDBIDs) == 0 {
		return true, nil
	}
	found := make(map[string]bool)
	for _, cc := range mRes.CompetingCandidates {
		if cc.ExternalID != "" {
			found[cc.ExternalID] = true
		} else if w, ok := worksByDBID[cc.CatalogueItemID]; ok {
			found[w.ExternalID] = true
		}
	}
	if mRes.CatalogueItemID > 0 {
		if w, ok := worksByDBID[mRes.CatalogueItemID]; ok {
			found[w.ExternalID] = true
		}
	}
	for _, sm := range mRes.SecondaryMatches {
		if w, ok := worksByDBID[sm.CatalogueItemID]; ok {
			found[w.ExternalID] = true
		}
	}
	var missing []string
	for _, id := range wantTMDBIDs {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	return len(missing) == 0, missing
}

// FormatTerminal renders a concise readable summary table of evaluation results.
func FormatTerminal(w io.Writer, rep *EvalReport) error {
	_, err := fmt.Fprintf(w,
		"Evaluation (%s, %d cases: %d pos / %d neg [multi=%d], %dms)\n"+
			"  High-Confidence Media Precision : %.2f%% (%d/%d) [target >= 98%%]\n"+
			"  Overall Media Precision / Recall: %.2f%% (%d/%d) / %.2f%% (%d/%d)\n"+
			"  Explicit Episode Precision      : %.2f%% (%d/%d) [target >= 95%%]\n"+
			"  False-Positive Rate (FPR)       : %.2f%% (%d/%d neg)\n"+
			"  Outcome Rates (single/multi/amb/none): %d / %d / %d (%.2f%%) / %d (%.2f%%)\n"+
			"  Multi-Show Comparison Accuracy  : %.2f%% (%d/%d)\n"+
			"  Target Accuracy (incl multi)    : %.2f%% (%d/%d; strict primary %d/%d)\n"+
			"  Subcategory / v1 Cat Accuracy   : %.2f%% (%d/%d) / %.2f%% (%d/%d)\n"+
			"  Negative Rejection Rate         : %.2f%% (%d/%d)\n"+
			"  Spoiler Expectation Accuracy    : %.2f%% (%d/%d)\n"+
			"  Total Mismatches                : %d\n",
		rep.DatasetPath, rep.TotalCases, rep.PositiveCases, rep.NegativeCases, rep.MultiCases, rep.DurationMS,
		rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted,
		rep.MediaPrecision*100, rep.MediaTruePositives, rep.PredictedMatches,
		rep.MediaRecall*100, rep.MediaTruePositives, rep.PositiveCases,
		rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted,
		rep.FalsePositiveRate*100, rep.NegativeFalsePositives, rep.NegativeCases,
		rep.OutcomeSingleCount, rep.OutcomeMultiCount,
		rep.OutcomeAmbiguousCount, rep.AmbiguousResultRate*100,
		rep.OutcomeNoneCount, rep.UnmatchedResultRate*100,
		rep.MultiMatchAccuracy*100, rep.MultiCorrect, rep.MultiCases,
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
	fmt.Fprintf(&b, "- Dataset: `%s` (%d cases: %d positive, %d negative, %d multi-show)\n", rep.DatasetPath, rep.TotalCases, rep.PositiveCases, rep.NegativeCases, rep.MultiCases)
	fmt.Fprintf(&b, "- Evaluated at: %s (%d ms)\n\n", rep.EvaluatedAt, rep.DurationMS)
	b.WriteString("| Metric | Measured | Target |\n| --- | ---: | ---: |\n")
	fmt.Fprintf(&b, "| High-confidence media precision | %.2f%% (%d/%d) | >= 98%% |\n", rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted)
	fmt.Fprintf(&b, "| Overall media precision | %.2f%% (%d/%d) | — |\n", rep.MediaPrecision*100, rep.MediaTruePositives, rep.PredictedMatches)
	fmt.Fprintf(&b, "| Media recall | %.2f%% (%d/%d) | — |\n", rep.MediaRecall*100, rep.MediaTruePositives, rep.PositiveCases)
	fmt.Fprintf(&b, "| Explicit episode precision | %.2f%% (%d/%d) | >= 95%% |\n", rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	fmt.Fprintf(&b, "| False-positive rate (FPR) | %.2f%% (%d/%d) | — |\n", rep.FalsePositiveRate*100, rep.NegativeFalsePositives, rep.NegativeCases)
	fmt.Fprintf(&b, "| Ambiguous outcome rate | %.2f%% (%d/%d) | — |\n", rep.AmbiguousResultRate*100, rep.OutcomeAmbiguousCount, rep.TotalCases)
	fmt.Fprintf(&b, "| Unmatched (`none`) outcome rate | %.2f%% (%d/%d) | — |\n", rep.UnmatchedResultRate*100, rep.OutcomeNoneCount, rep.TotalCases)
	fmt.Fprintf(&b, "| Multi-show comparison accuracy | %.2f%% (%d/%d) | — |\n", rep.MultiMatchAccuracy*100, rep.MultiCorrect, rep.MultiCases)
	fmt.Fprintf(&b, "| Target accuracy (incl multi-season) | %.2f%% (%d/%d) | — |\n", rep.TargetAccuracyWithMulti*100, rep.TargetCorrectWithMulti, rep.TargetMatchedTotal)
	fmt.Fprintf(&b, "| Subcategory accuracy | %.2f%% (%d/%d) | — |\n", rep.SubcategoryAccuracy*100, rep.SubcategoryCorrect, rep.SubcategoryTotal)
	fmt.Fprintf(&b, "| v1 ExtrasDB category accuracy | %.2f%% (%d/%d) | — |\n", rep.ExtrasDBCategoryAccuracy*100, rep.ExtrasDBCategoryCorrect, rep.SubcategoryTotal)
	fmt.Fprintf(&b, "| Negative rejection rate | %.2f%% (%d/%d) | — |\n", rep.NegativeRejectionRate*100, rep.NegativeRejected, rep.NegativeCases)
	fmt.Fprintf(&b, "| Explicit spoiler check accuracy | %.2f%% (%d/%d) | — |\n\n", rep.SpoilerAccuracy*100, rep.SpoilerCorrect, rep.SpoilerChecked)

	if len(rep.Mismatches) > 0 {
		b.WriteString("## Mismatches\n\n")
		b.WriteString("| Case | Kind | Expected | Predicted | Outcome | Confidence |\n| --- | --- | --- | --- | --- | ---: |\n")
		for _, m := range rep.Mismatches {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %.3f |\n", m.CaseID, m.Kind, m.Expected, m.Predicted, m.Outcome, m.Confidence)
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

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
