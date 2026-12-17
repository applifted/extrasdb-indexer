package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/catalogue"
	"github.com/applifted/extrasdb-indexer/internal/classify"
	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/extrasdb"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/match"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// Service coordinates discovery, matching, classification, ExtrasDB sync, and submission.
type Service struct {
	Cfg     config.Config
	Store   *store.Store
	Logger  *slog.Logger
	Client  *extrasdb.Client
	AI      classify.AIClassifier
	MatchAI match.AIDisambiguator
}

// NewService constructs a Service, initializing an ExtrasDB HTTP client if BaseURL is valid.
func NewService(cfg config.Config, st *store.Store, logger *slog.Logger) (*Service, error) {
	if logger == nil {
		logger = logging.New(cfg.Logging.Level, cfg.Logging.Format, os.Stderr)
	}
	token := cfg.ResolveProducerToken(os.LookupEnv)
	var cli *extrasdb.Client
	if strings.TrimSpace(cfg.ExtrasDB.BaseURL) != "" {
		c, err := extrasdb.NewClient(struct {
			BaseURL    string
			Token      string
			HTTPClient *httpClientAlias
			RPS        float64
			Burst      int
			MaxRetries int
			Timeout    time.Duration
		}{
			BaseURL:    cfg.ExtrasDB.BaseURL,
			Token:      token,
			RPS:        cfg.ExtrasDB.RequestsPerSecond,
			Burst:      cfg.ExtrasDB.Burst,
			MaxRetries: cfg.ExtrasDB.MaxRetries,
			Timeout:    time.Duration(cfg.ExtrasDB.RequestTimeoutSeconds) * time.Second,
		})
		if err != nil {
			return nil, err
		}
		cli = c
	}

	var aiKey string
	if cfg.AI.Enabled {
		envName := strings.TrimSpace(cfg.AI.APIKeyEnv)
		if envName == "" {
			switch strings.ToLower(strings.TrimSpace(cfg.AI.Provider)) {
			case "gemini":
				envName = "GEMINI_API_KEY"
			case "openrouter":
				envName = "OPENROUTER_API_KEY"
			}
		}
		if envName != "" {
			aiKey = strings.TrimSpace(os.Getenv(envName))
		}
	}
	var ai classify.AIClassifier = classify.NoopClassifier{}
	if cfg.AI.Enabled {
		ai = classify.NewClassifierWithBudget(cfg.AI.Provider, cfg.AI.Model, aiKey, classify.AIBudgetConfig{
			MaxCallsPerRun:          cfg.AI.MaxCallsPerRun,
			MaxTokensPerRun:         cfg.AI.MaxTokensPerRun,
			MaxDailyBudgetUSD:       cfg.AI.MaxDailyBudgetUSD,
			EstimatedCostPerCallUSD: cfg.AI.EstimatedCostPerCallUSD,
			Store:                   st,
		})
	}
	matchAI := match.NewDisambiguator(match.DisambiguatorOptions{
		Enabled:  cfg.AI.Enabled,
		Provider: cfg.AI.Provider,
		Model:    cfg.AI.Model,
		APIKey:   aiKey,
		Budget: match.AIBudgetConfig{
			MaxCallsPerRun:          cfg.AI.MaxCallsPerRun,
			MaxTokensPerRun:         cfg.AI.MaxTokensPerRun,
			MaxDailyBudgetUSD:       cfg.AI.MaxDailyBudgetUSD,
			EstimatedCostPerCallUSD: cfg.AI.EstimatedCostPerCallUSD,
			Store:                   st,
		},
	})

	return &Service{
		Cfg:     cfg,
		Store:   st,
		Logger:  logger,
		Client:  cli,
		AI:      ai,
		MatchAI: matchAI,
	}, nil
}

// DoctorReport holds diagnostic checks safe for terminal or JSON output (never includes secrets).
type DoctorReport struct {
	Status             string `json:"status"`
	DBPath             string `json:"db_path"`
	DBWorks            int    `json:"db_works"`
	DBResources        int    `json:"db_resources"`
	ShowsFile          string `json:"shows_file"`
	ShowsFileReadable  bool   `json:"shows_file_readable"`
	ExtrasDBURL        string `json:"extrasdb_url"`
	ExtrasDBReachable  bool   `json:"extrasdb_reachable"`
	ProducerTokenState string `json:"producer_token"`
	TMDBKeyState       string `json:"tmdb_api_key"`
	YouTubeKeyState    string `json:"youtube_api_key"`
	TMDBLiveEnabled    bool   `json:"tmdb_live_enabled"`
	YouTubeLiveEnabled bool   `json:"youtube_live_enabled"`
}

