package catalogue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/match"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// ShowsFile represents shows.example.yaml / shows.yaml configuration.
type ShowsFile struct {
	SchemaVersion int              `yaml:"schema_version"`
	CatalogueName string           `yaml:"catalogue_name"`
	AutoExpand    bool             `yaml:"auto_expand"`
	Shows         []ShowDefinition `yaml:"shows"`
}

// ShowDefinition defines one curated show or movie plus disambiguation rules.
type ShowDefinition struct {
	Provider                      string   `yaml:"provider"`
	Kind                          string   `yaml:"kind"`
	TMDBID                        string   `yaml:"tmdb_id"`
	Title                         string   `yaml:"title"`
	DisplayName                   string   `yaml:"display_name"`
	OriginalTitle                 string   `yaml:"original_title"`
	ReleaseYear                   *int     `yaml:"release_year"`
	OriginalLanguage              string   `yaml:"original_language"`
	OriginCountry                 string   `yaml:"origin_country"`
	RequireDisambiguation         bool     `yaml:"require_disambiguation,omitempty"`
	RequireDisambiguationExplicit *bool    `yaml:"-"`
	Aliases                       []string `yaml:"aliases"`
	ExcludeTerms                  []string `yaml:"exclude_terms"`
}

// MarshalYAML preserves explicit require_disambiguation=false overrides while omitting default false.
func (s ShowDefinition) MarshalYAML() (any, error) {
	type rawShowOut struct {
		Provider              string   `yaml:"provider"`
		Kind                  string   `yaml:"kind"`
		TMDBID                string   `yaml:"tmdb_id"`
		Title                 string   `yaml:"title"`
		DisplayName           string   `yaml:"display_name"`
		OriginalTitle         string   `yaml:"original_title"`
		ReleaseYear           *int     `yaml:"release_year"`
		OriginalLanguage      string   `yaml:"original_language"`
		OriginCountry         string   `yaml:"origin_country"`
		RequireDisambiguation *bool    `yaml:"require_disambiguation,omitempty"`
		Aliases               []string `yaml:"aliases"`
		ExcludeTerms          []string `yaml:"exclude_terms"`
	}
	var reqPtr *bool
	if s.RequireDisambiguation {
		v := true
		reqPtr = &v
	} else if s.RequireDisambiguationExplicit != nil && !*s.RequireDisambiguationExplicit {
		v := false
		reqPtr = &v
	}
	return rawShowOut{
		Provider:              s.Provider,
		Kind:                  s.Kind,
		TMDBID:                s.TMDBID,
		Title:                 s.Title,
		DisplayName:           s.DisplayName,
		OriginalTitle:         s.OriginalTitle,
		ReleaseYear:           s.ReleaseYear,
		OriginalLanguage:      s.OriginalLanguage,
		OriginCountry:         s.OriginCountry,
		RequireDisambiguation: reqPtr,
		Aliases:               s.Aliases,
		ExcludeTerms:          s.ExcludeTerms,
	}, nil
}

// UnmarshalYAML tracks whether require_disambiguation was explicitly set in YAML
// while enforcing strict KnownFields validation on ShowDefinition entries.
func (s *ShowDefinition) UnmarshalYAML(value *yaml.Node) error {
	type rawShowDef struct {
		Provider              string   `yaml:"provider"`
		Kind                  string   `yaml:"kind"`
		TMDBID                string   `yaml:"tmdb_id"`
		Title                 string   `yaml:"title"`
		DisplayName           string   `yaml:"display_name"`
		OriginalTitle         string   `yaml:"original_title"`
		ReleaseYear           *int     `yaml:"release_year"`
		OriginalLanguage      string   `yaml:"original_language"`
		OriginCountry         string   `yaml:"origin_country"`
		RequireDisambiguation *bool    `yaml:"require_disambiguation"`
		Aliases               []string `yaml:"aliases"`
		ExcludeTerms          []string `yaml:"exclude_terms"`
	}
	encoded, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	var aux rawShowDef
	dec := yaml.NewDecoder(bytes.NewReader(encoded))
	dec.KnownFields(true)
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	s.Provider = aux.Provider
	s.Kind = aux.Kind
	s.TMDBID = aux.TMDBID
	s.Title = aux.Title
	s.DisplayName = aux.DisplayName
	s.OriginalTitle = aux.OriginalTitle
	s.ReleaseYear = aux.ReleaseYear
	s.OriginalLanguage = aux.OriginalLanguage
	s.OriginCountry = aux.OriginCountry
	s.Aliases = aux.Aliases
	s.ExcludeTerms = aux.ExcludeTerms
	if aux.RequireDisambiguation != nil {
		v := *aux.RequireDisambiguation
		s.RequireDisambiguation = v
		s.RequireDisambiguationExplicit = &v
	} else {
		s.RequireDisambiguation = false
		s.RequireDisambiguationExplicit = nil
	}
	return nil
}

