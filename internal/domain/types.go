package domain

import "fmt"

// MediaKind identifies whether a work in TMDB is a TV series or a movie.
type MediaKind string

const (
	MediaKindTV    MediaKind = "tv"
	MediaKindMovie MediaKind = "movie"
)

// TargetScope represents the hierarchical attachment level in ExtrasDB.
type TargetScope string

const (
	TargetScopeMovie   TargetScope = "movie"
	TargetScopeSeries  TargetScope = "series"
	TargetScopeSeason  TargetScope = "season"
	TargetScopeEpisode TargetScope = "episode"
)

// ExtrasDBCategory represents the v1 ExtrasDB top-level categories.
type ExtrasDBCategory string

const (
	ExtrasCategoryBreakdown ExtrasDBCategory = "breakdown"
	ExtrasCategoryRecap     ExtrasDBCategory = "recap"
	ExtrasCategoryBloopers  ExtrasDBCategory = "bloopers"
)

// Subcategory represents all 15 granular content classifications supported by the indexer.
type Subcategory string

const (
	SubcategoryRecap           Subcategory = "recap"
	SubcategoryBreakdown       Subcategory = "breakdown"
	SubcategoryEndingExplained Subcategory = "ending_explained"
	SubcategoryBloopers        Subcategory = "bloopers"
	SubcategoryBehindTheScenes Subcategory = "behind_the_scenes"
	SubcategoryDeletedScenes   Subcategory = "deleted_scenes"
	SubcategoryInterview       Subcategory = "interview"
	SubcategoryFeaturette      Subcategory = "featurette"
	SubcategoryMakingOf        Subcategory = "making_of"
	SubcategoryEasterEggs      Subcategory = "easter_eggs"
	SubcategoryTheory          Subcategory = "theory"
	SubcategoryVideoEssay      Subcategory = "video_essay"
	SubcategoryTrailer         Subcategory = "trailer"
	SubcategoryTeaser          Subcategory = "teaser"
	SubcategoryOther           Subcategory = "other"
)

// ValidSubcategories returns all valid granular subcategories.
var ValidSubcategories = []Subcategory{
	SubcategoryRecap,
	SubcategoryBreakdown,
	SubcategoryEndingExplained,
	SubcategoryBloopers,
	SubcategoryBehindTheScenes,
	SubcategoryDeletedScenes,
	SubcategoryInterview,
	SubcategoryFeaturette,
	SubcategoryMakingOf,
	SubcategoryEasterEggs,
	SubcategoryTheory,
	SubcategoryVideoEssay,
	SubcategoryTrailer,
	SubcategoryTeaser,
	SubcategoryOther,
}

// SpoilerStatus mirrors ExtrasDB v1 spoiler boundary statuses.
type SpoilerStatus string

const (
	SpoilerUnknown        SpoilerStatus = "unknown"
	SpoilerThroughMovie   SpoilerStatus = "through_movie"
	SpoilerThroughSeason  SpoilerStatus = "through_season"
	SpoilerThroughEpisode SpoilerStatus = "through_episode"
)

// DecisionBucket groups candidate associations by review threshold.
type DecisionBucket string

const (
	DecisionHighConfidence DecisionBucket = "high_confidence"
	DecisionManualReview   DecisionBucket = "manual_review"
	DecisionUnresolved     DecisionBucket = "unresolved"
)

// TargetSpec describes a canonical TMDB aired-order target coordinate.
type TargetSpec struct {
	Scope    TargetScope `json:"scope"`
	Season   *int        `json:"season,omitempty"`
	Episode  *int        `json:"episode,omitempty"`
	Ordering string      `json:"ordering"`
}

// BuildTargetKey builds a deterministic non-null key matching scope coordinates.
func BuildTargetKey(scope TargetScope, season, episode *int, ordering string) string {
	if ordering == "" {
		ordering = "aired"
	}
	switch scope {
	case TargetScopeMovie:
		return "movie:" + ordering
	case TargetScopeSeries:
		return "series:" + ordering
	case TargetScopeSeason:
		s := 0
		if season != nil {
			s = *season
		}
		return fmt.Sprintf("season:%s:%d", ordering, s)
	case TargetScopeEpisode:
		s, e := 0, 0
		if season != nil {
			s = *season
		}
		if episode != nil {
			e = *episode
		}
		return fmt.Sprintf("episode:%s:%d:%d", ordering, s, e)
	default:
		return fmt.Sprintf("%s:%s", scope, ordering)
	}
}

// SpoilerSpec describes the furthest media unit potentially spoiled by a resource.
type SpoilerSpec struct {
	Status  SpoilerStatus `json:"status"`
	Season  *int          `json:"season,omitempty"`
	Episode *int          `json:"episode,omitempty"`
}

// MatchSignal records one explainable heuristic signal produced during matching or classification.
type MatchSignal struct {
	Stage  string  `json:"stage"`
	Text   string  `json:"text"`
	Weight float64 `json:"weight"`
}

