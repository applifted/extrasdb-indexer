package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/bench"
	"github.com/applifted/extrasdb-indexer/internal/catalogue"
	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/eval"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/pipeline"
	"github.com/applifted/extrasdb-indexer/internal/provider"
	"github.com/applifted/extrasdb-indexer/internal/report"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

var Version = "0.1.0-dev"

type globalOpts struct {
	ConfigPath string
	JSON       bool
	LogLevel   string
}

// Run executes the extrasdb-indexer CLI with clean subcommand routing, optional --json automation output,
// and dry-run defaults on remote submissions.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	g, rest := parseLeadingGlobalOpts(args)
	if len(rest) == 0 || rest[0] == "help" || rest[0] == "--help" || rest[0] == "-h" {
		return writeHelp(stdout)
	}

	subcmd := rest[0]
	subArgs := rest[1:]

	// Strip trailing global flags so either `cmd --json subcmd` or `cmd subcmd --json` works smoothly.
	g, subArgs = extractInlineGlobalOpts(g, subArgs)

	switch subcmd {
	case "version", "--version", "-v":
		if g.JSON {
			return writeJSON(stdout, map[string]string{"version": Version})
		}
		_, err := fmt.Fprintln(stdout, Version)
		return err

	case "init":
		return runInit(ctx, g, subArgs, stdout)

	case "doctor":
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			rep, err := svc.Doctor(ctx)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, rep)
			}
			_, err = fmt.Fprintf(stdout,
				"ExtrasDB Indexer Doctor\n"+
					"  Status               : %s\n"+
					"  SQLite DB            : %s (works=%d resources=%d)\n"+
					"  Shows File           : %s (readable=%v)\n"+
					"  ExtrasDB URL         : %s (reachable=%v)\n"+
					"  Producer Token       : %s\n"+
					"  TMDB API Key         : %s (live_enabled=%v)\n"+
					"  YouTube API Key      : %s (live_enabled=%v)\n",
				rep.Status, rep.DBPath, rep.DBWorks, rep.DBResources,
				rep.ShowsFile, rep.ShowsFileReadable,
				rep.ExtrasDBURL, rep.ExtrasDBReachable,
				rep.ProducerTokenState,
				rep.TMDBKeyState, rep.TMDBLiveEnabled,
				rep.YouTubeKeyState, rep.YouTubeLiveEnabled,
			)
			return err
		})

	case "catalogue":
		return runCatalogue(ctx, g, subArgs, stdout, stderr)

	case "bootstrap":
		return runBootstrap(ctx, g, subArgs, stdout, stderr)

	case "discover":
		return runDiscover(ctx, g, subArgs, stdout, stderr)

	case "match", "classify":
		fs := flag.NewFlagSet(subcmd, flag.ContinueOnError)
		fs.SetOutput(stderr)
		reprocess := fs.Bool("reprocess", false, "re-evaluate non-locked resources even when match_version is unchanged")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			stats, err := svc.RunMatchAndClassify(ctx, *reprocess)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, stats)
			}
			_, err = fmt.Fprintf(stdout,
				"%s completed in %d ms: processed=%d matched=%d unmatched=%d high_confidence=%d manual_review=%d unresolved=%d locked_skipped=%d deferred_v1=%d\n",
				subcmd, stats.DurationMS, stats.Processed, stats.Matched, stats.Unmatched,
				stats.HighConfidence, stats.ManualReview, stats.Unresolved, stats.LockedSkipped, stats.DeferredV1,
			)
			return err
		})

	case "review":
		return runReview(ctx, g, subArgs, stdout, stderr)

	case "reindex":
		fs := flag.NewFlagSet("reindex", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dryRunFlag := fs.Bool("dry-run", true, "preview Matching v2 changes without modifying SQLite (default)")
		applyFlag := fs.Bool("apply", false, "apply Matching v2 re-evaluation changes to SQLite (preserves human locks)")
		limitFlag := fs.Int("limit", 0, "maximum number of resources to re-evaluate (0 = all)")
		onlyVerFlag := fs.Int("only-version", 0, "restrict reindex to resources with match_version == N (0 = all)")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		setFlags := map[string]bool{}
		fs.Visit(func(f *flag.Flag) {
			setFlags[f.Name] = true
		})
		dryRun := true
		if setFlags["apply"] && *applyFlag {
			dryRun = false
		}
		if setFlags["dry-run"] {
			dryRun = *dryRunFlag
		}
		var onlyVer *int
		if setFlags["only-version"] || *onlyVerFlag > 0 {
			v := *onlyVerFlag
			onlyVer = &v
		}
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			stats, err := svc.Reindex(ctx, pipeline.ReindexOptions{
				DryRun:      dryRun,
				Limit:       *limitFlag,
				OnlyVersion: onlyVer,
			})
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, stats)
			}
			if _, err := fmt.Fprintf(stdout,
				"reindex (dry_run=%v) completed in %d ms: evaluated=%d changed=%d unchanged=%d matched=%d unmatched=%d high_confidence=%d manual_review=%d unresolved=%d promoted=%d demoted=%d cleared_false_match=%d skipped_locked=%d\n",
				stats.DryRun, stats.DurationMS, stats.Evaluated, stats.Changed, stats.Unchanged,
				stats.Matched, stats.Unmatched, stats.HighConfidence, stats.ManualReview, stats.Unresolved,
				stats.Promoted, stats.Demoted, stats.ClearedFalseMatch, stats.SkippedLocked,
			); err != nil {
				return err
			}
			for _, d := range stats.Diffs {
				if _, err := fmt.Fprintf(stdout,
					"  diff #%d %q: target %s -> %s | category %s -> %s | spoiler %s -> %s | conf %.2f -> %.2f | status %s -> %s [%s]\n",
					d.ResourceID, d.Title,
					d.OldTarget, d.NewTarget,
					d.OldCategory, d.NewCategory,
					d.OldSpoiler, d.NewSpoiler,
					d.OldConfidence, d.NewConfidence,
					d.OldStatus, d.NewStatus,
					d.MatchOutcome,
				); err != nil {
					return err
				}
			}
			return nil
		})

	case "submit":
		fs := flag.NewFlagSet("submit", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dryRunFlag := fs.Bool("dry-run", false, "validate candidates against ExtrasDB without writing (default)")
		execute := fs.Bool("execute", false, "perform live candidate submission POSTs instead of dry-run validate")
		confirmRemote := fs.Bool("confirm-remote", false, "explicitly confirm live non-dry-run submission against a non-local ExtrasDB origin")
		includeReview := fs.Bool("include-review", false, "also submit manual_review bucket candidates cleanly marked as pending review")
		registerWorks := fs.Bool("register-works", false, "pre-register enabled catalogue works on ExtrasDB before submitting candidates")
		keyPrefix := fs.String("key-prefix", "idx", "idempotency key prefix")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		doExecute := *execute && !*dryRunFlag
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			stats, err := svc.RunSubmit(ctx, pipeline.SubmitOptions{
				Execute:       doExecute,
				ConfirmRemote: *confirmRemote,
				IncludeReview: *includeReview,
				RegisterWorks: *registerWorks,
				KeyPrefix:     *keyPrefix,
			})
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, stats)
			}
			mode := "DRY-RUN"
			if !stats.DryRun {
				mode = "EXECUTE"
			}
			_, err = fmt.Fprintf(stdout,
				"submit (%s): inspected=%d valid=%d would_create=%d submitted=%d duplicates=%d locked=%d deferred=%d unresolved=%d disabled=%d retryable=%d quarantined=%d\n",
				mode, stats.Inspected, stats.DryRunValid, stats.DryRunWouldCreate,
				stats.Submitted, stats.Duplicates, stats.SkippedLocked,
				stats.SkippedDeferred, stats.SkippedUnresolved, stats.SkippedDisabled,
				stats.RetryableScheduled, stats.Quarantined,
			)
			return err
		})

	case "sync":
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			stats, err := svc.RunSync(ctx)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, stats)
			}
			_, err = fmt.Fprintf(stdout,
				"sync completed: works_checked=%d remote_mappings=%d local_updated=%d human_locked=%d\n",
				stats.WorksChecked, stats.RemoteMappings, stats.LocalUpdated, stats.HumanLocked,
			)
			return err
		})

	case "status":
		return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, _ config.Config) error {
			sum, err := st.GetStatusSummary(ctx)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, sum)
			}
			_, err = fmt.Fprintf(stdout,
				"ExtrasDB Indexer Status\n"+
					"  Catalogue Works      : %d\n"+
					"  Episodes Stored      : %d\n"+
					"  Discovered Resources : %d\n"+
					"  Candidates Total     : %d\n"+
					"  High Confidence      : %d\n"+
					"  Manual Review        : %d\n"+
					"  Submitted / Synced   : %d\n"+
					"  Human Locked         : %d\n"+
					"  Retryable Failures   : %d (quarantined=%d)\n",
				sum.CatalogueWorks, sum.SeasonsEpisodes, sum.DiscoveredResources,
				sum.CandidatesTotal, sum.CandidatesByBucket[string(domain.DecisionHighConfidence)],
				sum.CandidatesByBucket[string(domain.DecisionManualReview)],
				sum.CandidatesBySubState["submitted"]+sum.CandidatesBySubState["duplicate_remote"],
				sum.HumanLockedCount, sum.FailedRetryable, sum.FailedQuarantined,
			)
			return err
		})

	case "report":
		fs := flag.NewFlagSet("report", flag.ContinueOnError)
		fs.SetOutput(stderr)
		outDir := fs.String("out-dir", "", "optional directory to write pilot-report.md, pilot-report.json, and review-candidates.csv")
		allCSV := fs.Bool("all-csv", false, "include all candidates (not only manual_review / deferred_v1) in review-candidates.csv")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, _ config.Config) error {
			rep, err := report.GeneratePilotReport(ctx, st)
			if err != nil {
				return err
			}
			if *outDir != "" {
				if err := report.WriteMarkdown(filepath.Join(*outDir, "pilot-report.md"), rep); err != nil {
					return err
				}
				if err := report.WriteJSON(filepath.Join(*outDir, "pilot-report.json"), rep); err != nil {
					return err
				}
				if _, err := report.WriteReviewCSV(ctx, st, filepath.Join(*outDir, "review-candidates.csv"), !*allCSV); err != nil {
					return err
				}
			}
			if g.JSON {
				return writeJSON(stdout, rep)
			}
			return report.WriteTerminalSummary(stdout, rep)
		})

	case "retry-failed":
		fs := flag.NewFlagSet("retry-failed", flag.ContinueOnError)
		fs.SetOutput(stderr)
		confirmRemote := fs.Bool("confirm-remote", false, "confirm retry-failed against remote ExtrasDB")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			stats, err := svc.RunRetryFailed(ctx, *confirmRemote)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, stats)
			}
			_, err = fmt.Fprintf(stdout,
				"retry-failed completed: attempted=%d succeeded=%d rescheduled=%d quarantined=%d\n",
				stats.Attempted, stats.Succeeded, stats.Rescheduled, stats.Quarantined,
			)
			return err
		})

	case "serve":
		fs := flag.NewFlagSet("serve", flag.ContinueOnError)
		fs.SetOutput(stderr)
		interval := fs.Duration("interval", 0, "maintenance sweep interval (e.g. 60m)")
		listen := fs.String("listen", "", "HTTP listener address for /healthz and /webhooks/youtube")
		dryRunOnly := fs.Bool("dry-run-only", true, "only execute dry-run validation during serve sweeps")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		return withService(ctx, g, true, stderr, func(svc *pipeline.Service, _ *store.Store, _ config.Config) error {
			return svc.RunServe(ctx, pipeline.ServeOptions{
				Interval:   *interval,
				ListenAddr: *listen,
				DryRunOnly: *dryRunOnly,
			})
		})

	case "eval":
		return runEval(ctx, g, subArgs, stdout, stderr)

	case "prune-expired":
		return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, _ config.Config) error {
			redacted, epsCleared, err := st.PruneExpiredProviderMetadata(ctx, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{
					"resources_redacted": redacted,
					"episodes_cleared":   epsCleared,
				})
			}
			_, err = fmt.Fprintf(stdout, "prune-expired completed: resources_redacted=%d episodes_cleared=%d\n", redacted, epsCleared)
			return err
		})

	case "bench":
		return runBench(ctx, g, subArgs, stdout, stderr)

	default:
		return fmt.Errorf("unknown subcommand %q (run 'extrasdb-indexer help' for usage)", subcmd)
	}
}

