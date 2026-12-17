package report

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// ShowReport summarizes indexer yield and coverage metrics for one curated show/movie.
type ShowReport struct {
	CatalogueItemID   int64    `json:"catalogue_item_id"`
	TMDBID            string   `json:"tmdb_id"`
	Kind              string   `json:"kind"`
	Title             string   `json:"title"`
	DiscoveredSeeded  int      `json:"resources_discovered"`
	Matched           int      `json:"matched_resources"`
	DuplicateMappings int      `json:"duplicate_resources"`
	EpisodeTargets    int      `json:"episode_level_coverage"`
	SeasonTargets     int      `json:"season_level_coverage"`
	MissingCategories []string `json:"missing_content_categories"`
	HighConfidence    int      `json:"high_confidence_candidates"`
	ManualReview      int      `json:"candidates_requiring_review"`
	Unresolved        int      `json:"unresolved_candidates"`
	RejectedRemote    int      `json:"rejected_associations"`
	DeferredV1        int      `json:"deferred_v1_candidates"`
}

// APIUsageStat summarizes daily API requests and quota units consumed.
type APIUsageStat struct {
	Provider string `json:"provider"`
	Bucket   string `json:"bucket"`
	DateUTC  string `json:"date_utc"`
	Requests int    `json:"requests_count"`
	Units    int    `json:"units_used"`
}

// PilotReport holds full aggregated metrics across all shows plus global unmatched/API/timing stats.
type PilotReport struct {
	GeneratedAt        string         `json:"generated_at"`
	TotalWorks         int            `json:"total_works"`
	TotalDiscovered    int            `json:"resources_discovered_total"`
	TotalMatched       int            `json:"resources_matched_total"`
	TotalUnmatched     int            `json:"resources_unmatched_total"`
	TotalQuarantined   int            `json:"resources_quarantined_total"`
	TotalDuplicates    int            `json:"duplicate_resources_total"`
	ProcessingMillis   int64          `json:"processing_time_ms"`
	Shows              []ShowReport   `json:"shows"`
	APIUsage           []APIUsageStat `json:"api_usage"`
	MissingCategories  []string       `json:"catalogue_missing_categories_summary,omitempty"`
	RestrictedExcluded bool           `json:"restricted_provider_fields_excluded"`
}

