package bench

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/pipeline"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// BenchReport holds exact measured scalability timings, throughput, and memory footprint.
type BenchReport struct {
	Shows              int     `json:"shows"`
	Episodes           int     `json:"episodes"`
	Candidates         int     `json:"candidates"`
	BatchSize          int     `json:"batch_size"`
	SeedMS             int64   `json:"seed_ms"`
	MatchMS            int64   `json:"match_ms"`
	ThroughputPerSec   float64 `json:"throughput_per_sec"`
	Processed          int     `json:"processed"`
	Matched            int     `json:"matched"`
	Unmatched          int     `json:"unmatched"`
	HighConfidence     int     `json:"high_confidence"`
	ManualReview       int     `json:"manual_review"`
	Unresolved         int     `json:"unresolved"`
	HeapAllocMB        float64 `json:"heap_alloc_mb"`
	HeapInuseMB        float64 `json:"heap_inuse_mb"`
	RuntimeSysMB       float64 `json:"runtime_sys_mb"`
	ProcessRSSMB       float64 `json:"process_rss_mb"`
	PeakSQLiteDBSizeMB float64 `json:"sqlite_db_size_mb"`
}

// MeasureProcessRSSMB returns current process Resident Set Size in MiB using `ps -o rss=`,
// returning 0 if unavailable on the host OS.
func MeasureProcessRSSMB() float64 {
	cmd := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid()))
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kb / 1024.0
}

// RunScaleBenchmark populates synthetic scale data and benchmarks streaming match+classify execution.
func RunScaleBenchmark(ctx context.Context, dbPath string, params SeedParams, batchSize int) (*BenchReport, error) {
	cleanup := false
	if strings.TrimSpace(dbPath) == "" {
		dbPath = filepath.Join(os.TempDir(), fmt.Sprintf("extrasdb-bench-%d.db", time.Now().UnixNano()))
		cleanup = true
	}
	if cleanup {
		defer func() {
			_ = os.Remove(dbPath)
			_ = os.Remove(dbPath + "-wal")
			_ = os.Remove(dbPath + "-shm")
		}()
	}

	st, err := store.Open(ctx, dbPath, 10000)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()

	if batchSize <= 0 {
		batchSize = 500
	}

	seedStart := time.Now()
	if err := PopulateSyntheticScale(ctx, st, params); err != nil {
		return nil, fmt.Errorf("populate scale dataset: %w", err)
	}
	seedDur := time.Since(seedStart)

	cfg := config.Default()
	cfg.Database.Path = dbPath
	cfg.ExtrasDB.BaseURL = ""
	cfg.Pipeline.BatchSize = batchSize

	logger := logging.New("warn", "text", io.Discard)
	svc, err := pipeline.NewService(cfg, st, logger)
	if err != nil {
		return nil, err
	}

	matchStart := time.Now()
	mStats, err := svc.RunMatchAndClassify(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("benchmark match+classify: %w", err)
	}
	matchDur := time.Since(matchStart)

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var dbSizeMB float64
	if fi, err := os.Stat(dbPath); err == nil {
		dbSizeMB = float64(fi.Size()) / (1024 * 1024)
	}
	tps := 0.0
	if secs := matchDur.Seconds(); secs > 0 {
		tps = float64(mStats.Processed) / secs
	}

	return &BenchReport{
		Shows:              params.Shows,
		Episodes:           params.Episodes,
		Candidates:         params.Candidates,
		BatchSize:          batchSize,
		SeedMS:             seedDur.Milliseconds(),
		MatchMS:            matchDur.Milliseconds(),
		ThroughputPerSec:   tps,
		Processed:          mStats.Processed,
		Matched:            mStats.Matched,
		Unmatched:          mStats.Unmatched,
		HighConfidence:     mStats.HighConfidence,
		ManualReview:       mStats.ManualReview,
		Unresolved:         mStats.Unresolved,
		HeapAllocMB:        float64(ms.HeapAlloc) / (1024 * 1024),
		HeapInuseMB:        float64(ms.HeapInuse) / (1024 * 1024),
		RuntimeSysMB:       float64(ms.Sys) / (1024 * 1024),
		ProcessRSSMB:       MeasureProcessRSSMB(),
		PeakSQLiteDBSizeMB: dbSizeMB,
	}, nil
}

// FormatTerminal writes a concise human-readable benchmark report.
func FormatTerminal(w io.Writer, rep *BenchReport) error {
	_, err := fmt.Fprintf(w,
		"Scalability Benchmark (%d shows, %d episodes, %d candidates, batch=%d)\n"+
			"  Seed duration     : %d ms\n"+
			"  Match+classify    : %d ms (%.1f items/sec)\n"+
			"  Outcomes          : processed=%d matched=%d unmatched=%d high_conf=%d manual=%d unresolved=%d\n"+
			"  Memory footprint  : heap_alloc=%.2f MiB heap_inuse=%.2f MiB sys=%.2f MiB os_rss=%.2f MiB\n"+
			"  SQLite DB size    : %.2f MiB\n",
		rep.Shows, rep.Episodes, rep.Candidates, rep.BatchSize,
		rep.SeedMS,
		rep.MatchMS, rep.ThroughputPerSec,
		rep.Processed, rep.Matched, rep.Unmatched, rep.HighConfidence, rep.ManualReview, rep.Unresolved,
		rep.HeapAllocMB, rep.HeapInuseMB, rep.RuntimeSysMB, rep.ProcessRSSMB,
		rep.PeakSQLiteDBSizeMB,
	)
	return err
}