// Doctor verifies SQLite health, config files, env presence (redacted), and ExtrasDB connectivity.
func (s *Service) Doctor(ctx context.Context) (DoctorReport, error) {
	sum, err := s.Store.GetStatusSummary(ctx)
	if err != nil {
		return DoctorReport{}, err
	}
	_, showsErr := catalogue.LoadShowsFile(s.Cfg.Catalogue.ShowsFile)

	reachable := false
	if s.Client != nil {
		if err := s.Client.HealthCheck(ctx); err == nil {
			reachable = true
		}
	}

	tokenState := "unset"
	if s.Cfg.ResolveProducerToken(os.LookupEnv) != "" {
		tokenState = "configured"
	}
	tmdbState := "unset"
	if s.Cfg.ResolveTMDBKey(os.LookupEnv) != "" {
		tmdbState = "configured"
	}
	ytState := "unset"
	if s.Cfg.ResolveYouTubeKey(os.LookupEnv) != "" {
		ytState = "configured"
	}

	status := "ok"
	if showsErr != nil {
		status = "warn"
	}
	return DoctorReport{
		Status:             status,
		DBPath:             s.Cfg.Database.Path,
		DBWorks:            sum.CatalogueWorks,
		DBResources:        sum.DiscoveredResources,
		ShowsFile:          s.Cfg.Catalogue.ShowsFile,
		ShowsFileReadable:  showsErr == nil,
		ExtrasDBURL:        logging.SanitizeURL(s.Cfg.ExtrasDB.BaseURL),
		ExtrasDBReachable:  reachable,
		ProducerTokenState: tokenState,
		TMDBKeyState:       tmdbState,
		YouTubeKeyState:    ytState,
		TMDBLiveEnabled:    s.Cfg.Providers.TMDB.Enabled,
		YouTubeLiveEnabled: s.Cfg.Providers.YouTube.LiveEnabled,
	}, nil
}

// MatchStats captures execution metrics from one streaming match+classify pass.
type MatchStats struct {
	Processed          int   `json:"processed"`
	Matched            int   `json:"matched"`
	MultiMatched       int   `json:"multi_matched,omitempty"`
	AmbiguousUnmatched int   `json:"ambiguous_unmatched,omitempty"`
	Unmatched          int   `json:"unmatched"`
	LockedSkipped      int   `json:"locked_skipped"`
	HighConfidence     int   `json:"high_confidence"`
	ManualReview       int   `json:"manual_review"`
	Unresolved         int   `json:"unresolved"`
	DeferredV1         int   `json:"deferred_v1"`
	AIInvoked          int   `json:"ai_invoked,omitempty"`
	Interrupted        bool  `json:"interrupted"`
	DurationMS         int64 `json:"duration_ms"`
}

// BuildMatchEngine loads enabled catalogue items + episodes cleanly in two queries.
func (s *Service) BuildMatchEngine(ctx context.Context) (*match.Engine, map[int64][]domain.EpisodeRecord, error) {
	items, err := s.Store.ListCatalogueItems(ctx, true, 0)
	if err != nil {
		return nil, nil, err
	}
	allEps, err := s.Store.ListEpisodesForWork(ctx, 0)
	if err != nil {
		return nil, nil, err
	}
	epsByWork := make(map[int64][]domain.EpisodeRecord, len(items))
	for _, ep := range allEps {
		epsByWork[ep.CatalogueItemID] = append(epsByWork[ep.CatalogueItemID], ep)
	}

	works := make([]match.CatalogueWorkData, 0, len(items))
	for _, it := range items {
		works = append(works, match.CatalogueWorkData{
			Item:     it,
			Episodes: epsByWork[it.ID],
		})
	}
	return match.NewEngine(works), epsByWork, nil
}