func runInit(ctx context.Context, g globalOpts, subArgs []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	force := fs.Bool("force", false, "overwrite existing example config if creating config file")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}

	cfgPath := strings.TrimSpace(g.ConfigPath)
	if cfgPath == "" {
		cfgPath = "./config.yaml"
	}
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) || *force {
		if ex, exErr := os.ReadFile("./example.config.yaml"); exErr == nil {
			_ = os.WriteFile(cfgPath, ex, 0o640)
		}
	}

	cfg, err := config.Load(g.ConfigPath, true, os.LookupEnv)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.Database.Path, cfg.Database.BusyTimeoutMS)
	if err != nil {
		return err
	}
	_ = st.Close()

	if g.JSON {
		return writeJSON(stdout, map[string]any{
			"status":      "initialized",
			"db_path":     cfg.Database.Path,
			"shows_file":  cfg.Catalogue.ShowsFile,
			"config_path": g.ConfigPath,
		})
	}
	_, err = fmt.Fprintf(stdout, "Initialized extrasdb-indexer SQLite store at %s (shows_file=%s)\n", cfg.Database.Path, cfg.Catalogue.ShowsFile)
	return err
}

func runCatalogue(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	if len(subArgs) == 0 {
		return errors.New("usage: extrasdb-indexer catalogue <import|generate> [flags]")
	}
	switch subArgs[0] {
	case "import":
		fs := flag.NewFlagSet("catalogue import", flag.ContinueOnError)
		fs.SetOutput(stderr)
		limitFlag := fs.Int("limit", 0, "override maximum shows imported from YAML (default: config catalogue.initial_limit)")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: extrasdb-indexer catalogue import <shows.yaml>")
		}
		showsPath := fs.Arg(0)

		return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, cfg config.Config) error {
			sf, err := catalogue.LoadShowsFile(showsPath)
			if err != nil {
				return err
			}
			limit := *limitFlag
			if limit <= 0 {
				limit = cfg.Catalogue.InitialLimit
			}
			count, err := catalogue.ImportShows(ctx, st, sf, limit)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{"imported": count, "file": showsPath, "limit": limit})
			}
			_, err = fmt.Fprintf(stdout, "Imported %d catalogue shows from %s (limit=%d)\n", count, showsPath, limit)
			return err
		})

	case "generate":
		return runCatalogueGenerate(ctx, g, subArgs[1:], stdout, stderr)

	default:
		return errors.New("usage: extrasdb-indexer catalogue <import|generate> [flags]")
	}
}

