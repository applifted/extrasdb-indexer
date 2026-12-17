package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/extrasdb"
	"github.com/applifted/extrasdb-indexer/internal/httpx"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// httpClientAlias avoids colliding with local stdlib import issues if needed.
type httpClientAlias = http.Client

// SubmitOptions controls dry-run vs live submission and minimum review threshold.
type SubmitOptions struct {
	Execute       bool
	ConfirmRemote bool
	IncludeReview bool
	KeyPrefix     string
	RegisterWorks bool
}

// SubmitStats records submission outcomes cleanly.
type SubmitStats struct {
	DryRun             bool `json:"dry_run"`
	Inspected          int  `json:"inspected"`
	DryRunValid        int  `json:"dry_run_valid"`
	DryRunWouldCreate  int  `json:"dry_run_would_create"`
	Submitted          int  `json:"submitted"`
	Duplicates         int  `json:"duplicates"`
	SkippedLocked      int  `json:"skipped_locked"`
	SkippedDeferred    int  `json:"skipped_deferred"`
	SkippedUnresolved  int  `json:"skipped_unresolved"`
	SkippedDisabled    int  `json:"skipped_disabled"`
	RetryableScheduled int  `json:"retryable_scheduled"`
	Quarantined        int  `json:"quarantined"`
}