// RunMatchAndClassify streams discovered resources in bounded cursor pages, executes Matching v2
// + independent classification + spoiler assessment, and persists results without overwriting locked human overrides.
func (s *Service) RunMatchAndClassify(ctx context.Context, reprocess bool) (MatchStats, error) {
	start := time.Now()
	var stats MatchStats

	jobID, err := s.Store.StartJob(ctx, "match_classify")
	if err != nil {
		return stats, err
	}
	jobStatus := "completed"
	var lastID int64
	defer func() {
		stats.DurationMS = time.Since(start).Milliseconds()
		_ = s.Store.FinishJob(context.Background(), jobID, jobStatus, lastID, stats.Processed, stats.Matched, 0, 0,
			fmt.Sprintf(`{"unmatched":%d,"locked_skipped":%d,"multi":%d,"ambiguous":%d}`,
				stats.Unmatched, stats.LockedSkipped, stats.MultiMatched, stats.AmbiguousUnmatched))
	}()

	engine, epsByWork, err := s.BuildMatchEngine(ctx)
	if err != nil {
		jobStatus = "failed"
		return stats, err
	}

	batchSize := s.Cfg.Pipeline.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}

	var lockedResIDs map[int64]bool
	if reprocess {
		lockedResIDs, _ = s.Store.ListLockedResourceIDs(ctx)
	}

	for {
		if ctx.Err() != nil {
			jobStatus = "interrupted"
			stats.Interrupted = true
			return stats, ctx.Err()
		}

		resources, err := s.Store.ListResourcesAfterID(ctx, lastID, batchSize, reprocess)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				jobStatus = "interrupted"
				stats.Interrupted = true
				return stats, err
			}
			jobStatus = "failed"
			return stats, err
		}
		if len(resources) == 0 {
			break
		}

		var batchStats MatchStats
		var batchLastID = lastID
		dbBatch := make([]store.MatchedBatchItem, 0, len(resources))
		for _, res := range resources {
			if ctx.Err() != nil {
				jobStatus = "interrupted"
				stats.Interrupted = true
				return stats, ctx.Err()
			}
			batchLastID = res.ID
			batchStats.Processed++
			if res.RawMetadataRedacted {
				continue
			}
			if lockedResIDs[res.ID] {
				batchStats.LockedSkipped++
				continue
			}

			item, evalMeta := s.evaluateResource(ctx, engine, epsByWork, res)
			mergeEvalMeta(&batchStats, evalMeta)
			dbBatch = append(dbBatch, item)
		}

		lockedCount, err := s.Store.SaveMatchedBatch(ctx, dbBatch)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				jobStatus = "interrupted"
				stats.Interrupted = true
				return stats, err
			}
			jobStatus = "failed"
			return stats, err
		}

		// Advance cursor and aggregate stats ONLY after the batch transaction has committed cleanly.
		lastID = batchLastID
		mergeMatchStats(&stats, batchStats)
		stats.LockedSkipped += lockedCount

		if len(resources) < batchSize {
			break
		}
	}

	return stats, nil
}

// ReindexOptions configures offline re-evaluation of locally stored resources using Matching v2.
type ReindexOptions struct {
	DryRun        bool
	Limit         int
	OnlyVersion   *int
	MaxDiffsShown int
}

// ReindexDiffItem summarizes how one resource's decision changes (or would change) under v2 evaluation.
type ReindexDiffItem struct {
	ResourceID    int64   `json:"resource_id"`
	Title         string  `json:"title"`
	OldTarget     string  `json:"old_target"`
	NewTarget     string  `json:"new_target"`
	OldCategory   string  `json:"old_category"`
	NewCategory   string  `json:"new_category"`
	OldSpoiler    string  `json:"old_spoiler"`
	NewSpoiler    string  `json:"new_spoiler"`
	OldConfidence float64 `json:"old_confidence"`
	NewConfidence float64 `json:"new_confidence"`
	OldStatus     string  `json:"old_status"`
	NewStatus     string  `json:"new_status"`
	MatchOutcome  string  `json:"match_outcome"`
}

// ReindexStats reports outcomes and diffs from an offline Reindex pass.
type ReindexStats struct {
	DryRun            bool              `json:"dry_run"`
	Evaluated         int               `json:"evaluated"`
	Changed           int               `json:"changed"`
	Unchanged         int               `json:"unchanged"`
	Matched           int               `json:"matched"`
	Unmatched         int               `json:"unmatched"`
	SkippedLocked     int               `json:"skipped_locked"`
	SkippedRedacted   int               `json:"skipped_redacted"`
	HighConfidence    int               `json:"high_confidence"`
	ManualReview      int               `json:"manual_review"`
	Unresolved        int               `json:"unresolved"`
	Promoted          int               `json:"promoted"`
	Demoted           int               `json:"demoted"`
	ClearedFalseMatch int               `json:"cleared_false_match"`
	AIInvoked         int               `json:"ai_invoked,omitempty"`
	DurationMS        int64             `json:"duration_ms"`
	Diffs             []ReindexDiffItem `json:"diffs,omitempty"`
}