func runCatalogueGenerate(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("catalogue generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kindFlag := fs.String("kind", "both", "media kind: tv|movie|both")
	strategyFlag := fs.String("strategy", "popularity", "TMDB discovery strategy: popularity|trending|top_rated|most_voted")
	limitFlag := fs.Int("limit", 12, "maximum works per media kind")
	sinceFlag := fs.Int("since", 2022, "minimum release year for popularity queries (0 to disable)")
	minVotes := fs.Int("min-votes", 200, "minimum vote count filter")
	outPath := fs.String("out", "./shows.studio.yaml", "output YAML path")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}

	cfg, err := config.Load(g.ConfigPath, true, os.LookupEnv)
	if err != nil {
		return err
	}
	key := cfg.ResolveTMDBKey(os.LookupEnv)
	if key == "" {
		return provider.ErrTMDBDisabled
	}

	var kinds []domain.MediaKind
	switch strings.ToLower(strings.TrimSpace(*kindFlag)) {
	case "tv":
		kinds = []domain.MediaKind{domain.MediaKindTV}
	case "movie":
		kinds = []domain.MediaKind{domain.MediaKindMovie}
	case "both":
		kinds = []domain.MediaKind{domain.MediaKindTV, domain.MediaKindMovie}
	default:
		return fmt.Errorf("invalid --kind %q (expected tv|movie|both)", *kindFlag)
	}

	tc := provider.NewTMDBClient(struct {
		BaseURL    string
		APIKey     string
		Enabled    bool
		CacheTTL   time.Duration
		RPS        float64
		Burst      int
		HTTPClient *http.Client
		Store      *store.Store
	}{
		BaseURL:  cfg.Providers.TMDB.BaseURL,
		APIKey:   key,
		Enabled:  true,
		CacheTTL: cfg.TMDBRetentionDuration(),
		RPS:      cfg.Providers.TMDB.RequestsPerSecond,
		Burst:    cfg.Providers.TMDB.Burst,
	})

	seen := map[string]bool{}
	var all []catalogue.ShowDefinition
	for _, k := range kinds {
		defs, err := tc.GenerateCatalogue(ctx, catalogue.GenerateOptions{
			Strategy:       catalogue.GenerationStrategy(strings.ToLower(strings.TrimSpace(*strategyFlag))),
			Kind:           k,
			Limit:          *limitFlag,
			MinVotes:       *minVotes,
			MinReleaseYear: *sinceFlag,
		})
		if err != nil {
			return err
		}
		for _, d := range defs {
			keyID := d.Kind + ":" + d.TMDBID
			if seen[keyID] {
				continue
			}
			seen[keyID] = true
			all = append(all, d)
		}
	}

	sf := &catalogue.ShowsFile{
		SchemaVersion: 1,
		CatalogueName: "studio-" + strings.ToLower(strings.TrimSpace(*strategyFlag)),
		AutoExpand:    false,
		Shows:         all,
	}
	if err := catalogue.SaveShowsFile(*outPath, sf); err != nil {
		return err
	}
	if g.JSON {
		return writeJSON(stdout, map[string]any{
			"generated": len(all),
			"strategy":  *strategyFlag,
			"kind":      *kindFlag,
			"since":     *sinceFlag,
			"out":       *outPath,
		})
	}
	_, err = fmt.Fprintf(stdout, "Generated %d catalogue entries (%s/%s, since=%d) into %s\n", len(all), *kindFlag, *strategyFlag, *sinceFlag, *outPath)
	return err
}