// GeneratePilotReport queries SQLite metrics without reading raw provider payloads.
func GeneratePilotReport(ctx context.Context, st *store.Store) (*PilotReport, error) {
	if st == nil {
		return nil, fmt.Errorf("store required")
	}
	db := st.DB()
	rep := &PilotReport{
		GeneratedAt:        time.Now().UTC().Format(time.RFC3339),
		RestrictedExcluded: true,
		APIUsage:           []APIUsageStat{},
	}

	works, err := st.ListCatalogueItems(ctx, false, 0)
	if err != nil {
		return nil, err
	}
	rep.TotalWorks = len(works)

	// Resource status counts globally.
	resRows, err := db.QueryContext(ctx, `SELECT processing_status, COUNT(1) FROM discovered_resources GROUP BY processing_status`)
	if err != nil {
		return nil, err
	}
	for resRows.Next() {
		var stStr string
		var cnt int
		if err := resRows.Scan(&stStr, &cnt); err != nil {
			_ = resRows.Close()
			return nil, err
		}
		rep.TotalDiscovered += cnt
		switch stStr {
		case "matched":
			rep.TotalMatched += cnt
		case "unmatched":
			rep.TotalUnmatched += cnt
		case "quarantined":
			rep.TotalQuarantined += cnt
		}
	}
	_ = resRows.Close()

	// Seeded discovered counts by catalogue item.
	seededByWork := map[int64]int{}
	sRows, err := db.QueryContext(ctx, `SELECT seed_catalogue_item_id, COUNT(1) FROM discovered_resources WHERE seed_catalogue_item_id IS NOT NULL GROUP BY seed_catalogue_item_id`)
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var id int64
		var cnt int
		if err := sRows.Scan(&id, &cnt); err == nil {
			seededByWork[id] = cnt
		}
	}
	_ = sRows.Close()

	// Per-work candidate stats.
	for _, w := range works {
		sr := ShowReport{
			CatalogueItemID:  w.ID,
			TMDBID:           w.ExternalID,
			Kind:             string(w.Kind),
			Title:            w.DisplayName,
			DiscoveredSeeded: seededByWork[w.ID],
		}

		cRows, err := db.QueryContext(ctx, `
			SELECT resource_id, target_scope, target_season, target_episode, category,
			       deferred_v1_category, decision_bucket, submission_state, remote_review_state
			FROM candidate_associations
			WHERE catalogue_item_id = ?`, w.ID)
		if err != nil {
			return nil, err
		}

		distinctResources := map[int64]struct{}{}
		epTargets := map[string]struct{}{}
		seasonTargets := map[int]struct{}{}
		seenCats := map[string]bool{}

		for cRows.Next() {
			var resID int64
			var scope, cat, bucket, subState, remState string
			var tSeason, tEp sql.NullInt64
			var deferred int
			if err := cRows.Scan(&resID, &scope, &tSeason, &tEp, &cat, &deferred, &bucket, &subState, &remState); err != nil {
				_ = cRows.Close()
				return nil, err
			}
			distinctResources[resID] = struct{}{}
			seenCats[cat] = true
			if deferred == 1 {
				sr.DeferredV1++
			}
			if scope == "episode" && tSeason.Valid && tEp.Valid {
				epTargets[fmt.Sprintf("%d:%d", tSeason.Int64, tEp.Int64)] = struct{}{}
			} else if scope == "season" && tSeason.Valid {
				seasonTargets[int(tSeason.Int64)] = struct{}{}
			}
			switch bucket {
			case string(domain.DecisionHighConfidence):
				sr.HighConfidence++
			case string(domain.DecisionManualReview):
				sr.ManualReview++
			case string(domain.DecisionUnresolved):
				sr.Unresolved++
			}
			if subState == "duplicate_remote" {
				sr.DuplicateMappings++
			}
			if remState == "rejected" || remState == "withdrawn" {
				sr.RejectedRemote++
			}
		}
		_ = cRows.Close()

		sr.Matched = len(distinctResources)
		if sr.DiscoveredSeeded == 0 {
			sr.DiscoveredSeeded = sr.Matched
		}
		sr.EpisodeTargets = len(epTargets)
		sr.SeasonTargets = len(seasonTargets)
		for _, expectedCat := range []string{"breakdown", "recap", "bloopers"} {
			if !seenCats[expectedCat] {
				sr.MissingCategories = append(sr.MissingCategories, expectedCat)
			}
		}
		rep.TotalDuplicates += sr.DuplicateMappings
		rep.Shows = append(rep.Shows, sr)
	}

	// API usage metrics.
	aRows, err := db.QueryContext(ctx, `SELECT provider, bucket, date_utc, requests_count, units_used FROM api_usage ORDER BY date_utc DESC, provider ASC, bucket ASC`)
	if err != nil {
		return nil, err
	}
	for aRows.Next() {
		var u APIUsageStat
		if err := aRows.Scan(&u.Provider, &u.Bucket, &u.DateUTC, &u.Requests, &u.Units); err == nil {
			rep.APIUsage = append(rep.APIUsage, u)
		}
	}
	_ = aRows.Close()

	// Total processing time across completed/interrupted jobs.
	jRows, err := db.QueryContext(ctx, `SELECT started_at, finished_at FROM processing_jobs WHERE finished_at != ''`)
	if err == nil {
		for jRows.Next() {
			var sStr, fStr string
			if err := jRows.Scan(&sStr, &fStr); err == nil {
				stT, err1 := time.Parse(time.RFC3339Nano, sStr)
				fnT, err2 := time.Parse(time.RFC3339Nano, fStr)
				if err1 == nil && err2 == nil && fnT.After(stT) {
					rep.ProcessingMillis += fnT.Sub(stT).Milliseconds()
				}
			}
		}
		_ = jRows.Close()
	}

	return rep, nil
}

// WriteTerminalSummary prints a readable tabular overview for operators.
func WriteTerminalSummary(w io.Writer, rep *PilotReport) error {
	if _, err := fmt.Fprintf(w, "ExtrasDB Indexer Pilot Report (%s)\n", rep.GeneratedAt); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "Works: %d | Discovered: %d | Matched: %d | Unmatched: %d | Quarantined: %d | Processing: %dms\n\n",
		rep.TotalWorks, rep.TotalDiscovered, rep.TotalMatched, rep.TotalUnmatched, rep.TotalQuarantined, rep.ProcessingMillis)
	_, _ = fmt.Fprintf(w, "%-24s %-7s %5s %5s %4s %4s %4s %4s %4s %4s  %s\n",
		"SHOW", "TMDB", "DISC", "MTCH", "EP", "SEA", "HI", "REV", "REJ", "DUP", "MISSING_CATS")
	_, _ = fmt.Fprintf(w, "%s\n", strings.Repeat("-", 96))
	for _, s := range rep.Shows {
		missing := "-"
		if len(s.MissingCategories) > 0 {
			missing = strings.Join(s.MissingCategories, ",")
		}
		_, _ = fmt.Fprintf(w, "%-24s %-7s %5d %5d %4d %4d %4d %4d %4d %4d  %s\n",
			truncate(s.Title, 24), s.TMDBID, s.DiscoveredSeeded, s.Matched,
			s.EpisodeTargets, s.SeasonTargets, s.HighConfidence, s.ManualReview, s.RejectedRemote, s.DuplicateMappings, missing)
	}
	return nil
}