// Reindex re-evaluates locally stored discovered resources with Matching v2 without calling
// TMDB or YouTube APIs, preserving human_corrected / locked decisions and supporting DryRun previews.
func (s *Service) Reindex(ctx context.Context, opts ReindexOptions) (ReindexStats, error) {
	start := time.Now()
	stats := ReindexStats{DryRun: opts.DryRun}

	var jobID int64
	jobStatus := "completed"
	var lastID int64
	if !opts.DryRun {
		var err error
		jobID, err = s.Store.StartJob(ctx, "reindex")
		if err != nil {
			return stats, err
		}
		defer func() {
			stats.DurationMS = time.Since(start).Milliseconds()
			_ = s.Store.FinishJob(context.Background(), jobID, jobStatus, lastID, stats.Evaluated, stats.Matched, 0, 0,
				fmt.Sprintf(`{"changed":%d,"unchanged":%d,"skipped_locked":%d,"cleared":%d}`,
					stats.Changed, stats.Unchanged, stats.SkippedLocked, stats.ClearedFalseMatch))
		}()
	} else {
		defer func() {
			stats.DurationMS = time.Since(start).Milliseconds()
		}()
	}

	engine, epsByWork, err := s.BuildMatchEngine(ctx)
	if err != nil {
		jobStatus = "failed"
		return stats, err
	}

	items, err := s.Store.ListCatalogueItems(ctx, false, 0)
	if err != nil {
		jobStatus = "failed"
		return stats, err
	}
	workTitles := make(map[int64]string, len(items))
	for _, it := range items {
		name := it.DisplayName
		if name == "" {
			name = it.Title
		}
		workTitles[it.ID] = name
	}

	lockedResIDs, err := s.Store.ListLockedResourceIDs(ctx)
	if err != nil {
		jobStatus = "failed"
		return stats, err
	}

	batchSize := s.Cfg.Pipeline.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}
	maxDiffs := opts.MaxDiffsShown
	if maxDiffs == 0 {
		maxDiffs = 200
	}

	inspected := 0
	for {
		if ctx.Err() != nil {
			jobStatus = "interrupted"
			return stats, ctx.Err()
		}

		fetchLimit := batchSize
		if opts.Limit > 0 {
			rem := opts.Limit - inspected
			if rem <= 0 {
				break
			}
			if rem < fetchLimit {
				fetchLimit = rem
			}
		}

		resources, err := s.Store.ListResourcesForReindex(ctx, lastID, fetchLimit, opts.OnlyVersion)
		if err != nil {
			jobStatus = "failed"
			return stats, err
		}
		if len(resources) == 0 {
			break
		}

		var batchEval, batchChanged, batchUnchanged, batchMatched, batchUnmatched int
		var batchHigh, batchManual, batchUnres, batchPromoted, batchDemoted, batchCleared, batchAI int
		var batchDiffs []ReindexDiffItem
		batchLastID := lastID
		dbBatch := make([]store.MatchedBatchItem, 0, len(resources))

		for _, res := range resources {
			if ctx.Err() != nil {
				jobStatus = "interrupted"
				return stats, ctx.Err()
			}
			batchLastID = res.ID
			inspected++

			if res.RawMetadataRedacted {
				stats.SkippedRedacted++
				continue
			}
			if lockedResIDs[res.ID] {
				stats.SkippedLocked++
				continue
			}

			existing, err := s.Store.ListCandidatesForResource(ctx, res.ID)
			if err != nil {
				jobStatus = "failed"
				return stats, err
			}
			if anyCandidateLocked(existing) {
				stats.SkippedLocked++
				continue
			}

			item, evalMeta := s.evaluateResource(ctx, engine, epsByWork, res)
			batchEval++
			if evalMeta.aiInvoked {
				batchAI++
			}
			if item.Candidate != nil {
				batchMatched++
				switch item.Candidate.DecisionBucket {
				case domain.DecisionHighConfidence:
					batchHigh++
				case domain.DecisionManualReview:
					batchManual++
				default:
					batchUnres++
				}
			} else {
				batchUnmatched++
			}

			diff, changed, promoted, demoted, cleared := buildReindexDiff(res, existing, item, evalMeta.outcome, workTitles)
			if changed {
				batchChanged++
				if maxDiffs < 0 || len(stats.Diffs)+len(batchDiffs) < maxDiffs {
					batchDiffs = append(batchDiffs, diff)
				}
			} else {
				batchUnchanged++
			}
			if promoted {
				batchPromoted++
			}
			if demoted {
				batchDemoted++
			}
			if cleared {
				batchCleared++
			}

			if !opts.DryRun {
				dbBatch = append(dbBatch, item)
			}
		}

		if !opts.DryRun && len(dbBatch) > 0 {
			lockedCount, err := s.Store.SaveMatchedBatch(ctx, dbBatch)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
					jobStatus = "interrupted"
					return stats, err
				}
				jobStatus = "failed"
				return stats, err
			}
			stats.SkippedLocked += lockedCount
		}

		lastID = batchLastID
		stats.Evaluated += batchEval
		stats.Changed += batchChanged
		stats.Unchanged += batchUnchanged
		stats.Matched += batchMatched
		stats.Unmatched += batchUnmatched
		stats.HighConfidence += batchHigh
		stats.ManualReview += batchManual
		stats.Unresolved += batchUnres
		stats.Promoted += batchPromoted
		stats.Demoted += batchDemoted
		stats.ClearedFalseMatch += batchCleared
		stats.AIInvoked += batchAI
		stats.Diffs = append(stats.Diffs, batchDiffs...)

		if len(resources) < fetchLimit || (opts.Limit > 0 && inspected >= opts.Limit) {
			break
		}
	}

	return stats, nil
}