// MatchVersion is the current deterministic matching engine version.
const MatchVersion = 2

// MatchOutcome classifies the result of candidate media matching.
type MatchOutcome string

const (
	MatchOutcomeSingle    MatchOutcome = "single"
	MatchOutcomeMulti     MatchOutcome = "multi"
	MatchOutcomeAmbiguous MatchOutcome = "ambiguous"
	MatchOutcomeNone      MatchOutcome = "none"
)

// CandidateScoreSummary summarizes one evaluated candidate work for explainable match traces.
type CandidateScoreSummary struct {
	CatalogueItemID int64   `json:"catalogue_item_id"`
	ExternalID      string  `json:"external_id,omitempty"`
	Title           string  `json:"title"`
	Score           float64 `json:"score"`
	RequireDisambig bool    `json:"require_disambiguation"`
	MatchedVariant  string  `json:"matched_variant,omitempty"`
	DecisionNote    string  `json:"decision_note,omitempty"`
}

// MatchTrace records the structured explainable evidence, penalties, and competing candidates for a match.
type MatchTrace struct {
	MatchVersion             int                     `json:"match_version"`
	Outcome                  MatchOutcome            `json:"outcome"`
	DecisionReason           string                  `json:"decision_reason,omitempty"`
	PositiveEvidence         []MatchSignal           `json:"positive_evidence,omitempty"`
	NegativeEvidence         []MatchSignal           `json:"negative_evidence,omitempty"`
	AmbiguityPenalties       []MatchSignal           `json:"ambiguity_penalties,omitempty"`
	CompetingCandidates      []CandidateScoreSummary `json:"competing_candidates,omitempty"`
	ScoreDifference          float64                 `json:"score_difference"`
	MediaConfidence          float64                 `json:"media_confidence"`
	CoordinateConfidence     float64                 `json:"coordinate_confidence"`
	ClassificationConfidence float64                 `json:"classification_confidence,omitempty"`
	SpoilerConfidence        float64                 `json:"spoiler_confidence,omitempty"`
	AIUsed                   bool                    `json:"ai_used,omitempty"`
	AIProvider               string                  `json:"ai_provider,omitempty"`
	AIDecision               string                  `json:"ai_decision,omitempty"`
}

// CatalogueItem represents a curated show or movie stored in local SQLite.
type CatalogueItem struct {
	ID                            int64             `json:"id"`
	Provider                      string            `json:"provider"`
	Kind                          MediaKind         `json:"kind"`
	ExternalID                    string            `json:"external_id"`
	Title                         string            `json:"title"`
	OriginalTitle                 string            `json:"original_title"`
	DisplayName                   string            `json:"display_name"`
	ReleaseYear                   *int              `json:"release_year,omitempty"`
	OriginCountry                 string            `json:"origin_country"`
	OriginalLanguage              string            `json:"original_language"`
	Aliases                       []string          `json:"aliases"`
	ExcludeTerms                  []string          `json:"exclude_terms"`
	ExternalIDs                   map[string]string `json:"external_ids"`
	RequireDisambiguation         bool              `json:"require_disambiguation"`
	RequireDisambiguationOverride *bool             `json:"require_disambiguation_override,omitempty"`
	PosterPath                    string            `json:"poster_path,omitempty"`
	BackdropPath                  string            `json:"backdrop_path,omitempty"`
	Overview                      string            `json:"overview,omitempty"`
	VoteAverage                   float64           `json:"vote_average,omitempty"`
	Popularity                    float64           `json:"popularity,omitempty"`
	Status                        string            `json:"status,omitempty"`
	ContextKeywords               []string          `json:"context_keywords,omitempty"`
	Enabled                       bool              `json:"enabled"`
	MetadataSource                string            `json:"metadata_source"`
	MetadataFetchedAt             string            `json:"metadata_fetched_at,omitempty"`
	MetadataExpiresAt             string            `json:"metadata_expires_at,omitempty"`
	CreatedAt                     string            `json:"created_at"`
	UpdatedAt                     string            `json:"updated_at"`
}

// EpisodeRecord represents a season summary or aired episode in a CatalogueItem.
type EpisodeRecord struct {
	ID              int64  `json:"id"`
	CatalogueItemID int64  `json:"catalogue_item_id"`
	SeasonNumber    int    `json:"season_number"`
	EpisodeNumber   int    `json:"episode_number"`
	IsSeasonRecord  bool   `json:"is_season_record"`
	IsSpecial       bool   `json:"is_special"`
	Title           string `json:"title"`
	OriginalTitle   string `json:"original_title"`
	Overview        string `json:"overview,omitempty"`
	StillPath       string `json:"still_path,omitempty"`
	PosterPath      string `json:"poster_path,omitempty"`
	Runtime         *int   `json:"runtime,omitempty"`
	AirDate         string `json:"air_date"`
	Ordering        string `json:"ordering"`
	EpisodeCount    int    `json:"episode_count"`
	IsComplete      bool   `json:"is_complete"`
	MetadataExpires string `json:"metadata_expires_at,omitempty"`
}