func runBootstrap(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Int("limit", 0, "maximum shows to bootstrap (default: config catalogue.initial_limit)")
	liveFlag := fs.Bool("live", false, "enable live TMDB API metadata resolution when TMDB_API_KEY is set")
	fixturePath := fs.String("fixture-metadata", "./testdata/pilot/catalogue_metadata.json", "offline catalogue metadata fixture path when live TMDB is disabled")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}

	return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, cfg config.Config) error {
		effLimit := *limit
		if effLimit <= 0 {
			effLimit = cfg.Catalogue.InitialLimit
		}

		// Auto-import shows file if catalogue is currently empty cleanly.
		if items, _ := st.ListCatalogueItems(ctx, false, 1); len(items) == 0 && cfg.Catalogue.ShowsFile != "" {
			if sf, err := catalogue.LoadShowsFile(cfg.Catalogue.ShowsFile); err == nil {
				_, _ = catalogue.ImportShows(ctx, st, sf, effLimit)
			}
		}

		var resolver catalogue.MetadataResolver
		source := "fixture"
		tmdbKey := cfg.ResolveTMDBKey(os.LookupEnv)
		useLive := *liveFlag || cfg.Providers.TMDB.Enabled
		if useLive {
			if tmdbKey == "" {
				return provider.ErrTMDBDisabled
			}
			source = "tmdb_live"
			resolver = provider.NewTMDBClient(struct {
				BaseURL    string
				APIKey     string
				Enabled    bool
				CacheTTL   time.Duration
				RPS        float64
				Burst      int
				HTTPClient *http.Client
				Store      *store.Store
			}{
				BaseURL:  cfg.Providers.TMDB.BaseURL,
				APIKey:   tmdbKey,
				Enabled:  true,
				CacheTTL: cfg.TMDBRetentionDuration(),
				RPS:      cfg.Providers.TMDB.RequestsPerSecond,
				Burst:    cfg.Providers.TMDB.Burst,
				Store:    st,
			})
		} else {
			fix, err := catalogue.LoadFixtureMetadataResolver(*fixturePath)
			if err != nil {
				return fmt.Errorf("load fixture metadata %q (or enable live TMDB with TMDB_API_KEY): %w", *fixturePath, err)
			}
			resolver = fix
		}

		worksUpdated, epCount, err := catalogue.Bootstrap(ctx, st, resolver, effLimit, cfg.TMDBRetentionDuration())
		if err != nil {
			return err
		}
		if g.JSON {
			return writeJSON(stdout, map[string]any{
				"source":            source,
				"works_updated":     worksUpdated,
				"episodes_upserted": epCount,
			})
		}
		_, err = fmt.Fprintf(stdout, "Bootstrapped %d works and %d season/episode records (source=%s)\n", worksUpdated, epCount, source)
		return err
	})
}