type evalResultMeta struct {
	matched    bool
	outcome    domain.MatchOutcome
	bucket     domain.DecisionBucket
	deferredV1 bool
	aiInvoked  bool
}

func (s *Service) evaluateResource(
	ctx context.Context,
	engine *match.Engine,
	epsByWork map[int64][]domain.EpisodeRecord,
	res domain.DiscoveredResource,
) (store.MatchedBatchItem, evalResultMeta) {
	var meta evalResultMeta

	mRes := engine.Match(res)
	if s.MatchAI != nil && match.ShouldInvokeAI(mRes, s.Cfg.Thresholds.ManualReview, s.Cfg.Thresholds.HighConfidence) {
		aiRes, aiErr := s.MatchAI.Disambiguate(ctx, match.AIDisambigRequest{
			Resource:   res,
			Result:     mRes,
			Candidates: mRes.CompetingCandidates,
		})
		if aiErr != nil {
			s.Logger.Warn("ai disambiguation failed", "resource_id", res.ID, "error", aiErr.Error())
		} else if aiRes != nil {
			meta.aiInvoked = true
			switch {
			case aiRes.Verdict == "reject_all" || aiRes.RejectAll:
				reason := "ai rejected ambiguous candidates"
				if strings.TrimSpace(aiRes.Reasoning) != "" {
					reason = fmt.Sprintf("ai rejected all candidates: %s", aiRes.Reasoning)
				}
				mRes.Matched = false
				mRes.Outcome = domain.MatchOutcomeNone
				mRes.Ambiguous = false
				mRes.NegativeReason = reason
				mRes.DecisionReason = reason
				sig := domain.MatchSignal{Stage: "ai_disambiguation", Text: reason, Weight: -0.35}
				mRes.Evidence = append(mRes.Evidence, sig)
				mRes.NegativeEvidence = append(mRes.NegativeEvidence, sig)
				mRes.Trace.AIUsed = true
				mRes.Trace.AIProvider = aiRes.Provider
				mRes.Trace.AIDecision = "reject_all"
				mRes.Trace.Outcome = domain.MatchOutcomeNone
				mRes.Trace.DecisionReason = reason
				mRes.Trace.NegativeEvidence = mRes.NegativeEvidence
			case aiRes.Verdict == "select" && aiRes.SelectedCatalogueItemID != nil:
				mRes = engine.ResolveSelectedCandidate(res, mRes, *aiRes.SelectedCatalogueItemID, aiRes)
			default:
				mRes.Trace.AIUsed = true
				mRes.Trace.AIProvider = aiRes.Provider
				mRes.Trace.AIDecision = "uncertain"
			}
		}
	}

	meta.outcome = mRes.Outcome
	if !mRes.Matched {
		return store.MatchedBatchItem{
			ResourceID:   res.ID,
			Status:       "unmatched",
			MatchVersion: domain.MatchVersion,
		}, meta
	}

	cRes := classify.Classify(res, s.Cfg.ExtrasDB.CategoryPolicy)
	classifyAIUsed := false
	if s.Cfg.AI.Enabled && s.AI != nil &&
		mRes.CompositeConfidence >= s.Cfg.Thresholds.ManualReview &&
		(cRes.CategoryConfidence < s.Cfg.Thresholds.ManualReview || cRes.Subcategory == domain.SubcategoryOther) {
		hint, aiErr := s.AI.Classify(ctx, res, mRes.PrimaryTarget)
		if aiErr != nil {
			s.Logger.Warn("ai classification failed", "resource_id", res.ID, "error", aiErr.Error())
		} else if hint != nil {
			meta.aiInvoked = true
			if hint.Subcategory != "" {
				classifyAIUsed = true
				cRes.Subcategory = hint.Subcategory
				cRes.ExtrasDBCategory, cRes.DeferredV1 = classify.ReconcileExtrasDBCategory(cRes.Subcategory, s.Cfg.ExtrasDB.CategoryPolicy)
				if hint.CategoryConfidence > cRes.CategoryConfidence {
					cRes.CategoryConfidence = hint.CategoryConfidence
				}
				cRes.Evidence = append(cRes.Evidence, domain.MatchSignal{
					Stage:  "ai_classification",
					Text:   fmt.Sprintf("%s suggested category %s (%.2f)", hint.Provider, hint.Subcategory, hint.CategoryConfidence),
					Weight: 0.04,
				})
				mRes.Trace.AIUsed = true
				mRes.Trace.AIProvider = hint.Provider
				if mRes.Trace.AIDecision == "" {
					mRes.Trace.AIDecision = "classify:" + string(hint.Subcategory)
				} else {
					mRes.Trace.AIDecision += ";classify:" + string(hint.Subcategory)
				}
			}
		}
	}

	spRes := classify.AssessSpoilers(res, mRes.PrimaryTarget, mRes.ExtraTargets, epsByWork[mRes.CatalogueItemID], cRes.Subcategory)

	composite := round4(0.80*mRes.CompositeConfidence + 0.20*cRes.CategoryConfidence)
	coordConf := mRes.CoordinateConfidence
	if coordConf == 0 {
		coordConf = mRes.TargetConfidence
	}

	// Per-dimension confidence gating: weak media, coordinate, category, or spoiler evidence,
	// or AI-assisted inference prevents auto-promotion to high_confidence without human review.
	capHigh := s.Cfg.Thresholds.HighConfidence - 0.03
	if mRes.MediaConfidence < 0.90 || coordConf < 0.90 || cRes.CategoryConfidence < 0.70 || spRes.Confidence < 0.70 || spRes.Uncertainty != "" || mRes.Trace.AIUsed || classifyAIUsed {
		if composite >= s.Cfg.Thresholds.HighConfidence {
			composite = capHigh
		}
	}
	if mRes.MediaConfidence < s.Cfg.Thresholds.ManualReview || coordConf < s.Cfg.Thresholds.ManualReview {
		capManual := s.Cfg.Thresholds.ManualReview - 0.03
		if composite >= s.Cfg.Thresholds.ManualReview {
			composite = capManual
		}
	}
	if composite > 1.0 {
		composite = 1.0
	} else if composite < 0 {
		composite = 0
	}

	bucket := domain.DecisionUnresolved
	switch {
	case composite >= s.Cfg.Thresholds.HighConfidence:
		bucket = domain.DecisionHighConfidence
	case composite >= s.Cfg.Thresholds.ManualReview:
		bucket = domain.DecisionManualReview
	default:
		bucket = domain.DecisionUnresolved
	}

	signals := make([]domain.MatchSignal, 0, len(mRes.Evidence)+len(cRes.Evidence)+len(spRes.Evidence))
	signals = append(signals, mRes.Evidence...)
	signals = append(signals, cRes.Evidence...)
	signals = append(signals, spRes.Evidence...)

	trace := mRes.Trace
	trace.MatchVersion = domain.MatchVersion
	trace.Outcome = mRes.Outcome
	trace.MediaConfidence = mRes.MediaConfidence
	trace.CoordinateConfidence = coordConf

	subState := "pending_local"
	if cRes.DeferredV1 {
		subState = "deferred_v1"
	} else if bucket == domain.DecisionUnresolved {
		subState = "skipped_unresolved"
	}

	cand := &domain.CandidateAssociation{
		ResourceID:          res.ID,
		CatalogueItemID:     mRes.CatalogueItemID,
		Target:              mRes.PrimaryTarget,
		ExtraTargets:        mRes.ExtraTargets,
		Category:            cRes.ExtrasDBCategory,
		Subcategory:         cRes.Subcategory,
		DeferredV1Category:  cRes.DeferredV1,
		Spoilers:            spRes.Spoilers,
		SpoilerUncertainty:  spRes.Uncertainty,
		MediaConfidence:     mRes.MediaConfidence,
		TargetConfidence:    mRes.TargetConfidence,
		CategoryConfidence:  cRes.CategoryConfidence,
		SpoilerConfidence:   spRes.Confidence,
		CompositeConfidence: composite,
		DecisionBucket:      bucket,
		SubmissionState:     subState,
		MatchVersion:        domain.MatchVersion,
		MatchOutcome:        mRes.Outcome,
		MatchTrace:          &trace,
		Evidence:            signals,
	}

	meta.matched = true
	meta.bucket = bucket
	meta.deferredV1 = cRes.DeferredV1

	return store.MatchedBatchItem{
		ResourceID:   res.ID,
		Status:       "matched",
		MatchVersion: domain.MatchVersion,
		Candidate:    cand,
	}, meta
}