// SourceConfig describes a configured discovery channel, feed, or file source.
type SourceConfig struct {
	ID              int64  `json:"id"`
	SourceKey       string `json:"source_key"`
	Provider        string `json:"provider"`
	Kind            string `json:"kind"`
	ChannelID       string `json:"channel_id"`
	ChannelVerified bool   `json:"channel_verified"`
	DisplayName     string `json:"display_name"`
	FeedURL         string `json:"feed_url"`
	Provenance      string `json:"provenance"`
	Enabled         bool   `json:"enabled"`
	MetadataJSON    string `json:"metadata_json"`
}

// DiscoveredResource represents an indexed outbound video resource before/after matching.
type DiscoveredResource struct {
	ID                  int64  `json:"id"`
	Provider            string `json:"provider"`
	ProviderItemID      string `json:"provider_item_id"`
	CanonicalURL        string `json:"canonical_url"`
	SourceID            *int64 `json:"source_id,omitempty"`
	SourceKind          string `json:"source_kind"`
	SourceRef           string `json:"source_ref"`
	PermissionBasis     string `json:"permission_basis"`
	SeedCatalogueItemID *int64 `json:"seed_catalogue_item_id,omitempty"`
	ChannelID           string `json:"channel_id,omitempty"`
	ChannelTitle        string `json:"channel_title,omitempty"`
	ChannelVerified     bool   `json:"channel_verified"`
	Title               string `json:"title"`
	DescriptionExcerpt  string `json:"description_excerpt,omitempty"`
	Language            string `json:"language"`
	PublishedAt         string `json:"published_at,omitempty"`
	DurationSeconds     *int   `json:"duration_seconds,omitempty"`
	ThumbnailURL        string `json:"thumbnail_url,omitempty"`
	IsShort             bool   `json:"is_short"`
	RawMetadataJSON     string `json:"raw_metadata_json,omitempty"`
	RawMetadataRedacted bool   `json:"raw_metadata_redacted"`
	MetadataFetchedAt   string `json:"metadata_fetched_at,omitempty"`
	MetadataExpiresAt   string `json:"metadata_expires_at,omitempty"`
	ProcessingStatus    string `json:"processing_status"`
	MatchVersion        int    `json:"match_version"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

// CandidateAssociation represents a matched and classified link candidate awaiting or synced with ExtrasDB.
type CandidateAssociation struct {
	ID                     int64            `json:"id"`
	ResourceID             int64            `json:"resource_id"`
	CatalogueItemID        int64            `json:"catalogue_item_id"`
	Target                 TargetSpec       `json:"target"`
	TargetKey              string           `json:"target_key"`
	ExtraTargets           []TargetSpec     `json:"extra_targets,omitempty"`
	Category               ExtrasDBCategory `json:"category"`
	Subcategory            Subcategory      `json:"subcategory"`
	DeferredV1Category     bool             `json:"deferred_v1_category"`
	Spoilers               SpoilerSpec      `json:"spoilers"`
	SpoilerUncertainty     string           `json:"spoiler_uncertainty,omitempty"`
	MediaConfidence        float64          `json:"media_confidence"`
	TargetConfidence       float64          `json:"target_confidence"`
	CategoryConfidence     float64          `json:"category_confidence"`
	SpoilerConfidence      float64          `json:"spoiler_confidence"`
	CompositeConfidence    float64          `json:"composite_confidence"`
	DecisionBucket         DecisionBucket   `json:"decision_bucket"`
	SubmissionState        string           `json:"submission_state"`
	RemoteMappingID        string           `json:"remote_mapping_id,omitempty"`
	RemoteReviewState      string           `json:"remote_review_state,omitempty"`
	RemoteVersion          int              `json:"remote_version"`
	RemoteResourceDisabled bool             `json:"remote_resource_disabled"`
	HumanOverrideLocked    bool             `json:"human_override_locked"`
	HumanCorrected         bool             `json:"human_corrected"`
	LockReason             string           `json:"lock_reason,omitempty"`
	MatchVersion           int              `json:"match_version"`
	MatchOutcome           MatchOutcome     `json:"match_outcome,omitempty"`
	MatchTrace             *MatchTrace      `json:"match_trace,omitempty"`
	MatchTraceJSON         string           `json:"match_trace_json,omitempty"`
	CreatedAt              string           `json:"created_at"`
	UpdatedAt              string           `json:"updated_at"`
	Evidence               []MatchSignal    `json:"evidence,omitempty"`
}

// IntPtr allocates a pointer copy of v.
func IntPtr(v int) *int {
	return &v
}