func runDiscover(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	prov := fs.String("provider", "", "discovery provider: fixture|jsonl|tmdb|youtube")
	filePath := fs.String("file", "", "input fixture/jsonl path (for fixture or jsonl providers)")
	channel := fs.String("channel", "", "creator channel name/key (triggers youtube discovery if --provider unset)")
	targetedSearch := fs.Bool("search", false, "run show-targeted YouTube search when enabled")
	maxPages := fs.Int("max-pages", 2, "maximum playlist/feed pages per creator")
	limitFlag := fs.Int("limit", 0, "maximum enabled catalogue works to inspect (default: config catalogue.initial_limit)")
	liveFlag := fs.Bool("live", false, "enable live TMDB API video discovery when TMDB_API_KEY is set")
	officialOnly := fs.Bool("official-only", true, "on live TMDB discovery, keep only official studio videos")
	skipPromos := fs.Bool("skip-promos", true, "on live TMDB discovery, skip trailers, teasers, and opening credits")
	includeEpisodes := fs.Bool("include-episodes", false, "on live TMDB discovery, also query per-episode video lists")
	fixtureMeta := fs.String("fixture-metadata", "./testdata/pilot/catalogue_metadata.json", "fixture metadata path for offline TMDB video extraction")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}

	selected := strings.ToLower(strings.TrimSpace(*prov))
	if selected == "" {
		if *channel != "" || *targetedSearch {
			selected = "youtube"
		} else {
			selected = "fixture"
		}
	}

	return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, cfg config.Config) error {
		switch selected {
		case "fixture":
			path := *filePath
			if path == "" {
				path = "./testdata/pilot/pilot_candidates.jsonl"
			}
			imported, skipped, err := provider.DiscoverPilotFixture(ctx, st, path)
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{"provider": "fixture", "imported": imported, "skipped": skipped, "file": path})
			}
			_, err = fmt.Fprintf(stdout, "discover (fixture %s): imported=%d skipped=%d\n", path, imported, skipped)
			return err

		case "jsonl":
			files := cfg.Providers.JSONL.Files
			if *filePath != "" {
				files = []string{*filePath}
			}
			if len(files) == 0 {
				return errors.New("specify --file <path.jsonl> or configure providers.jsonl.files")
			}
			totalImp, totalSkip := 0, 0
			for _, f := range files {
				imp, skip, err := provider.ImportJSONLFeed(ctx, st, f, cfg.YouTubeRetentionDuration())
				if err != nil {
					return err
				}
				totalImp += imp
				totalSkip += skip
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{"provider": "jsonl", "imported": totalImp, "skipped": totalSkip})
			}
			_, err := fmt.Fprintf(stdout, "discover (jsonl): imported=%d skipped=%d\n", totalImp, totalSkip)
			return err

		case "tmdb":
			effLimit := *limitFlag
			if effLimit <= 0 {
				effLimit = cfg.Catalogue.InitialLimit
			}
			items, err := st.ListCatalogueItems(ctx, true, effLimit)
			if err != nil {
				return err
			}
			key := cfg.ResolveTMDBKey(os.LookupEnv)
			useLive := *liveFlag || cfg.Providers.TMDB.Enabled
			if useLive && key == "" {
				return provider.ErrTMDBDisabled
			}
			tc := provider.NewTMDBClient(struct {
				BaseURL    string
				APIKey     string
				Enabled    bool
				CacheTTL   time.Duration
				RPS        float64
				Burst      int
				HTTPClient *http.Client
				Store      *store.Store
			}{
				BaseURL:  cfg.Providers.TMDB.BaseURL,
				APIKey:   key,
				Enabled:  useLive && key != "",
				CacheTTL: cfg.TMDBRetentionDuration(),
				RPS:      cfg.Providers.TMDB.RequestsPerSecond,
				Burst:    cfg.Providers.TMDB.Burst,
				Store:    st,
			})
			var count int
			mode := "live"
			if useLive && key != "" {
				count, err = tc.DiscoverVideosLiveWithOptions(ctx, st, items, provider.TMDBDiscoverOptions{
					OfficialOnly:    *officialOnly,
					SkipPromos:      *skipPromos,
					IncludeEpisodes: *includeEpisodes,
				})
			} else {
				mode = "fixture"
				fix, fErr := catalogue.LoadFixtureMetadataResolver(*fixtureMeta)
				if fErr != nil {
					return fErr
				}
				count, err = tc.DiscoverVideosFromFixture(ctx, st, fix, items)
			}
			if err != nil {
				return err
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{"provider": "tmdb", "mode": mode, "imported": count})
			}
			_, err = fmt.Fprintf(stdout, "discover (tmdb %s): imported=%d\n", mode, count)
			return err

		case "youtube":
			key := cfg.ResolveYouTubeKey(os.LookupEnv)
			yt := provider.NewYouTubeClient(struct {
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
				BaseURL:               cfg.Providers.YouTube.BaseURL,
				APIKey:                key,
				LiveEnabled:           cfg.Providers.YouTube.LiveEnabled,
				TargetedSearchEnabled: cfg.Providers.YouTube.TargetedSearchEnabled,
				DailyQuotaLimit:       cfg.Providers.YouTube.DailyQuotaLimit,
				DailySearchLimit:      cfg.Providers.YouTube.DailySearchCallLimit,
				NonAuthorizedTTL:      cfg.YouTubeRetentionDuration(),
				RPS:                   cfg.Providers.YouTube.RequestsPerSecond,
				Burst:                 cfg.Providers.YouTube.Burst,
				Store:                 st,
			})

			seeds := provider.DefaultCreatorSeeds()
			total := 0
			if *channel != "" {
				needle := normalizeIdent(*channel)
				var matched []provider.CreatorSource
				for _, s := range seeds {
					if normalizeIdent(s.Key) == needle || normalizeIdent(s.DisplayName) == needle || normalizeIdent(strings.TrimPrefix(s.Handle, "@")) == needle {
						matched = append(matched, s)
					}
				}
				if len(matched) == 0 {
					return fmt.Errorf("unknown creator channel %q", *channel)
				}
				seeds = matched
			}
			if !*targetedSearch || *channel != "" {
				for _, cr := range seeds {
					if cr.ChannelID == "" {
						resolved, err := yt.ResolveChannel(ctx, cr)
						if err != nil {
							return err
						}
						cr = resolved
					}
					n, err := yt.DiscoverCreatorUploads(ctx, cr, *maxPages)
					if err != nil {
						return err
					}
					total += n
				}
			}
			if *targetedSearch {
				items, err := st.ListCatalogueItems(ctx, true, cfg.Catalogue.InitialLimit)
				if err != nil {
					return err
				}
				for _, show := range items {
					queries := []string{
						fmt.Sprintf("%s season 1 recap", show.DisplayName),
						fmt.Sprintf("%s ending explained", show.DisplayName),
						fmt.Sprintf("%s behind the scenes", show.DisplayName),
						fmt.Sprintf("%s bloopers", show.DisplayName),
					}
					n, err := yt.DiscoverTargetedSearch(ctx, show, queries, 10)
					if err != nil {
						return err
					}
					total += n
				}
			}
			if g.JSON {
				return writeJSON(stdout, map[string]any{"provider": "youtube", "imported": total})
			}
			_, err := fmt.Fprintf(stdout, "discover (youtube): imported=%d\n", total)
			return err

		default:
			return fmt.Errorf("unsupported discovery provider %q", selected)
		}
	})
}