// RunSubmit validates or submits eligible candidates to ExtrasDB over HTTP cleanly.
func (s *Service) RunSubmit(ctx context.Context, opts SubmitOptions) (SubmitStats, error) {
	dryRun := !opts.Execute
	stats := SubmitStats{DryRun: dryRun}

	if s.Client == nil {
		return stats, errors.New("extrasdb.base_url not configured")
	}

	isLocal := isLocalOrigin(s.Cfg.ExtrasDB.BaseURL)
	if !dryRun && !isLocal && s.Cfg.ExtrasDB.DryRunDefaultRemote && !opts.ConfirmRemote {
		return stats, fmt.Errorf("refusing non-dry-run submission to remote ExtrasDB %s without --confirm-remote", s.Cfg.ExtrasDB.BaseURL)
	}

	if opts.KeyPrefix == "" {
		opts.KeyPrefix = "idx"
	}

	jobID, err := s.Store.StartJob(ctx, "submit")
	if err != nil {
		return stats, err
	}
	jobStatus := "completed"
	var lastID int64
	defer func() {
		_ = s.Store.FinishJob(context.Background(), jobID, jobStatus, lastID, stats.Inspected, 0, stats.Submitted, stats.Quarantined+stats.RetryableScheduled, "{}")
	}()

	epsByWork := map[int64][]domain.EpisodeRecord{}
	if allEps, err := s.Store.ListEpisodesForWork(ctx, 0); err == nil {
		for _, ep := range allEps {
			epsByWork[ep.CatalogueItemID] = append(epsByWork[ep.CatalogueItemID], ep)
		}
	}

	// Pre-register enabled works when requested (and executing live or preparing validate checks).
	registeredWorks := map[int64]bool{}
	if opts.RegisterWorks && !dryRun {
		items, err := s.Store.ListCatalogueItems(ctx, true, 0)
		if err != nil {
			jobStatus = "failed"
			return stats, err
		}
		for _, item := range items {
			if _, err := s.Client.RegisterWorkWithEpisodes(ctx, item, epsByWork[item.ID]); err != nil {
				s.Logger.Warn("register work failed", "tmdb_id", item.ExternalID, "error", err.Error())
			} else {
				registeredWorks[item.ID] = true
			}
		}
	}

	worksByID := map[int64]domain.CatalogueItem{}
	if items, err := s.Store.ListCatalogueItems(ctx, false, 0); err == nil {
		for _, it := range items {
			worksByID[it.ID] = it
		}
	}

	batchSize := s.Cfg.Pipeline.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}

	states := []string{"pending_local", "dry_run_ok"}
	for {
		if ctx.Err() != nil {
			jobStatus = "interrupted"
			return stats, ctx.Err()
		}

		views, err := s.Store.ListCandidatesAfterID(ctx, lastID, batchSize, states)
		if err != nil {
			jobStatus = "failed"
			return stats, err
		}
		if len(views) == 0 {
			break
		}

		for _, cv := range views {
			lastID = cv.Candidate.ID
			stats.Inspected++
			c := cv.Candidate

			if c.HumanOverrideLocked || c.HumanCorrected {
				stats.SkippedLocked++
				continue
			}
			if c.DeferredV1Category {
				stats.SkippedDeferred++
				continue
			}
			if c.RemoteResourceDisabled {
				stats.SkippedDisabled++
				continue
			}
			if c.DecisionBucket == domain.DecisionUnresolved {
				stats.SkippedUnresolved++
				continue
			}
			if c.DecisionBucket == domain.DecisionManualReview && !opts.IncludeReview {
				continue
			}

			signals, _ := s.Store.LoadCandidateEvidence(ctx, c.ID)
			payload := extrasdb.BuildCandidatePayload(cv, signals, "extrasdb-indexer")
			idemKey, payloadHash, err := extrasdb.ComputeIdempotencyKey(opts.KeyPrefix, payload)
			if err != nil {
				return stats, err
			}

			if dryRun {
				valRes, err := s.Client.ValidateCandidate(ctx, payload)
				if err != nil {
					if apiErr, ok := err.(*extrasdb.APIError); ok && apiErr.Permanent {
						stats.Quarantined++
						_ = s.Store.RecordFailure(ctx, "validate", "candidate", c.ID, "", apiErr.Code, apiErr.Message, true, time.Hour)
						continue
					}
					stats.RetryableScheduled++
					_ = s.Store.RecordFailure(ctx, "validate", "candidate", c.ID, "", "TRANSIENT", err.Error(), false, 30*time.Second)
					continue
				}
				stats.DryRunValid++
				if valRes.WouldOutcome == "create" || valRes.WouldOutcome == "unmatched_work" {
					stats.DryRunWouldCreate++
				}
				subState := "dry_run_ok"
				remID := ""
				if valRes.WouldOutcome == "existing" && valRes.ExistingMapping != nil {
					subState = "duplicate_remote"
					remID = valRes.ExistingMapping.ID
					stats.Duplicates++
				} else if valRes.ResourceDisabled {
					subState = "quarantined"
				}
				_ = s.Store.RecordSubmission(ctx, struct {
					CandidateID     int64
					IdempotencyKey  string
					PayloadHash     string
					DryRun          bool
					HTTPStatus      int
					Outcome         string
					RemoteMappingID string
					SubmissionState string
					RequestID       string
					ResponseExcerpt string
				}{
					CandidateID:     c.ID,
					IdempotencyKey:  idemKey,
					PayloadHash:     payloadHash,
					DryRun:          true,
					HTTPStatus:      200,
					Outcome:         "dry_run:" + valRes.WouldOutcome,
					RemoteMappingID: remID,
					SubmissionState: subState,
					RequestID:       valRes.RequestID,
				})
				if valRes.ExistingMapping != nil && (valRes.ExistingMapping.ReviewState == "approved" || valRes.ExistingMapping.ReviewState == "rejected" || valRes.ExistingMapping.ReviewState == "withdrawn" || valRes.ResourceDisabled) {
					_, _ = s.Store.ApplyRemoteSyncState(ctx, valRes.ExistingMapping.ID, valRes.ExistingMapping.ReviewState, valRes.ExistingMapping.Version, valRes.ResourceDisabled)
				}
				if valRes.ResourceDisabled {
					stats.SkippedDisabled++
				}
				continue
			}

			if err := s.submitOneCandidate(ctx, cv, worksByID, epsByWork, registeredWorks, idemKey, payloadHash, payload, &stats); err != nil {
				return stats, err
			}
		}

		if len(views) < batchSize {
			break
		}
	}

	return stats, nil
}