// WriteMarkdown exports a Markdown report cleanly excluding raw provider payloads.
func WriteMarkdown(path string, rep *PilotReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# ExtrasDB Indexer Pilot Report\n\n")
	fmt.Fprintf(&b, "- Generated: `%s`\n", rep.GeneratedAt)
	fmt.Fprintf(&b, "- Works: **%d** · Discovered: **%d** · Matched: **%d** · Unmatched: **%d** · Quarantined: **%d** · Processing Time: **%d ms**\n",
		rep.TotalWorks, rep.TotalDiscovered, rep.TotalMatched, rep.TotalUnmatched, rep.TotalQuarantined, rep.ProcessingMillis)
	b.WriteString("- Restricted provider fields excluded: `true`\n\n")

	b.WriteString("| Show | TMDB | Discovered | Matched | Ep Cov | Season Cov | High (>=0.95) | Review (0.75-0.94) | Rejected | Duplicates | Missing Categories |\n")
	b.WriteString("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|\n")
	for _, s := range rep.Shows {
		missing := "none"
		if len(s.MissingCategories) > 0 {
			missing = strings.Join(s.MissingCategories, ", ")
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %d | %d | %d | %d | %d | %s |\n",
			s.Title, s.TMDBID, s.DiscoveredSeeded, s.Matched, s.EpisodeTargets, s.SeasonTargets,
			s.HighConfidence, s.ManualReview, s.RejectedRemote, s.DuplicateMappings, missing)
	}
	if len(rep.APIUsage) > 0 {
		b.WriteString("\n## API Usage\n\n| Provider | Bucket | Date (UTC) | Requests | Units |\n|---|---|---|---:|---:|\n")
		for _, u := range rep.APIUsage {
			fmt.Fprintf(&b, "| %s | %s | %s | %d | %d |\n", u.Provider, u.Bucket, u.DateUTC, u.Requests, u.Units)
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o640)
}

// WriteJSON exports structured report JSON without restricted raw provider payloads.
func WriteJSON(path string, rep *PilotReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o640)
}

// WriteReviewCSV exports candidates needing manual review (or all candidates) using strictly
// non-restricted fields (never exporting raw_metadata_json, descriptions, or raw API blobs).
func WriteReviewCSV(ctx context.Context, st *store.Store, path string, reviewBucketOnly bool) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return 0, err
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	cw := csv.NewWriter(f)
	header := []string{
		"candidate_id", "tmdb_kind", "tmdb_id", "work_title",
		"target_scope", "target_season", "target_episode",
		"extrasdb_category", "subcategory", "deferred_v1",
		"canonical_url", "creator", "language",
		"spoiler_status", "spoiler_season", "spoiler_episode", "spoiler_uncertainty",
		"media_confidence", "target_confidence", "category_confidence", "spoiler_confidence", "composite_confidence",
		"decision_bucket", "submission_state", "remote_review_state", "evidence",
	}
	if err := cw.Write(header); err != nil {
		return 0, err
	}

	written := 0
	var afterID int64
	for {
		views, err := st.ListCandidatesAfterID(ctx, afterID, 250, nil)
		if err != nil {
			return written, err
		}
		if len(views) == 0 {
			break
		}
		for _, v := range views {
			afterID = v.Candidate.ID
			c := v.Candidate
			if reviewBucketOnly && c.DecisionBucket != domain.DecisionManualReview && !c.DeferredV1Category {
				continue
			}
			sigs, _ := st.LoadCandidateEvidence(ctx, c.ID)
			var sigTexts []string
			for _, s := range sigs {
				sigTexts = append(sigTexts, s.Text)
			}
			sort.Strings(sigTexts)

			row := []string{
				fmt.Sprintf("%d", c.ID),
				string(v.WorkKind),
				v.WorkExternalID,
				v.WorkTitle,
				string(c.Target.Scope),
				optIntStr(c.Target.Season),
				optIntStr(c.Target.Episode),
				string(c.Category),
				string(c.Subcategory),
				fmt.Sprintf("%t", c.DeferredV1Category),
				v.ResourceURL,
				v.ResourceCreator,
				v.ResourceLang,
				string(c.Spoilers.Status),
				optIntStr(c.Spoilers.Season),
				optIntStr(c.Spoilers.Episode),
				c.SpoilerUncertainty,
				fmt.Sprintf("%.3f", c.MediaConfidence),
				fmt.Sprintf("%.3f", c.TargetConfidence),
				fmt.Sprintf("%.3f", c.CategoryConfidence),
				fmt.Sprintf("%.3f", c.SpoilerConfidence),
				fmt.Sprintf("%.3f", c.CompositeConfidence),
				string(c.DecisionBucket),
				c.SubmissionState,
				c.RemoteReviewState,
				strings.Join(sigTexts, "; "),
			}
			if err := cw.Write(row); err != nil {
				return written, err
			}
			written++
		}
		if len(views) < 250 {
			break
		}
	}
	cw.Flush()
	return written, cw.Error()
}

func optIntStr(p *int) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%d", *p)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
