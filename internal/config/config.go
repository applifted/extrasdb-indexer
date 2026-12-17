package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds runtime configuration for extrasdb-indexer loaded from YAML + env overrides.
type Config struct {
	Database   DatabaseConfig   `yaml:"database"`
	Logging    LoggingConfig    `yaml:"logging"`
	ExtrasDB   ExtrasDBConfig   `yaml:"extrasdb"`
	Catalogue  CatalogueConfig  `yaml:"catalogue"`
	Providers  ProvidersConfig  `yaml:"providers"`
	Thresholds ThresholdsConfig `yaml:"thresholds"`
	Pipeline   PipelineConfig   `yaml:"pipeline"`
	Serve      ServeConfig      `yaml:"serve"`
	AI         AIConfig         `yaml:"ai"`
}

type DatabaseConfig struct {
	Path          string `yaml:"path"`
	BusyTimeoutMS int    `yaml:"busy_timeout_ms"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

type ExtrasDBConfig struct {
	BaseURL               string  `yaml:"base_url"`
	TokenEnv              string  `yaml:"token_env"`
	DryRunDefaultRemote   bool    `yaml:"dry_run_default_remote"`
	CategoryPolicy        string  `yaml:"category_policy"`
	RequestTimeoutSeconds int     `yaml:"request_timeout_seconds"`
	MaxRetries            int     `yaml:"max_retries"`
	RequestsPerSecond     float64 `yaml:"requests_per_second"`
	Burst                 int     `yaml:"burst"`
}

type CatalogueConfig struct {
	ShowsFile        string `yaml:"shows_file"`
	InitialLimit     int    `yaml:"initial_limit"`
	AutoExpand       bool   `yaml:"auto_expand"`
	MetadataTTLHours int    `yaml:"metadata_ttl_hours"`
}

type ProvidersConfig struct {
	Fixture FixtureProviderConfig `yaml:"fixture"`
	JSONL   JSONLProviderConfig   `yaml:"jsonl"`
	TMDB    TMDBProviderConfig    `yaml:"tmdb"`
	YouTube YouTubeProviderConfig `yaml:"youtube"`
}

type FixtureProviderConfig struct {
	Enabled bool `yaml:"enabled"`
}

type JSONLProviderConfig struct {
	Enabled bool     `yaml:"enabled"`
	Files   []string `yaml:"files"`
}

type TMDBProviderConfig struct {
	Enabled           bool    `yaml:"enabled"`
	APIKeyEnv         string  `yaml:"api_key_env"`
	BaseURL           string  `yaml:"base_url"`
	RequestsPerSecond float64 `yaml:"requests_per_second"`
	Burst             int     `yaml:"burst"`
	CacheTTLHours     int     `yaml:"cache_ttl_hours"`
}

type YouTubeProviderConfig struct {
	LiveEnabled           bool         `yaml:"live_enabled"`
	TargetedSearchEnabled bool         `yaml:"targeted_search_enabled"`
	APIKeyEnv             string       `yaml:"api_key_env"`
	BaseURL               string       `yaml:"base_url"`
	RequestsPerSecond     float64      `yaml:"requests_per_second"`
	Burst                 int          `yaml:"burst"`
	DailyQuotaLimit       int          `yaml:"daily_quota_limit"`
	DailySearchCallLimit  int          `yaml:"daily_search_call_limit"`
	NonAuthorizedTTLHours int          `yaml:"non_authorized_ttl_hours"`
	WebSub                WebSubConfig `yaml:"websub"`
}

type WebSubConfig struct {
	Enabled      bool   `yaml:"enabled"`
	HubURL       string `yaml:"hub_url"`
	CallbackURL  string `yaml:"callback_url"`
	LeaseSeconds int    `yaml:"lease_seconds"`
}

type ThresholdsConfig struct {
	HighConfidence float64 `yaml:"high_confidence"`
	ManualReview   float64 `yaml:"manual_review"`
}

type PipelineConfig struct {
	BatchSize         int `yaml:"batch_size"`
	WorkerConcurrency int `yaml:"worker_concurrency"`
	MaxIdleMemoryMB   int `yaml:"max_idle_memory_mb"`
}

type ServeConfig struct {
	IntervalMinutes  int    `yaml:"interval_minutes"`
	ListenAddr       string `yaml:"listen_addr"`
	SubmitDryRunOnly bool   `yaml:"submit_dry_run_only"`
}

type AIConfig struct {
	Enabled                 bool    `yaml:"enabled"`
	Provider                string  `yaml:"provider"`
	Model                   string  `yaml:"model"`
	APIKeyEnv               string  `yaml:"api_key_env"`
	MaxCallsPerRun          int     `yaml:"max_calls_per_run"`
	MaxTokensPerRun         int     `yaml:"max_tokens_per_run"`
	MaxDailyBudgetUSD       float64 `yaml:"max_daily_budget_usd"`
	EstimatedCostPerCallUSD float64 `yaml:"estimated_cost_per_call_usd"`
}

// Default returns a safe, offline-ready default configuration.
func Default() Config {
	return Config{
		Database: DatabaseConfig{
			Path:          "./data/indexer.db",
			BusyTimeoutMS: 5000,
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "text",
		},
		ExtrasDB: ExtrasDBConfig{
			BaseURL:               "http://127.0.0.1:8787",
			TokenEnv:              "EXTRASDB_PRODUCER_TOKEN",
			DryRunDefaultRemote:   true,
			CategoryPolicy:        "v1_strict",
			RequestTimeoutSeconds: 15,
			MaxRetries:            4,
			RequestsPerSecond:     2.0,
			Burst:                 4,
		},
		Catalogue: CatalogueConfig{
			ShowsFile:        "./shows.example.yaml",
			InitialLimit:     10,
			AutoExpand:       false,
			MetadataTTLHours: 168,
		},
		Providers: ProvidersConfig{
			Fixture: FixtureProviderConfig{Enabled: true},
			JSONL:   JSONLProviderConfig{Enabled: true},
			TMDB: TMDBProviderConfig{
				Enabled:           false,
				APIKeyEnv:         "TMDB_API_KEY",
				BaseURL:           "https://api.themoviedb.org/3",
				RequestsPerSecond: 4.0,
				Burst:             8,
				CacheTTLHours:     168,
			},
			YouTube: YouTubeProviderConfig{
				LiveEnabled:           false,
				TargetedSearchEnabled: false,
				APIKeyEnv:             "YOUTUBE_API_KEY",
				BaseURL:               "https://www.googleapis.com/youtube/v3",
				RequestsPerSecond:     2.0,
				Burst:                 4,
				DailyQuotaLimit:       10000,
				DailySearchCallLimit:  50,
				NonAuthorizedTTLHours: 720, // 30 calendar days max
				WebSub: WebSubConfig{
					Enabled:      false,
					HubURL:       "https://pubsubhubbub.appspot.com/subscribe",
					LeaseSeconds: 432000,
				},
			},
		},
		Thresholds: ThresholdsConfig{
			HighConfidence: 0.95,
			ManualReview:   0.75,
		},
		Pipeline: PipelineConfig{
			BatchSize:         250,
			WorkerConcurrency: 4,
			MaxIdleMemoryMB:   30,
		},
		Serve: ServeConfig{
			IntervalMinutes:  60,
			ListenAddr:       "127.0.0.1:8090",
			SubmitDryRunOnly: true,
		},
		AI: AIConfig{
			Enabled:                 false,
			Provider:                "none",
			MaxCallsPerRun:          50,
			MaxTokensPerRun:         100000,
			MaxDailyBudgetUSD:       1.0,
			EstimatedCostPerCallUSD: 0.002,
		},
	}
}

// Load reads optional YAML config (falling back to Default if path is empty or absent only when allowMissing is true),
// applies environment overrides using lookupEnv (or os.LookupEnv when nil), and validates invariants.
func Load(path string, allowMissing bool, lookupEnv func(string) (string, bool)) (Config, error) {
	cfg := Default()
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}

	if strings.TrimSpace(path) != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			if !(allowMissing && errors.Is(err, os.ErrNotExist)) {
				return Config{}, fmt.Errorf("read config %q: %w", path, err)
			}
		} else {
			dec := yaml.NewDecoder(strings.NewReader(string(raw)))
			dec.KnownFields(true)
			if err := dec.Decode(&cfg); err != nil {
				return Config{}, fmt.Errorf("decode config %q: %w", path, err)
			}
		}
	}

	if err := applyEnvOverrides(&cfg, lookupEnv); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *Config, lookup func(string) (string, bool)) error {
	if v, ok := lookup("EXTRASDB_INDEXER_DB_PATH"); ok && strings.TrimSpace(v) != "" {
		cfg.Database.Path = strings.TrimSpace(v)
	}
	if v, ok := lookup("EXTRASDB_INDEXER_LOG_LEVEL"); ok && strings.TrimSpace(v) != "" {
		cfg.Logging.Level = strings.TrimSpace(v)
	}
	if v, ok := lookup("EXTRASDB_INDEXER_LOG_FORMAT"); ok && strings.TrimSpace(v) != "" {
		cfg.Logging.Format = strings.TrimSpace(v)
	}
	if v, ok := lookup("EXTRASDB_URL"); ok && strings.TrimSpace(v) != "" {
		cfg.ExtrasDB.BaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := lookup("EXTRASDB_INDEXER_EXTRASDB_URL"); ok && strings.TrimSpace(v) != "" {
		cfg.ExtrasDB.BaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := lookup("EXTRASDB_INDEXER_DRY_RUN_REMOTE"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid EXTRASDB_INDEXER_DRY_RUN_REMOTE: %w", err)
		}
		cfg.ExtrasDB.DryRunDefaultRemote = b
	}
	if v, ok := lookup("EXTRASDB_INDEXER_SHOWS_FILE"); ok && strings.TrimSpace(v) != "" {
		cfg.Catalogue.ShowsFile = strings.TrimSpace(v)
	}
	if v, ok := lookup("EXTRASDB_INDEXER_TMDB_ENABLED"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid EXTRASDB_INDEXER_TMDB_ENABLED: %w", err)
		}
		cfg.Providers.TMDB.Enabled = b
	}
	if v, ok := lookup("EXTRASDB_INDEXER_YOUTUBE_LIVE_ENABLED"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid EXTRASDB_INDEXER_YOUTUBE_LIVE_ENABLED: %w", err)
		}
		cfg.Providers.YouTube.LiveEnabled = b
	}
	if v, ok := lookup("EXTRASDB_INDEXER_AI_ENABLED"); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid EXTRASDB_INDEXER_AI_ENABLED: %w", err)
		}
		cfg.AI.Enabled = b
	}
	if v, ok := lookup("EXTRASDB_INDEXER_AI_PROVIDER"); ok && strings.TrimSpace(v) != "" {
		cfg.AI.Provider = strings.TrimSpace(v)
	}
	if v, ok := lookup("EXTRASDB_INDEXER_BATCH_SIZE"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid EXTRASDB_INDEXER_BATCH_SIZE: %w", err)
		}
		cfg.Pipeline.BatchSize = n
	}
	return nil
}

// Validate checks bounds, URL syntax, threshold ordering, and policy retention caps.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.Database.Path) == "" {
		return errors.New("database.path must not be empty")
	}
	if c.Database.BusyTimeoutMS < 0 {
		return errors.New("database.busy_timeout_ms must be >= 0")
	}
	u, err := url.Parse(strings.TrimSpace(c.ExtrasDB.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid extrasdb.base_url: %q", c.ExtrasDB.BaseURL)
	}
	host := strings.ToLower(u.Hostname())
	isLocal := host == "127.0.0.1" || host == "localhost" || host == "::1" || strings.HasSuffix(host, ".localhost")
	if !isLocal && u.Scheme != "https" {
		return fmt.Errorf("extrasdb.base_url must use https for non-local hosts: %q", c.ExtrasDB.BaseURL)
	}
	if c.ExtrasDB.CategoryPolicy != "v1_strict" && c.ExtrasDB.CategoryPolicy != "map_all_compatible" {
		return fmt.Errorf("invalid extrasdb.category_policy: %q", c.ExtrasDB.CategoryPolicy)
	}
	if c.Catalogue.InitialLimit < 1 || c.Catalogue.InitialLimit > 10000 {
		return fmt.Errorf("catalogue.initial_limit must be 1..10000 (got %d)", c.Catalogue.InitialLimit)
	}
	if c.Thresholds.ManualReview <= 0 || c.Thresholds.HighConfidence > 1 || c.Thresholds.ManualReview >= c.Thresholds.HighConfidence {
		return fmt.Errorf("invalid thresholds: manual_review (%v) must be < high_confidence (%v) within (0,1]", c.Thresholds.ManualReview, c.Thresholds.HighConfidence)
	}
	if c.Providers.YouTube.NonAuthorizedTTLHours < 1 || c.Providers.YouTube.NonAuthorizedTTLHours > 720 {
		return fmt.Errorf("providers.youtube.non_authorized_ttl_hours (%d) must be 1..720 (max 30 calendar days per YouTube policy)", c.Providers.YouTube.NonAuthorizedTTLHours)
	}
	if c.Pipeline.BatchSize < 1 || c.Pipeline.BatchSize > 10000 {
		return fmt.Errorf("pipeline.batch_size must be 1..10000 (got %d)", c.Pipeline.BatchSize)
	}
	if c.Pipeline.WorkerConcurrency < 1 || c.Pipeline.WorkerConcurrency > 64 {
		return fmt.Errorf("pipeline.worker_concurrency must be 1..64 (got %d)", c.Pipeline.WorkerConcurrency)
	}
	if c.ExtrasDB.RequestsPerSecond <= 0 || c.ExtrasDB.Burst < 1 {
		return errors.New("extrasdb rate limit requests_per_second and burst must be positive")
	}
	if c.AI.MaxCallsPerRun < 0 {
		return errors.New("ai.max_calls_per_run must be >= 0")
	}
	if c.AI.MaxTokensPerRun < 0 {
		return errors.New("ai.max_tokens_per_run must be >= 0")
	}
	if c.AI.MaxDailyBudgetUSD < 0 || c.AI.EstimatedCostPerCallUSD < 0 {
		return errors.New("ai budget fields must be >= 0")
	}
	return nil
}

// ResolveProducerToken reads the ExtrasDB bearer token via configured env var without caching it in YAML.
func (c *Config) ResolveProducerToken(lookup func(string) (string, bool)) string {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	envName := strings.TrimSpace(c.ExtrasDB.TokenEnv)
	if envName == "" {
		envName = "EXTRASDB_PRODUCER_TOKEN"
	}
	v, _ := lookup(envName)
	return strings.TrimSpace(v)
}

// ResolveTMDBKey reads the TMDB API key from env.
func (c *Config) ResolveTMDBKey(lookup func(string) (string, bool)) string {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	envName := strings.TrimSpace(c.Providers.TMDB.APIKeyEnv)
	if envName == "" {
		envName = "TMDB_API_KEY"
	}
	v, _ := lookup(envName)
	return strings.TrimSpace(v)
}

// ResolveYouTubeKey reads the YouTube Data API v3 key from env.
func (c *Config) ResolveYouTubeKey(lookup func(string) (string, bool)) string {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	envName := strings.TrimSpace(c.Providers.YouTube.APIKeyEnv)
	if envName == "" {
		envName = "YOUTUBE_API_KEY"
	}
	v, _ := lookup(envName)
	return strings.TrimSpace(v)
}

// YouTubeRetentionDuration returns the configured TTL capped at 30 days.
func (c *Config) YouTubeRetentionDuration() time.Duration {
	h := c.Providers.YouTube.NonAuthorizedTTLHours
	if h <= 0 || h > 720 {
		h = 720
	}
	return time.Duration(h) * time.Hour
}

// TMDBRetentionDuration returns the configured metadata cache TTL.
func (c *Config) TMDBRetentionDuration() time.Duration {
	h := c.Providers.TMDB.CacheTTLHours
	if h <= 0 {
		h = c.Catalogue.MetadataTTLHours
	}
	if h <= 0 {
		h = 168
	}
	return time.Duration(h) * time.Hour
}