func mergeEvalMeta(dst *MatchStats, m evalResultMeta) {
	if m.aiInvoked {
		dst.AIInvoked++
	}
	if !m.matched {
		dst.Unmatched++
		switch m.outcome {
		case domain.MatchOutcomeMulti:
			dst.MultiMatched++
		case domain.MatchOutcomeAmbiguous:
			dst.AmbiguousUnmatched++
		}
		return
	}
	dst.Matched++
	switch m.bucket {
	case domain.DecisionHighConfidence:
		dst.HighConfidence++
	case domain.DecisionManualReview:
		dst.ManualReview++
	default:
		dst.Unresolved++
	}
	if m.deferredV1 {
		dst.DeferredV1++
	}
}

func mergeMatchStats(dst *MatchStats, src MatchStats) {
	dst.Processed += src.Processed
	dst.Matched += src.Matched
	dst.MultiMatched += src.MultiMatched
	dst.AmbiguousUnmatched += src.AmbiguousUnmatched
	dst.Unmatched += src.Unmatched
	dst.LockedSkipped += src.LockedSkipped
	dst.HighConfidence += src.HighConfidence
	dst.ManualReview += src.ManualReview
	dst.Unresolved += src.Unresolved
	dst.DeferredV1 += src.DeferredV1
	dst.AIInvoked += src.AIInvoked
}