func (s *Service) submitOneCandidate(
	ctx context.Context,
	cv store.CandidateView,
	worksByID map[int64]domain.CatalogueItem,
	epsByWork map[int64][]domain.EpisodeRecord,
	registeredWorks map[int64]bool,
	idemKey, payloadHash string,
	payload extrasdb.CandidatePayload,
	stats *SubmitStats,
) error {
	c := cv.Candidate
	subRes, err := s.Client.SubmitCandidate(ctx, idemKey, payload)
	if err != nil {
		if apiErr, ok := err.(*extrasdb.APIError); ok && apiErr.HTTPStatus == 422 && apiErr.Code == "UNMATCHED_WORK" && !registeredWorks[c.CatalogueItemID] {
			if work, exists := worksByID[c.CatalogueItemID]; exists {
				if _, regErr := s.Client.RegisterWorkWithEpisodes(ctx, work, epsByWork[work.ID]); regErr == nil {
					registeredWorks[c.CatalogueItemID] = true
					subRes, err = s.Client.SubmitCandidate(ctx, idemKey, payload)
				}
			}
		}
	}

	if err != nil {
		var apiErr *extrasdb.APIError
		if errors.As(err, &apiErr) {
			_ = s.Store.RecordSubmission(ctx, struct {
				CandidateID     int64
				IdempotencyKey  string
				PayloadHash     string
				DryRun          bool
				HTTPStatus      int
				Outcome         string
				RemoteMappingID string
				SubmissionState string
				RequestID       string
				ResponseExcerpt string
			}{
				CandidateID:     c.ID,
				IdempotencyKey:  idemKey,
				PayloadHash:     payloadHash,
				DryRun:          false,
				HTTPStatus:      apiErr.HTTPStatus,
				Outcome:         "error:" + apiErr.Code,
				SubmissionState: ternaryState(apiErr.Permanent, "quarantined", ""),
				RequestID:       apiErr.RequestID,
				ResponseExcerpt: apiErr.Message,
			})
			if apiErr.Permanent {
				stats.Quarantined++
				_ = s.Store.RecordFailure(ctx, "submit", "candidate", c.ID, string(mustMarshal(payload)), apiErr.Code, apiErr.Message, true, 24*time.Hour)
			} else {
				stats.RetryableScheduled++
				delay := 30 * time.Second
				if apiErr.RetryAfter > delay {
					delay = apiErr.RetryAfter
				}
				_ = s.Store.RecordFailure(ctx, "submit", "candidate", c.ID, string(mustMarshal(payload)), apiErr.Code, apiErr.Message, false, delay)
			}
			return nil
		}

		stats.RetryableScheduled++
		_ = s.Store.RecordFailure(ctx, "submit", "candidate", c.ID, string(mustMarshal(payload)), "NETWORK", err.Error(), false, 30*time.Second)
		return nil
	}

	subState := "submitted"
	if subRes.Outcome == "existing" {
		subState = "duplicate_remote"
		stats.Duplicates++
	} else {
		stats.Submitted++
	}

	if err := s.Store.RecordSubmission(ctx, struct {
		CandidateID     int64
		IdempotencyKey  string
		PayloadHash     string
		DryRun          bool
		HTTPStatus      int
		Outcome         string
		RemoteMappingID string
		SubmissionState string
		RequestID       string
		ResponseExcerpt string
	}{
		CandidateID:     c.ID,
		IdempotencyKey:  idemKey,
		PayloadHash:     payloadHash,
		DryRun:          false,
		HTTPStatus:      subRes.HTTPStatus,
		Outcome:         subRes.Outcome,
		RemoteMappingID: subRes.Mapping.ID,
		SubmissionState: subState,
		RequestID:       subRes.RequestID,
	}); err != nil {
		return err
	}

	// Respect existing remote human-reviewed state immediately (never resurrect approved/rejected/withdrawn)!
	if subRes.Mapping.ReviewState == "approved" || subRes.Mapping.ReviewState == "rejected" || subRes.Mapping.ReviewState == "withdrawn" {
		_, _ = s.Store.ApplyRemoteSyncState(ctx, subRes.Mapping.ID, subRes.Mapping.ReviewState, subRes.Mapping.Version, false)
	}
	_ = s.Store.ClearFailure(ctx, "submit", "candidate", c.ID)
	return nil
}