func runReview(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bucket := fs.String("bucket", "manual_review", "filter bucket: high_confidence|manual_review|unresolved|all")
	limit := fs.Int("limit", 100, "maximum candidates to display")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}
	return withService(ctx, g, true, stderr, func(_ *pipeline.Service, st *store.Store, _ config.Config) error {
		views, err := st.ListCandidatesAfterID(ctx, 0, *limit, nil)
		if err != nil {
			return err
		}
		var filtered []store.CandidateView
		for _, v := range views {
			if *bucket != "all" && string(v.Candidate.DecisionBucket) != *bucket {
				continue
			}
			filtered = append(filtered, v)
		}
		if g.JSON {
			return writeJSON(stdout, map[string]any{"bucket": *bucket, "count": len(filtered), "candidates": filtered})
		}
		_, _ = fmt.Fprintf(stdout, "Review Candidates (bucket=%s, count=%d)\n", *bucket, len(filtered))
		for _, v := range filtered {
			c := v.Candidate
			_, _ = fmt.Fprintf(stdout, "  #%d [%s] %.3f | %s (%s) | %s/%s | spoiler=%s | state=%s\n",
				c.ID, c.DecisionBucket, c.CompositeConfidence, v.WorkTitle, c.TargetKey,
				c.Category, c.Subcategory, c.Spoilers.Status, c.SubmissionState)
		}
		return nil
	})
}