func anyCandidateLocked(cands []store.CandidateView) bool {
	for _, cv := range cands {
		if cv.Candidate.HumanOverrideLocked || cv.Candidate.HumanCorrected {
			return true
		}
	}
	return false
}

func pickPrimaryCandidate(cands []store.CandidateView) store.CandidateView {
	best := cands[0]
	for _, c := range cands[1:] {
		if c.Candidate.CompositeConfidence > best.Candidate.CompositeConfidence {
			best = c
		}
	}
	return best
}

func activeCandidates(res domain.DiscoveredResource, cands []store.CandidateView) []store.CandidateView {
	if res.ProcessingStatus == "unmatched" {
		return nil
	}
	var active []store.CandidateView
	for _, c := range cands {
		if strings.HasPrefix(c.Candidate.LockReason, "superseded") && c.Candidate.SubmissionState == "skipped_unresolved" {
			continue
		}
		active = append(active, c)
	}
	return active
}

func formatTargetSummary(workTitle string, t domain.TargetSpec) string {
	title := strings.TrimSpace(workTitle)
	if title == "" {
		title = "work"
	}
	switch t.Scope {
	case domain.TargetScopeEpisode:
		if t.Season != nil && t.Episode != nil {
			return fmt.Sprintf("%s:S%dE%d", title, *t.Season, *t.Episode)
		}
	case domain.TargetScopeSeason:
		if t.Season != nil {
			return fmt.Sprintf("%s:S%d", title, *t.Season)
		}
	}
	return fmt.Sprintf("%s:%s", title, t.Scope)
}

