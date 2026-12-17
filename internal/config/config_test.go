package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yamlBody := `
database:
  path: "./custom.db"
extrasdb:
  base_url: "https://staging.example.workers.dev"
thresholds:
  high_confidence: 0.96
  manual_review: 0.78
providers:
  youtube:
    non_authorized_ttl_hours: 480
`
	if err := os.WriteFile(cfgPath, []byte(yamlBody), 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		"EXTRASDB_URL":                 "http://127.0.0.1:8799/",
		"EXTRASDB_INDEXER_BATCH_SIZE":  "500",
		"EXTRASDB_PRODUCER_TOKEN":      "secret-producer-token",
		"EXTRASDB_INDEXER_AI_PROVIDER": "none",
	}
	cfg, err := Load(cfgPath, false, func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.ExtrasDB.BaseURL != "http://127.0.0.1:8799" {
		t.Fatalf("unexpected BaseURL: %q", cfg.ExtrasDB.BaseURL)
	}
	if cfg.Pipeline.BatchSize != 500 {
		t.Fatalf("unexpected BatchSize: %d", cfg.Pipeline.BatchSize)
	}
	if got := cfg.ResolveProducerToken(func(k string) (string, bool) { v, ok := env[k]; return v, ok }); got != "secret-producer-token" {
		t.Fatalf("unexpected token: %q", got)
	}
	if cfg.Providers.YouTube.LiveEnabled || cfg.Providers.TMDB.Enabled {
		t.Fatal("expected restricted live providers disabled by default")
	}
	if cfg.AI.Enabled || cfg.AI.MaxCallsPerRun != 50 || cfg.AI.MaxDailyBudgetUSD <= 0 {
		t.Fatalf("unexpected default AI config: %+v", cfg.AI)
	}
}

func TestValidateRejectsExcessiveYouTubeRetention(t *testing.T) {
	cfg := Default()
	cfg.Providers.YouTube.NonAuthorizedTTLHours = 721 // exceeds 30 days (720h)
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected Validate to reject TTL > 720h")
	}
}

func TestValidateRejectsNonLocalHTTP(t *testing.T) {
	cfg := Default()
	cfg.ExtrasDB.BaseURL = "http://staging.extrasdb.example"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected Validate to reject non-local http:// ExtrasDB URL")
	}
}