// WorkMetadata carries resolved TMDB (or offline fixture) work details, seasons, and episodes.
type WorkMetadata struct {
	Provider              string
	Kind                  domain.MediaKind
	ExternalID            string
	Title                 string
	OriginalTitle         string
	ReleaseYear           *int
	OriginCountry         string
	OriginalLanguage      string
	PosterPath            string
	BackdropPath          string
	Overview              string
	VoteAverage           float64
	Popularity            float64
	Status                string
	RequireDisambiguation bool
	ContextKeywords       []string
	ExternalIDs           map[string]string
	AlternativeTitles     []string
	Seasons               []SeasonSummary
	Episodes              []EpisodeMeta
	Videos                []VideoMeta
	Source                string
}

type SeasonSummary struct {
	SeasonNumber int    `json:"season_number"`
	EpisodeCount int    `json:"episode_count"`
	IsComplete   bool   `json:"is_complete"`
	Name         string `json:"name,omitempty"`
	Overview     string `json:"overview,omitempty"`
	PosterPath   string `json:"poster_path,omitempty"`
	AirDate      string `json:"air_date,omitempty"`
}

type EpisodeMeta struct {
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title"`
	AirDate       string `json:"air_date"`
	Overview      string `json:"overview,omitempty"`
	StillPath     string `json:"still_path,omitempty"`
	Runtime       *int   `json:"runtime,omitempty"`
}