func runEval(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataset := fs.String("dataset", "./testdata/eval/labelled_dataset.json", "labelled evaluation dataset JSON path")
	shows := fs.String("shows", "./shows.example.yaml", "shows YAML file path")
	meta := fs.String("metadata", "./testdata/pilot/catalogue_metadata.json", "catalogue metadata fixture path")
	mdOut := fs.String("markdown", "", "optional path to write Markdown evaluation summary")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}
	cfg, err := config.Load(g.ConfigPath, true, os.LookupEnv)
	if err != nil {
		return err
	}
	rep, err := eval.RunDataset(ctx, *shows, *meta, *dataset, cfg.Thresholds.HighConfidence, cfg.Thresholds.ManualReview)
	if err != nil {
		return err
	}
	if *mdOut != "" {
		if err := eval.WriteMarkdown(*mdOut, rep); err != nil {
			return err
		}
	}
	if g.JSON {
		return writeJSON(stdout, rep)
	}
	return eval.FormatTerminal(stdout, rep)
}

func runBench(ctx context.Context, g globalOpts, subArgs []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	fs.SetOutput(stderr)
	shows := fs.Int("shows", 500, "number of synthetic TV shows")
	episodes := fs.Int("episodes", 25000, "number of synthetic episodes")
	candidates := fs.Int("candidates", 100000, "number of synthetic video candidates")
	batchSize := fs.Int("batch-size", 500, "SQLite streaming batch size")
	dbPath := fs.String("db", "", "optional persistent SQLite path (defaults to transient temp file)")
	if err := fs.Parse(subArgs); err != nil {
		return err
	}
	rep, err := bench.RunScaleBenchmark(ctx, *dbPath, bench.SeedParams{
		Shows:      *shows,
		Episodes:   *episodes,
		Candidates: *candidates,
		Seed:       bench.DefaultScaleParams().Seed,
	}, *batchSize)
	if err != nil {
		return err
	}
	if g.JSON {
		return writeJSON(stdout, rep)
	}
	return bench.FormatTerminal(stdout, rep)
}