func formatSpoilerSummary(sp domain.SpoilerSpec) string {
	switch sp.Status {
	case domain.SpoilerThroughEpisode:
		if sp.Season != nil && sp.Episode != nil {
			return fmt.Sprintf("through_episode:S%dE%d", *sp.Season, *sp.Episode)
		}
	case domain.SpoilerThroughSeason:
		if sp.Season != nil {
			return fmt.Sprintf("through_season:S%d", *sp.Season)
		}
	case "":
		return string(domain.SpoilerUnknown)
	}
	return string(sp.Status)
}

func bucketRank(status string) int {
	switch status {
	case string(domain.DecisionHighConfidence):
		return 3
	case string(domain.DecisionManualReview):
		return 2
	case string(domain.DecisionUnresolved):
		return 1
	default:
		return 0
	}
}

func buildReindexDiff(
	res domain.DiscoveredResource,
	existing []store.CandidateView,
	item store.MatchedBatchItem,
	outcome domain.MatchOutcome,
	workTitles map[int64]string,
) (diff ReindexDiffItem, changed, promoted, demoted, cleared bool) {
	oldTarget := "none"
	oldCategory := "-"
	oldSpoiler := "-"
	oldConfidence := 0.0
	oldStatus := res.ProcessingStatus
	active := activeCandidates(res, existing)
	hadCandidate := len(active) > 0
	if hadCandidate {
		prev := pickPrimaryCandidate(active)
		oldTarget = formatTargetSummary(prev.WorkTitle, prev.Candidate.Target)
		oldCategory = string(prev.Candidate.Category)
		oldSpoiler = formatSpoilerSummary(prev.Candidate.Spoilers)
		oldConfidence = round4(prev.Candidate.CompositeConfidence)
		if prev.Candidate.DecisionBucket != "" {
			oldStatus = string(prev.Candidate.DecisionBucket)
		}
	}

	newTarget := "none"
	newCategory := "-"
	newSpoiler := "-"
	newConfidence := 0.0
	newStatus := "unmatched"
	if item.Candidate != nil {
		newTarget = formatTargetSummary(workTitles[item.Candidate.CatalogueItemID], item.Candidate.Target)
		newCategory = string(item.Candidate.Category)
		newSpoiler = formatSpoilerSummary(item.Candidate.Spoilers)
		newConfidence = round4(item.Candidate.CompositeConfidence)
		newStatus = string(item.Candidate.DecisionBucket)
	}

	outStr := string(outcome)
	if outStr == "" {
		if item.Candidate != nil {
			outStr = string(domain.MatchOutcomeSingle)
		} else {
			outStr = string(domain.MatchOutcomeNone)
		}
	}

	diff = ReindexDiffItem{
		ResourceID:    res.ID,
		Title:         res.Title,
		OldTarget:     oldTarget,
		NewTarget:     newTarget,
		OldCategory:   oldCategory,
		NewCategory:   newCategory,
		OldSpoiler:    oldSpoiler,
		NewSpoiler:    newSpoiler,
		OldConfidence: oldConfidence,
		NewConfidence: newConfidence,
		OldStatus:     oldStatus,
		NewStatus:     newStatus,
		MatchOutcome:  outStr,
	}

	changed = oldTarget != newTarget ||
		oldCategory != newCategory ||
		oldSpoiler != newSpoiler ||
		oldStatus != newStatus ||
		math.Abs(oldConfidence-newConfidence) >= 0.005

	if hadCandidate && item.Candidate == nil {
		cleared = true
	}
	oldRank := bucketRank(oldStatus)
	newRank := bucketRank(newStatus)
	if newRank > oldRank {
		promoted = true
	} else if newRank < oldRank && !cleared {
		demoted = true
	}
	return diff, changed, promoted, demoted, cleared
}

func isLocalOrigin(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

func round4(v float64) float64 {
	return float64(int(v*10000+0.5)) / 10000
}
