package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/provider"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// ServeOptions configures the continuous scheduler & lightweight health/webhook listener.
type ServeOptions struct {
	Interval   time.Duration
	ListenAddr string
	DryRunOnly bool
	FixtureDir string
}

// RunServe runs one immediate maintenance sweep followed by periodic ticks and HTTP endpoints
// (`/healthz` and `/webhooks/youtube` for WebSub push notifications) until ctx cancels.
func (s *Service) RunServe(ctx context.Context, opts ServeOptions) error {
	if opts.Interval <= 0 {
		opts.Interval = time.Duration(s.Cfg.Serve.IntervalMinutes) * time.Minute
	}
	if opts.Interval <= 0 {
		opts.Interval = 60 * time.Minute
	}
	if opts.ListenAddr == "" {
		opts.ListenAddr = s.Cfg.Serve.ListenAddr
	}
	if opts.ListenAddr == "" {
		opts.ListenAddr = "127.0.0.1:8090"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"time":   time.Now().UTC().Format(time.RFC3339),
		})
	})

	mux.HandleFunc("/webhooks/youtube", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			challenge := r.URL.Query().Get("hub.challenge")
			if challenge == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, challenge)
		case http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			leads, err := provider.ParseWebSubAtomFeed(body, s.Cfg.YouTubeRetentionDuration())
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			for i := range leads {
				_, _ = s.Store.UpsertDiscoveredResource(r.Context(), &leads[i])
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	ln, err := net.Listen("tcp", opts.ListenAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		s.Logger.Info("serve http listener started", "addr", ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	// Initial cycle on startup (skips remote calls cleanly if disabled/unconfigured).
	s.runServeSweep(ctx, opts.DryRunOnly)

	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = srv.Shutdown(shutdownCtx)
			cancel()
			s.Logger.Info("serve shutdown complete")
			return nil
		case srvErr := <-errCh:
			return srvErr
		case <-ticker.C:
			s.runServeSweep(ctx, opts.DryRunOnly)
		}
	}
}

func (s *Service) runServeSweep(ctx context.Context, dryRunOnly bool) {
	// 1. Prune expired provider metadata (YouTube 30-day rule).
	redacted, _, err := s.Store.PruneExpiredProviderMetadata(ctx, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	if err == nil && redacted > 0 {
		s.Logger.Info("pruned expired provider metadata", "redacted", redacted)
	}

	// 2. Discover configured JSONL feeds or enabled live providers.
	if s.Cfg.Providers.JSONL.Enabled {
		for _, path := range s.Cfg.Providers.JSONL.Files {
			if path != "" {
				_, _, _ = provider.ImportJSONLFeed(ctx, s.Store, path, s.Cfg.YouTubeRetentionDuration())
			}
		}
	}
	if s.Cfg.Providers.YouTube.LiveEnabled {
		key := s.Cfg.ResolveYouTubeKey(os.LookupEnv)
		if key != "" {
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
				BaseURL:          s.Cfg.Providers.YouTube.BaseURL,
				APIKey:           key,
				LiveEnabled:      true,
				DailyQuotaLimit:  s.Cfg.Providers.YouTube.DailyQuotaLimit,
				DailySearchLimit: s.Cfg.Providers.YouTube.DailySearchCallLimit,
				NonAuthorizedTTL: s.Cfg.YouTubeRetentionDuration(),
				RPS:              s.Cfg.Providers.YouTube.RequestsPerSecond,
				Burst:            s.Cfg.Providers.YouTube.Burst,
				Store:            s.Store,
			})
			creators := provider.DefaultCreatorSeeds()
			if saved, sErr := s.Store.ListSources(ctx, "youtube"); sErr == nil && len(saved) > 0 {
				var verified []provider.CreatorSource
				for _, src := range saved {
					if src.Enabled && src.ChannelID != "" {
						verified = append(verified, provider.CreatorSource{
							Key:             src.SourceKey,
							DisplayName:     src.DisplayName,
							ChannelID:       src.ChannelID,
							ChannelVerified: src.ChannelVerified,
						})
					}
				}
				if len(verified) > 0 {
					creators = verified
				}
			}
			for _, creator := range creators {
				if ctx.Err() != nil {
					break
				}
				if _, err := yt.DiscoverCreatorUploads(ctx, creator, 1); err != nil {
					s.Logger.Warn("serve creator discovery error", "creator", creator.DisplayName, "error", err.Error())
				}
			}
		}
	}

	// 3. Match + classify newly discovered leads cleanly.
	if mStats, err := s.RunMatchAndClassify(ctx, false); err == nil && mStats.Processed > 0 {
		s.Logger.Info("serve match sweep completed", "processed", mStats.Processed, "matched", mStats.Matched)
	}

	// 4. Sync human decisions cleanly if ExtrasDB token configured.
	if s.Cfg.ResolveProducerToken(os.LookupEnv) != "" {
		_, _ = s.RunSync(ctx)
		if dryRunOnly || s.Cfg.Serve.SubmitDryRunOnly {
			_, _ = s.RunSubmit(ctx, SubmitOptions{Execute: false})
		}
	}

	debug.FreeOSMemory()
}