// SyncStats reports synchronization outcomes with ExtrasDB.
type SyncStats struct {
	WorksChecked   int `json:"works_checked"`
	RemoteMappings int `json:"remote_mappings"`
	LocalUpdated   int `json:"local_updated"`
	HumanLocked    int `json:"human_locked"`
}

// RunSync polls GET /internal/v1/candidates across configured works and locks human review decisions locally.
func (s *Service) RunSync(ctx context.Context) (SyncStats, error) {
	var stats SyncStats
	if s.Client == nil {
		return stats, errors.New("extrasdb.base_url not configured")
	}

	items, err := s.Store.ListCatalogueItems(ctx, true, 0)
	if err != nil {
		return stats, err
	}

	seenRemoteIDs := make(map[string]bool)

	// Pull moderation decisions/corrections first when supported by the token & server.
	offset := 0
	for {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		modResp, modErr := s.Client.ListModerationMappings(ctx, extrasdb.ModerationMappingsQuery{
			Status: "all",
			Limit:  100,
			Offset: offset,
		})
		if modErr != nil {
			var apiErr *extrasdb.APIError
			if errors.As(modErr, &apiErr) && (apiErr.HTTPStatus == 401 || apiErr.HTTPStatus == 403 || apiErr.HTTPStatus == 404) {
				s.Logger.Debug("moderation mappings endpoint skipped cleanly", "http_status", apiErr.HTTPStatus)
				break
			}
			return stats, modErr
		}
		for _, m := range modResp.Items {
			seenRemoteIDs[m.ID] = true
			stats.RemoteMappings++
			disabled := strings.EqualFold(m.Resource.Availability, "disabled")
			correctedFrom := ""
			if m.CorrectedFromID != nil {
				correctedFrom = strings.TrimSpace(*m.CorrectedFromID)
			}
			supersededBy := ""
			if m.SupersededByID != nil {
				supersededBy = strings.TrimSpace(*m.SupersededByID)
			}
			if m.HumanCorrected || correctedFrom != "" || supersededBy != "" {
				rows, err := s.Store.MarkCandidateHumanCorrected(ctx, m.ID, m.ReviewState, m.Version, disabled)
				if err != nil {
					return stats, err
				}
				stats.LocalUpdated += int(rows)
				stats.HumanLocked += int(rows)
				if correctedFrom != "" && !seenRemoteIDs[correctedFrom] {
					seenRemoteIDs[correctedFrom] = true
					rowsOrig, err := s.Store.MarkCandidateHumanCorrected(ctx, correctedFrom, "withdrawn", m.Version, disabled)
					if err != nil {
						return stats, err
					}
					stats.LocalUpdated += int(rowsOrig)
					stats.HumanLocked += int(rowsOrig)
				}
				continue
			}

			rows, err := s.Store.ApplyRemoteSyncState(ctx, m.ID, m.ReviewState, m.Version, disabled)
			if err != nil {
				return stats, err
			}
			if rows > 0 {
				stats.LocalUpdated += int(rows)
				if m.ReviewState == "approved" || m.ReviewState == "rejected" || m.ReviewState == "withdrawn" || disabled {
					stats.HumanLocked += int(rows)
				}
			}
		}
		if modResp.NextOffset == nil || *modResp.NextOffset <= offset {
			break
		}
		offset = *modResp.NextOffset
	}

	for _, item := range items {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		stats.WorksChecked++
		cursor := ""
		for {
			resp, err := s.Client.ListExistingCandidates(ctx, string(item.Kind), item.ExternalID, "", 50, cursor)
			if err != nil {
				return stats, err
			}
			for _, m := range resp.Items {
				if seenRemoteIDs[m.ID] {
					continue
				}
				seenRemoteIDs[m.ID] = true
				stats.RemoteMappings++
				disabled := strings.EqualFold(m.Resource.Availability, "disabled")
				correctedFrom := ""
				if m.CorrectedFromID != nil {
					correctedFrom = strings.TrimSpace(*m.CorrectedFromID)
				}
				supersededBy := ""
				if m.SupersededByID != nil {
					supersededBy = strings.TrimSpace(*m.SupersededByID)
				}
				if m.HumanCorrected || correctedFrom != "" || supersededBy != "" {
					rows, err := s.Store.MarkCandidateHumanCorrected(ctx, m.ID, m.ReviewState, m.Version, disabled)
					if err != nil {
						return stats, err
					}
					stats.LocalUpdated += int(rows)
					stats.HumanLocked += int(rows)
					continue
				}
				rows, err := s.Store.ApplyRemoteSyncState(ctx, m.ID, m.ReviewState, m.Version, disabled)
				if err != nil {
					return stats, err
				}
				if rows > 0 {
					stats.LocalUpdated += int(rows)
					if m.ReviewState == "approved" || m.ReviewState == "rejected" || m.ReviewState == "withdrawn" || disabled {
						stats.HumanLocked += int(rows)
					}
				}
			}
			if resp.NextCursor == nil || *resp.NextCursor == "" {
				break
			}
			cursor = *resp.NextCursor
		}
	}

	// Fallback check only on local mappings missed in paginated active-work sweeps (avoids N+1 rate-limit hits).
	var afterID int64
	for {
		views, err := s.Store.ListCandidatesAfterID(ctx, afterID, 250, []string{"submitted", "duplicate_remote"})
		if err != nil || len(views) == 0 {
			break
		}
		for _, cv := range views {
			afterID = cv.Candidate.ID
			if cv.Candidate.RemoteMappingID == "" || seenRemoteIDs[cv.Candidate.RemoteMappingID] {
				continue
			}
			detail, err := s.Client.GetCandidateStatus(ctx, cv.Candidate.RemoteMappingID)
			if err != nil {
				continue
			}
			disabled := strings.EqualFold(detail.Resource.Availability, "disabled")
			hasHumanCorrection := detail.HumanCorrected ||
				(detail.CorrectedFromID != nil && strings.TrimSpace(*detail.CorrectedFromID) != "") ||
				(detail.SupersededByID != nil && strings.TrimSpace(*detail.SupersededByID) != "")
			if hasHumanCorrection {
				rows, _ := s.Store.MarkCandidateHumanCorrected(ctx, detail.ID, detail.ReviewState, detail.Version, disabled)
				stats.LocalUpdated += int(rows)
				stats.HumanLocked += int(rows)
			} else if detail.ReviewState != cv.Candidate.RemoteReviewState || detail.Version != cv.Candidate.RemoteVersion || disabled != cv.Candidate.RemoteResourceDisabled {
				rows, _ := s.Store.ApplyRemoteSyncState(ctx, detail.ID, detail.ReviewState, detail.Version, disabled)
				stats.LocalUpdated += int(rows)
			}
		}
		if len(views) < 250 {
			break
		}
	}

	return stats, nil
}