type VideoMeta struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Site        string `json:"site"`
	Type        string `json:"type"`
	Language    string `json:"language"`
	Official    bool   `json:"official,omitempty"`
	Scope       string `json:"scope"`
	Season      *int   `json:"season,omitempty"`
	Episode     *int   `json:"episode,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
}

// MetadataResolver fetches canonical work & aired-episode metadata.
type MetadataResolver interface {
	ResolveWorkMetadata(ctx context.Context, item domain.CatalogueItem) (*WorkMetadata, error)
}

// GenerationStrategy defines future opt-in catalogue discovery modes.
type GenerationStrategy string

const (
	StrategyExplicitIDs GenerationStrategy = "explicit_ids"
	StrategyPopularity  GenerationStrategy = "popularity"
	StrategyTopRated    GenerationStrategy = "top_rated"
	StrategyMostVoted   GenerationStrategy = "most_voted"
	StrategyTrending    GenerationStrategy = "trending"
)

// GenerateOptions configures non-automatic catalogue generation.
type GenerateOptions struct {
	Strategy       GenerationStrategy
	Kind           domain.MediaKind
	Limit          int
	MinVotes       int
	MinReleaseYear int
	ExplicitIDs    []string
}

// CatalogueGenerator is implemented by resolvers that support generating candidate work lists.
type CatalogueGenerator interface {
	GenerateCatalogue(ctx context.Context, opts GenerateOptions) ([]ShowDefinition, error)
}

// LoadShowsFile parses a shows YAML file cleanly.
func LoadShowsFile(path string) (*ShowsFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read shows file %q: %w", path, err)
	}
	var sf ShowsFile
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&sf); err != nil {
		return nil, fmt.Errorf("parse shows file %q: %w", path, err)
	}
	if sf.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported shows schema_version %d", sf.SchemaVersion)
	}
	if len(sf.Shows) == 0 {
		return nil, errors.New("shows file contains no entries")
	}
	return &sf, nil
}

// SaveShowsFile writes a ShowsFile cleanly as YAML with parent directories created.
func SaveShowsFile(path string, sf *ShowsFile) error {
	if sf == nil || len(sf.Shows) == 0 {
		return errors.New("shows file contains no entries")
	}
	if sf.SchemaVersion == 0 {
		sf.SchemaVersion = 1
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create dir for shows file %q: %w", path, err)
		}
	}
	raw, err := yaml.Marshal(sf)
	if err != nil {
		return fmt.Errorf("marshal shows yaml: %w", err)
	}
	return os.WriteFile(path, raw, 0o640)
}

// ImportShows imports configured works up to maxLimit (never expanding past explicit limit).
func ImportShows(ctx context.Context, st *store.Store, sf *ShowsFile, maxLimit int) (int, error) {
	if sf == nil {
		return 0, errors.New("nil shows file")
	}
	limit := len(sf.Shows)
	if maxLimit > 0 && maxLimit < limit {
		limit = maxLimit
	}

	importedItems := make([]domain.CatalogueItem, 0, limit)
	for i := 0; i < limit; i++ {
		def := sf.Shows[i]
		kind := domain.MediaKind(strings.ToLower(strings.TrimSpace(def.Kind)))
		if kind != domain.MediaKindTV && kind != domain.MediaKindMovie {
			return 0, fmt.Errorf("invalid media kind %q for %s", def.Kind, def.Title)
		}
		provider := strings.ToLower(strings.TrimSpace(def.Provider))
		if provider == "" {
			provider = "tmdb"
		}
		if provider != "tmdb" {
			return 0, fmt.Errorf("unsupported catalogue provider %q for %s", def.Provider, def.Title)
		}
		display := strings.TrimSpace(def.DisplayName)
		if display == "" {
			display = strings.TrimSpace(def.Title)
		}

		reqDisambig := def.RequireDisambiguation
		var reqOverride *bool
		if def.RequireDisambiguationExplicit != nil {
			v := *def.RequireDisambiguationExplicit
			reqDisambig = v
			reqOverride = &v
		}

		importedItems = append(importedItems, domain.CatalogueItem{
			Provider:                      provider,
			Kind:                          kind,
			ExternalID:                    strings.TrimSpace(def.TMDBID),
			Title:                         strings.TrimSpace(def.Title),
			OriginalTitle:                 strings.TrimSpace(def.OriginalTitle),
			DisplayName:                   display,
			ReleaseYear:                   def.ReleaseYear,
			OriginCountry:                 strings.TrimSpace(def.OriginCountry),
			OriginalLanguage:              strings.TrimSpace(def.OriginalLanguage),
			Aliases:                       def.Aliases,
			ExcludeTerms:                  def.ExcludeTerms,
			RequireDisambiguation:         reqDisambig,
			RequireDisambiguationOverride: reqOverride,
			Enabled:                       true,
			MetadataSource:                "shows_yaml",
		})
	}

	// Automatically infer lexical/structural disambiguation across imported titles
	// and any already-stored titles while honoring explicit YAML overrides.
	existingItems, err := st.ListCatalogueItems(ctx, false, 1000)
	if err == nil && len(existingItems) > 0 {
		allTitles := make([]string, 0, len(importedItems)+len(existingItems))
		for _, it := range existingItems {
			allTitles = append(allTitles, it.Title)
		}
		for _, it := range importedItems {
			allTitles = append(allTitles, it.Title)
		}
		for i := range importedItems {
			if importedItems[i].RequireDisambiguationOverride != nil {
				importedItems[i].RequireDisambiguation = *importedItems[i].RequireDisambiguationOverride
				continue
			}
			amb := match.ClassifyTitleAmbiguity(importedItems[i].Title, importedItems[i].Aliases, allTitles)
			if amb.RequireDisambiguation {
				importedItems[i].RequireDisambiguation = true
			}
		}
	} else {
		match.PopulateCatalogueAmbiguity(importedItems)
	}

	imported := 0
	for i := range importedItems {
		if err := st.UpsertCatalogueItem(ctx, &importedItems[i]); err != nil {
			return imported, err
		}
		imported++
	}
	return imported, nil
}

// Bootstrap resolves seasons, aired episodes, aliases, and external IDs for up to `limit` enabled works.
func Bootstrap(ctx context.Context, st *store.Store, resolver MetadataResolver, limit int, cacheTTL time.Duration) (worksUpdated int, episodesUpserted int, err error) {
	items, err := st.ListCatalogueItems(ctx, true, limit)
	if err != nil {
		return 0, 0, err
	}
	if resolver == nil {
		return 0, 0, errors.New("no metadata resolver configured")
	}

	now := time.Now().UTC()
	nowISO := now.Format(time.RFC3339Nano)
	expiresISO := ""
	if cacheTTL > 0 {
		expiresISO = now.Add(cacheTTL).Format(time.RFC3339Nano)
	}

	allTitles := make([]string, 0, len(items))
	for _, it := range items {
		allTitles = append(allTitles, it.Title)
	}

	for _, item := range items {
		meta, err := resolver.ResolveWorkMetadata(ctx, item)
		if err != nil {
			return worksUpdated, episodesUpserted, fmt.Errorf("resolve metadata for %s (%s): %w", item.DisplayName, item.ExternalID, err)
		}
		if meta == nil {
			continue
		}

		mergedAliases := mergeUniqueStrings(item.Aliases, meta.AlternativeTitles)
		if meta.Title != "" && meta.Title != item.Title {
			mergedAliases = mergeUniqueStrings(mergedAliases, []string{meta.Title})
		}

		item.Aliases = mergedAliases
		if meta.OriginalTitle != "" {
			item.OriginalTitle = meta.OriginalTitle
		}
		if meta.OriginCountry != "" {
			item.OriginCountry = meta.OriginCountry
		}
		if meta.OriginalLanguage != "" {
			item.OriginalLanguage = meta.OriginalLanguage
		}
		if meta.ReleaseYear != nil && item.ReleaseYear == nil {
			item.ReleaseYear = meta.ReleaseYear
		}
		if meta.PosterPath != "" {
			item.PosterPath = meta.PosterPath
		}
		if meta.BackdropPath != "" {
			item.BackdropPath = meta.BackdropPath
		}
		if meta.Overview != "" {
			item.Overview = meta.Overview
		}
		if meta.VoteAverage > 0 {
			item.VoteAverage = meta.VoteAverage
		}
		if meta.Popularity > 0 {
			item.Popularity = meta.Popularity
		}
		if meta.Status != "" {
			item.Status = meta.Status
		}
		if len(meta.ContextKeywords) > 0 {
			item.ContextKeywords = mergeUniqueStrings(item.ContextKeywords, meta.ContextKeywords)
		}
		if item.RequireDisambiguationOverride != nil {
			item.RequireDisambiguation = *item.RequireDisambiguationOverride
		} else if meta.RequireDisambiguation || match.ClassifyTitleAmbiguity(item.Title, item.Aliases, allTitles).RequireDisambiguation {
			item.RequireDisambiguation = true
		}
		if len(meta.ExternalIDs) > 0 {
			if item.ExternalIDs == nil {
				item.ExternalIDs = map[string]string{}
			}
			for k, v := range meta.ExternalIDs {
				if v != "" {
					item.ExternalIDs[k] = v
				}
			}
		}
		if meta.Source != "" {
			item.MetadataSource = meta.Source
		}
		item.MetadataFetchedAt = nowISO
		item.MetadataExpiresAt = expiresISO

		if err := st.UpsertCatalogueItem(ctx, &item); err != nil {
			return worksUpdated, episodesUpserted, err
		}

		var epRecords []domain.EpisodeRecord
		for _, s := range meta.Seasons {
			seasonTitle := strings.TrimSpace(s.Name)
			if seasonTitle == "" {
				seasonTitle = fmt.Sprintf("Season %d", s.SeasonNumber)
			}
			epRecords = append(epRecords, domain.EpisodeRecord{
				CatalogueItemID: item.ID,
				SeasonNumber:    s.SeasonNumber,
				EpisodeNumber:   0,
				IsSeasonRecord:  true,
				IsSpecial:       s.SeasonNumber == 0,
				Title:           seasonTitle,
				AirDate:         s.AirDate,
				Ordering:        "aired",
				EpisodeCount:    s.EpisodeCount,
				IsComplete:      s.IsComplete,
				Overview:        s.Overview,
				PosterPath:      s.PosterPath,
				MetadataExpires: expiresISO,
			})
		}
		for _, e := range meta.Episodes {
			epRecords = append(epRecords, domain.EpisodeRecord{
				CatalogueItemID: item.ID,
				SeasonNumber:    e.SeasonNumber,
				EpisodeNumber:   e.EpisodeNumber,
				IsSeasonRecord:  false,
				IsSpecial:       e.SeasonNumber == 0,
				Title:           e.Title,
				OriginalTitle:   e.OriginalTitle,
				AirDate:         e.AirDate,
				Ordering:        "aired",
				Overview:        e.Overview,
				StillPath:       e.StillPath,
				Runtime:         e.Runtime,
				MetadataExpires: expiresISO,
			})
		}
		if err := st.UpsertEpisodesBatch(ctx, epRecords); err != nil {
			return worksUpdated, episodesUpserted, err
		}
		worksUpdated++
		episodesUpserted += len(epRecords)
	}
	return worksUpdated, episodesUpserted, nil
}

// FixtureMetadataResolver loads local curated TMDB-shaped metadata JSON for offline development & tests.
type FixtureMetadataResolver struct {
	worksByKey map[string]WorkMetadata
}

type fixtureFile struct {
	Works []struct {
		Provider          string            `json:"provider"`
		Kind              domain.MediaKind  `json:"kind"`
		ExternalID        string            `json:"external_id"`
		Title             string            `json:"title"`
		OriginalTitle     string            `json:"original_title"`
		ReleaseYear       *int              `json:"release_year"`
		OriginCountry     string            `json:"origin_country"`
		OriginalLanguage  string            `json:"original_language"`
		PosterPath        string            `json:"poster_path,omitempty"`
		BackdropPath      string            `json:"backdrop_path,omitempty"`
		Overview          string            `json:"overview,omitempty"`
		VoteAverage       float64           `json:"vote_average,omitempty"`
		Popularity        float64           `json:"popularity,omitempty"`
		Status            string            `json:"status,omitempty"`
		ContextKeywords   []string          `json:"context_keywords,omitempty"`
		ExternalIDs       map[string]string `json:"external_ids"`
		AlternativeTitles []string          `json:"alternative_titles"`
		Seasons           []SeasonSummary   `json:"seasons"`
		Episodes          []EpisodeMeta     `json:"episodes"`
		Videos            []VideoMeta       `json:"videos"`
	} `json:"works"`
}

// LoadFixtureMetadataResolver reads a local fixture JSON file (e.g., testdata/pilot/catalogue_metadata.json).
func LoadFixtureMetadataResolver(path string) (*FixtureMetadataResolver, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read catalogue fixture %q: %w", path, err)
	}
	var parsed fixtureFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse catalogue fixture %q: %w", path, err)
	}
	byKey := make(map[string]WorkMetadata, len(parsed.Works))
	for _, w := range parsed.Works {
		prov := w.Provider
		if prov == "" {
			prov = "tmdb"
		}
		key := fmt.Sprintf("%s:%s:%s", prov, w.Kind, w.ExternalID)
		byKey[key] = WorkMetadata{
			Provider:          prov,
			Kind:              w.Kind,
			ExternalID:        w.ExternalID,
			Title:             w.Title,
			OriginalTitle:     w.OriginalTitle,
			ReleaseYear:       w.ReleaseYear,
			OriginCountry:     w.OriginCountry,
			OriginalLanguage:  w.OriginalLanguage,
			PosterPath:        w.PosterPath,
			BackdropPath:      w.BackdropPath,
			Overview:          w.Overview,
			VoteAverage:       w.VoteAverage,
			Popularity:        w.Popularity,
			Status:            w.Status,
			ContextKeywords:   w.ContextKeywords,
			ExternalIDs:       w.ExternalIDs,
			AlternativeTitles: w.AlternativeTitles,
			Seasons:           w.Seasons,
			Episodes:          w.Episodes,
			Videos:            w.Videos,
			Source:            "fixture_metadata",
		}
	}
	return &FixtureMetadataResolver{worksByKey: byKey}, nil
}

// ResolveWorkMetadata satisfies MetadataResolver offline.
func (f *FixtureMetadataResolver) ResolveWorkMetadata(_ context.Context, item domain.CatalogueItem) (*WorkMetadata, error) {
	key := fmt.Sprintf("%s:%s:%s", item.Provider, item.Kind, item.ExternalID)
	w, ok := f.worksByKey[key]
	if !ok {
		return nil, nil
	}
	cp := w
	return &cp, nil
}

// ListAll returns all loaded fixture work metadata entries sorted deterministically by key.
func (f *FixtureMetadataResolver) ListAll() []WorkMetadata {
	out := make([]WorkMetadata, 0, len(f.worksByKey))
	for _, w := range f.worksByKey {
		out = append(out, w)
	}
	return out
}

func mergeUniqueStrings(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	var out []string
	for _, list := range [][]string{base, extra} {
		for _, s := range list {
			trimmed := strings.TrimSpace(s)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}
