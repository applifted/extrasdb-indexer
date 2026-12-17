package pipeline

import (
	"context"
	"fmt"
	"log/slog"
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
	Cfg    config.Config
	Store  *store.Store
	Logger *slog.Logger
	Client *extrasdb.Client
	AI     classify.AIClassifier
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
	if cfg.AI.APIKeyEnv != "" {
		aiKey = strings.TrimSpace(os.Getenv(cfg.AI.APIKeyEnv))
	}
	ai := classify.NewClassifier(cfg.AI.Provider, cfg.AI.Model, aiKey)

	return &Service{
		Cfg:    cfg,
		Store:  st,
		Logger: logger,
		Client: cli,
		AI:     ai,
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
	Processed      int   `json:"processed"`
	Matched        int   `json:"matched"`
	Unmatched      int   `json:"unmatched"`
	LockedSkipped  int   `json:"locked_skipped"`
	HighConfidence int   `json:"high_confidence"`
	ManualReview   int   `json:"manual_review"`
	Unresolved     int   `json:"unresolved"`
	DeferredV1     int   `json:"deferred_v1"`
	Interrupted    bool  `json:"interrupted"`
	DurationMS     int64 `json:"duration_ms"`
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

// RunMatchAndClassify streams discovered resources in bounded cursor pages, executes deterministic matching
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
			fmt.Sprintf(`{"unmatched":%d,"locked_skipped":%d}`, stats.Unmatched, stats.LockedSkipped))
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

	const matchVer = 1
	for {
		if ctx.Err() != nil {
			jobStatus = "interrupted"
			stats.Interrupted = true
			return stats, ctx.Err()
		}

		resources, err := s.Store.ListResourcesAfterID(ctx, lastID, batchSize, reprocess)
		if err != nil {
			jobStatus = "failed"
			return stats, err
		}
		if len(resources) == 0 {
			break
		}

		dbBatch := make([]store.MatchedBatchItem, 0, len(resources))
		for _, res := range resources {
			lastID = res.ID
			stats.Processed++
			if res.RawMetadataRedacted {
				continue
			}
			if lockedResIDs[res.ID] {
				stats.LockedSkipped++
				continue
			}

			mRes := engine.Match(res)
			if !mRes.Matched {
				stats.Unmatched++
				dbBatch = append(dbBatch, store.MatchedBatchItem{
					ResourceID:   res.ID,
					Status:       "unmatched",
					MatchVersion: matchVer,
				})
				continue
			}

			cRes := classify.Classify(res, s.Cfg.ExtrasDB.CategoryPolicy)
			if s.AI != nil && mRes.CompositeConfidence >= s.Cfg.Thresholds.ManualReview {
				if hint, _ := s.AI.Classify(ctx, res, mRes.PrimaryTarget); hint != nil {
					if hint.Subcategory != "" {
						cRes.Subcategory = hint.Subcategory
						cRes.ExtrasDBCategory, cRes.DeferredV1 = classify.ReconcileExtrasDBCategory(cRes.Subcategory, s.Cfg.ExtrasDB.CategoryPolicy)
					}
				}
			}

			spRes := classify.AssessSpoilers(res, mRes.PrimaryTarget, mRes.ExtraTargets, epsByWork[mRes.CatalogueItemID], cRes.Subcategory)

			composite := round4(0.80*mRes.CompositeConfidence + 0.20*cRes.CategoryConfidence)
			if spRes.Uncertainty != "" && composite >= s.Cfg.Thresholds.HighConfidence {
				// Uncertain spoiler ceiling lowers candidate out of auto high-confidence bucket into manual_review.
				composite = s.Cfg.Thresholds.HighConfidence - 0.03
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
				stats.HighConfidence++
			case composite >= s.Cfg.Thresholds.ManualReview:
				bucket = domain.DecisionManualReview
				stats.ManualReview++
			default:
				stats.Unresolved++
			}
			if cRes.DeferredV1 {
				stats.DeferredV1++
			}

			signals := make([]domain.MatchSignal, 0, len(mRes.Evidence)+len(cRes.Evidence)+len(spRes.Evidence))
			signals = append(signals, mRes.Evidence...)
			signals = append(signals, cRes.Evidence...)
			signals = append(signals, spRes.Evidence...)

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
				MatchVersion:        matchVer,
				Evidence:            signals,
			}

			stats.Matched++
			dbBatch = append(dbBatch, store.MatchedBatchItem{
				ResourceID:   res.ID,
				Status:       "matched",
				MatchVersion: matchVer,
				Candidate:    cand,
			})
		}

		lockedCount, err := s.Store.SaveMatchedBatch(ctx, dbBatch)
		if err != nil {
			jobStatus = "failed"
			return stats, err
		}
		stats.LockedSkipped += lockedCount

		if len(resources) < batchSize {
			break
		}
	}

	return stats, nil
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