// RetryStats reports retry-failed outcomes.
type RetryStats struct {
	Attempted   int `json:"attempted"`
	Succeeded   int `json:"succeeded"`
	Rescheduled int `json:"rescheduled"`
	Quarantined int `json:"quarantined"`
}

// RunRetryFailed retries unquarantined transient submission failures respecting Retry-After and max retries.
func (s *Service) RunRetryFailed(ctx context.Context, confirmRemote bool) (RetryStats, error) {
	var stats RetryStats
	if s.Client == nil {
		return stats, errors.New("extrasdb.base_url not configured")
	}
	if !isLocalOrigin(s.Cfg.ExtrasDB.BaseURL) && s.Cfg.ExtrasDB.DryRunDefaultRemote && !confirmRemote {
		return stats, fmt.Errorf("refusing retry-failed against remote %s without --confirm-remote", s.Cfg.ExtrasDB.BaseURL)
	}

	nowISO := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	ops, err := s.Store.ListRetryableFailures(ctx, nowISO, 100)
	if err != nil {
		return stats, err
	}

	policy := httpx.DefaultRetryPolicy()
	for _, op := range ops {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if op.OpType != "submit" || op.ObjectType != "candidate" {
			continue
		}
		if blocked, bErr := s.Store.IsCandidateSubmitBlocked(ctx, op.ObjectID); bErr == nil && blocked {
			_ = s.Store.ClearFailure(ctx, op.OpType, op.ObjectType, op.ObjectID)
			continue
		}
		stats.Attempted++

		var payload extrasdb.CandidatePayload
		if err := json.Unmarshal([]byte(op.PayloadJSON), &payload); err != nil {
			stats.Quarantined++
			_ = s.Store.RecordFailure(ctx, op.OpType, op.ObjectType, op.ObjectID, op.PayloadJSON, "CORRUPT_PAYLOAD", err.Error(), true, 24*time.Hour)
			continue
		}

		idemKey, payloadHash, err := extrasdb.ComputeIdempotencyKey("idx", payload)
		if err != nil {
			return stats, err
		}

		subRes, err := s.Client.SubmitCandidate(ctx, idemKey, payload)
		if err != nil {
			var apiErr *extrasdb.APIError
			perm := false
			errCode := "NETWORK"
			delay := policy.ComputeBackoff(op.RetryCount, "")
			if errors.As(err, &apiErr) {
				perm = apiErr.Permanent
				errCode = apiErr.Code
				if apiErr.RetryAfter > delay {
					delay = apiErr.RetryAfter
				}
			}
			_ = s.Store.RecordFailure(ctx, op.OpType, op.ObjectType, op.ObjectID, op.PayloadJSON, errCode, err.Error(), perm, delay)
			if perm || op.RetryCount+1 >= op.MaxRetries {
				stats.Quarantined++
				_ = s.Store.RecordSubmission(ctx, struct {
					CandidateID     int64
					IdempotencyKey  string
					PayloadHash     string
					DryRun          bool
					HTTPStatus      int
					Outcome         string
					RemoteMappingID string
					SubmissionState string
					RequestID       string
					ResponseExcerpt string
				}{
					CandidateID:     op.ObjectID,
					IdempotencyKey:  idemKey,
					PayloadHash:     payloadHash,
					DryRun:          false,
					HTTPStatus:      0,
					Outcome:         "quarantined:" + errCode,
					SubmissionState: "quarantined",
					ResponseExcerpt: err.Error(),
				})
			} else {
				stats.Rescheduled++
			}
			continue
		}

		subState := "submitted"
		if subRes.Outcome == "existing" {
			subState = "duplicate_remote"
		}
		_ = s.Store.RecordSubmission(ctx, struct {
			CandidateID     int64
			IdempotencyKey  string
			PayloadHash     string
			DryRun          bool
			HTTPStatus      int
			Outcome         string
			RemoteMappingID string
			SubmissionState string
			RequestID       string
			ResponseExcerpt string
		}{
			CandidateID:     op.ObjectID,
			IdempotencyKey:  idemKey,
			PayloadHash:     payloadHash,
			DryRun:          false,
			HTTPStatus:      subRes.HTTPStatus,
			Outcome:         subRes.Outcome,
			RemoteMappingID: subRes.Mapping.ID,
			SubmissionState: subState,
			RequestID:       subRes.RequestID,
		})
		if subRes.Mapping.ReviewState == "approved" || subRes.Mapping.ReviewState == "rejected" || subRes.Mapping.ReviewState == "withdrawn" {
			_, _ = s.Store.ApplyRemoteSyncState(ctx, subRes.Mapping.ID, subRes.Mapping.ReviewState, subRes.Mapping.Version, false)
		}
		_ = s.Store.ClearFailure(ctx, op.OpType, op.ObjectType, op.ObjectID)
		stats.Succeeded++
	}
	return stats, nil
}

func ternaryState(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