func withService(ctx context.Context, g globalOpts, allowMissingCfg bool, stderr io.Writer, fn func(*pipeline.Service, *store.Store, config.Config) error) error {
	cfg, err := config.Load(g.ConfigPath, allowMissingCfg, os.LookupEnv)
	if err != nil {
		return err
	}
	if g.LogLevel != "" {
		cfg.Logging.Level = g.LogLevel
	}
	st, err := store.Open(ctx, cfg.Database.Path, cfg.Database.BusyTimeoutMS)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	logger := logging.New(cfg.Logging.Level, cfg.Logging.Format, stderr)
	svc, err := pipeline.NewService(cfg, st, logger)
	if err != nil {
		return err
	}
	return fn(svc, st, cfg)
}

func parseLeadingGlobalOpts(args []string) (globalOpts, []string) {
	var g globalOpts
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--json" {
			g.JSON = true
			i++
		} else if a == "--config" && i+1 < len(args) {
			g.ConfigPath = args[i+1]
			i += 2
		} else if strings.HasPrefix(a, "--config=") {
			g.ConfigPath = strings.TrimPrefix(a, "--config=")
			i++
		} else if a == "--log-level" && i+1 < len(args) {
			g.LogLevel = args[i+1]
			i += 2
		} else if strings.HasPrefix(a, "--log-level=") {
			g.LogLevel = strings.TrimPrefix(a, "--log-level=")
			i++
		} else {
			break
		}
	}
	return g, args[i:]
}

func extractInlineGlobalOpts(g globalOpts, args []string) (globalOpts, []string) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json":
			g.JSON = true
		case a == "--config" && i+1 < len(args):
			g.ConfigPath = args[i+1]
			i++
		case strings.HasPrefix(a, "--config="):
			g.ConfigPath = strings.TrimPrefix(a, "--config=")
		case a == "--log-level" && i+1 < len(args):
			g.LogLevel = args[i+1]
			i++
		case strings.HasPrefix(a, "--log-level="):
			g.LogLevel = strings.TrimPrefix(a, "--log-level=")
		default:
			out = append(out, a)
		}
	}
	return g, out
}

func normalizeIdent(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "&", "and")
	return s
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func writeHelp(w io.Writer) error {
	_, err := fmt.Fprint(w, `extrasdb-indexer — standalone discovery, matching, classification & sync CLI

Global flags:
  --config <path>      YAML config path (env overrides still apply)
  --json               Emit structured JSON output
  --log-level <level>  Override log verbosity (debug|info|warn|error)

Commands:
  init                 Initialize SQLite schema and starter config if missing
  doctor               Check local SQLite, shows file, redacted credentials, and ExtrasDB reachability
  catalogue import     Import curated shows YAML into local SQLite (respects initial_limit)
  catalogue generate   Generate shows YAML from TMDB (--kind tv|movie|both, --strategy, --since)
  bootstrap            Populate work/season/episode metadata (TMDB live or offline fixture)
  discover             Discover video candidates (--provider fixture|jsonl|tmdb|youtube, --channel)
  match / classify     Run streaming Matching v2, classification, and spoiler assessment
  reindex              Offline re-evaluation under Matching v2 (--dry-run default, --apply, --limit, --json)
  review               Inspect matched candidates (--bucket high_confidence|manual_review|unresolved|all)
  submit               Validate (--dry-run default) or submit (--execute) candidates to ExtrasDB
  sync                 Synchronize human review states and availability locks from ExtrasDB
  status               Print local database and job counters
  report               Print pilot report summary and optionally write MD/JSON/review CSV files
  retry-failed         Retry unquarantined transient submission failures
  serve                Start health/WebSub listener and periodic maintenance sweep
  eval                 Measure precision, recall, classification, and spoiler accuracy on labelled data
  prune-expired        Redact expired third-party provider metadata per retention rules
  bench                Benchmark synthetic scale (e.g. 500 shows, 25,000 episodes, 100,000 candidates)
  version              Print indexer version
`)
	return err
}

// Compile-time check so domain stays imported cleanly even on slim builds.
var _ = domain.MediaKindTV
