package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIEndToEndOfflineWorkflow(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "idx.db")
	reportDir := filepath.Join(dir, "reports")

	repoRoot := filepath.Join("..", "..")
	showsFile := filepath.Join(repoRoot, "shows.example.yaml")
	metaFile := filepath.Join(repoRoot, "testdata", "pilot", "catalogue_metadata.json")
	fixtureFile := filepath.Join(repoRoot, "testdata", "pilot", "pilot_candidates.jsonl")

	// Start mock ExtrasDB validate server cleanly so submit dry-run default can also be verified via CLI!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/internal/v1/candidates/validate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":           true,
				"would_outcome":   "unmatched_work",
				"work_registered": false,
				"request_id":      "req_cli_val",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(dir, "config.yaml")
	cfgYAML := "database:\n  path: " + dbPath + "\n" +
		"extrasdb:\n  base_url: " + srv.URL + "\n  requests_per_second: 100\n  burst: 20\n  max_retries: 0\n" +
		"catalogue:\n  shows_file: " + showsFile + "\n  initial_limit: 10\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EXTRASDB_PRODUCER_TOKEN", "cli-test-secret-xyz")

	runCmd := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append([]string{"--config", cfgPath}, args...)
		if err := Run(context.Background(), full, &out, &errBuf); err != nil {
			t.Fatalf("cli %v failed: %v\nstderr: %s\nstdout: %s", args, err, errBuf.String(), out.String())
		}
		return out.String()
	}

	// 1. version --json
	vOut := runCmd("version", "--json")
	if !strings.Contains(vOut, Version) {
		t.Fatalf("expected version %q in %s", Version, vOut)
	}

	// 2. init
	runCmd("init")

	// 3. doctor (must never leak token)
	dOut := runCmd("doctor", "--json")
	if strings.Contains(dOut, "cli-test-secret-xyz") || !strings.Contains(dOut, `"extrasdb_reachable": true`) {
		t.Fatalf("unexpected doctor output: %s", dOut)
	}

	// 4. catalogue import + bootstrap offline
	impOut := runCmd("catalogue", "import", showsFile)
	if !strings.Contains(impOut, "Imported 10 catalogue shows") {
		t.Fatalf("unexpected import output: %s", impOut)
	}
	bsOut := runCmd("bootstrap", "--limit", "10", "--fixture-metadata", metaFile)
	if !strings.Contains(bsOut, "Bootstrapped 10 works") {
		t.Fatalf("unexpected bootstrap output: %s", bsOut)
	}

	// 5. discover fixture & discover tmdb (offline fixture mode)
	fOut := runCmd("discover", "--provider", "fixture", "--file", fixtureFile)
	if !strings.Contains(fOut, "discover (fixture") {
		t.Fatalf("unexpected fixture discover output: %s", fOut)
	}
	tOut := runCmd("discover", "--provider", "tmdb", "--fixture-metadata", metaFile)
	if !strings.Contains(tOut, "discover (tmdb fixture)") {
		t.Fatalf("unexpected tmdb fixture discover output: %s", tOut)
	}

	// 6. match + classify + review + status
	mOut := runCmd("match")
	if !strings.Contains(mOut, "match completed") {
		t.Fatalf("unexpected match output: %s", mOut)
	}
	rOut := runCmd("review", "--bucket", "all", "--limit", "5")
	if !strings.Contains(rOut, "Review Candidates") {
		t.Fatalf("unexpected review output: %s", rOut)
	}
	sOut := runCmd("status", "--json")
	if !strings.Contains(sOut, `"catalogue_works": 10`) {
		t.Fatalf("unexpected status JSON: %s", sOut)
	}

	// 7. submit (default dry-run!)
	subOut := runCmd("submit")
	if !strings.Contains(subOut, "submit (DRY-RUN)") {
		t.Fatalf("expected default submit mode DRY-RUN, got: %s", subOut)
	}

	// 8. report --out-dir & check zero restricted raw metadata in CSV
	repOut := runCmd("report", "--out-dir", reportDir)
	if !strings.Contains(repOut, "ExtrasDB Indexer Pilot Report") {
		t.Fatalf("unexpected report output: %s", repOut)
	}
	csvBytes, err := os.ReadFile(filepath.Join(reportDir, "review-candidates.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(csvBytes), "raw_metadata_json") {
		t.Fatal("review CSV must exclude restricted raw_metadata_json")
	}

	// 9. prune-expired
	pOut := runCmd("prune-expired")
	if !strings.Contains(pOut, "prune-expired completed") {
		t.Fatalf("unexpected prune output: %s", pOut)
	}

	// 10. youtube disabled policy check when discover --channel ThinkStory run without live_enabled
	var dummyOut, dummyErr bytes.Buffer
	err = Run(context.Background(), []string{"--config", cfgPath, "discover", "--channel", "ThinkStory"}, &dummyOut, &dummyErr)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "disabled") {
		t.Fatalf("expected live YouTube disabled error, got %v", err)
	}

	// 11. catalogue generate + live TMDB discover with official-only / skip-promos flags
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discover/movie":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 693134, "title": "Dune: Part Two", "release_date": "2024-02-27"},
				},
			})
		case "/movie/693134":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           693134,
				"title":        "Dune: Part Two",
				"release_date": "2024-02-27",
				"videos": map[string]any{
					"results": []map[string]any{
						{"key": "stuBts00001", "name": "Creating the Sandworms", "site": "YouTube", "type": "Behind the Scenes", "iso_639_1": "en", "official": true},
						{"key": "stuTrl00002", "name": "Official Trailer", "site": "YouTube", "type": "Trailer", "iso_639_1": "en", "official": true},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	tmdbCfgPath := filepath.Join(dir, "tmdb_config.yaml")
	tmdbDBPath := filepath.Join(dir, "tmdb_idx.db")
	genYAMLOut := filepath.Join(dir, "studio_shows.yaml")
	tmdbCfg := "database:\n  path: " + tmdbDBPath + "\n" +
		"extrasdb:\n  base_url: " + srv.URL + "\n" +
		"providers:\n  tmdb:\n    base_url: " + tmdbSrv.URL + "\n"
	if err := os.WriteFile(tmdbCfgPath, []byte(tmdbCfg), 0o640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMDB_API_KEY", "mock-tmdb-key")

	var out bytes.Buffer
	if err := Run(context.Background(), []string{"--config", tmdbCfgPath, "catalogue", "generate", "--kind", "movie", "--strategy", "popularity", "--limit", "5", "--out", genYAMLOut}, &out, &dummyErr); err != nil {
		t.Fatalf("catalogue generate failed: %v", err)
	}
	if err := Run(context.Background(), []string{"--config", tmdbCfgPath, "catalogue", "import", genYAMLOut}, &out, &dummyErr); err != nil {
		t.Fatalf("catalogue import generated failed: %v", err)
	}
	out.Reset()
	if err := Run(context.Background(), []string{"--config", tmdbCfgPath, "discover", "--provider", "tmdb", "--live", "--official-only", "--skip-promos"}, &out, &dummyErr); err != nil {
		t.Fatalf("discover --live failed: %v", err)
	}
	if !strings.Contains(out.String(), "discover (tmdb live): imported=1") {
		t.Fatalf("expected 1 filtered studio video imported, got: %s", out.String())
	}

	// 12. reindex [--dry-run default] [--limit N] [--json] [--apply]
	var reindexOut bytes.Buffer
	seedFeedPath := filepath.Join(dir, "reindex_feed.jsonl")
	seedLine := `{"id":"clipV2Test1","url":"https://www.youtube.com/watch?v=clipV2Test1","title":"From the Vault","channel":"TestChan","published_at":"2024-05-01T00:00:00Z","source_ref":"feed"}` + "\n"
	if err := os.WriteFile(seedFeedPath, []byte(seedLine), 0o640); err != nil {
		t.Fatal(err)
	}
	runCmd("discover", "--provider", "jsonl", "--file", seedFeedPath)
	if err := Run(context.Background(), []string{"--config", cfgPath, "reindex", "--limit", "1", "--json"}, &reindexOut, &dummyErr); err != nil {
		t.Fatalf("reindex --limit 1 --json failed: %v", err)
	}
	var reindexPayload struct {
		DryRun    bool `json:"dry_run"`
		Evaluated int  `json:"evaluated"`
	}
	if err := json.Unmarshal(reindexOut.Bytes(), &reindexPayload); err != nil {
		t.Fatalf("invalid reindex JSON %q: %v", reindexOut.String(), err)
	}
	if !reindexPayload.DryRun || reindexPayload.Evaluated != 1 {
		t.Fatalf("expected dry_run=true evaluated=1, got %+v", reindexPayload)
	}

	reindexApply := runCmd("reindex", "--apply")
	if !strings.Contains(reindexApply, "reindex (dry_run=false)") {
		t.Fatalf("expected dry_run=false on --apply, got: %s", reindexApply)
	}
}
