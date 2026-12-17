package provider

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var youtubeIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

var youtubeHosts = map[string]struct{}{
	"youtube.com":     {},
	"www.youtube.com": {},
	"m.youtube.com":   {},
}

// CanonicalVideo identifies a normalized outbound YouTube video resource.
type CanonicalVideo struct {
	Provider       string
	ProviderItemID string
	CanonicalURL   string
	IsShort        bool
}

// CanonicalizeYouTubeURL parses and canonicalizes YouTube watch, youtu.be, and Shorts URLs locally,
// matching ExtrasDB's exact server-side canonicalization and security rules.
func CanonicalizeYouTubeURL(raw string) (CanonicalVideo, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 2048 {
		return CanonicalVideo{}, errors.New("resource URL must be 1..2048 chars")
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return CanonicalVideo{}, fmt.Errorf("malformed URL: %w", err)
	}
	if u.Scheme != "https" {
		return CanonicalVideo{}, fmt.Errorf("unsupported URL scheme %q (only https supported)", u.Scheme)
	}
	if u.User != nil {
		return CanonicalVideo{}, errors.New("resource URL must not contain credentials")
	}
	if u.Port() != "" {
		return CanonicalVideo{}, errors.New("resource URL must not specify an explicit port")
	}

	host := strings.ToLower(u.Hostname())
	q := u.Query()

	if host == "youtu.be" {
		p := strings.Trim(u.Path, "/")
		if !youtubeIDRegex.MatchString(p) {
			return CanonicalVideo{}, fmt.Errorf("invalid youtu.be video ID path %q", u.Path)
		}
		for _, vParam := range q["v"] {
			if vParam != p {
				return CanonicalVideo{}, errors.New("conflicting video identifiers in youtu.be URL")
			}
		}
		return CanonicalVideo{
			Provider:       "youtube",
			ProviderItemID: p,
			CanonicalURL:   "https://www.youtube.com/watch?v=" + p,
		}, nil
	}

	if _, ok := youtubeHosts[host]; ok {
		cleanPath := strings.TrimRight(u.Path, "/")
		if cleanPath == "/watch" {
			vParams := q["v"]
			if len(vParams) == 0 {
				return CanonicalVideo{}, errors.New("youtube watch URL missing 'v' parameter")
			}
			firstID := vParams[0]
			if !youtubeIDRegex.MatchString(firstID) {
				return CanonicalVideo{}, fmt.Errorf("invalid YouTube video ID %q", firstID)
			}
			for _, vParam := range vParams {
				if vParam != firstID {
					return CanonicalVideo{}, errors.New("conflicting video identifiers in YouTube watch URL")
				}
			}
			return CanonicalVideo{
				Provider:       "youtube",
				ProviderItemID: firstID,
				CanonicalURL:   "https://www.youtube.com/watch?v=" + firstID,
			}, nil
		}

		if strings.HasPrefix(cleanPath, "/shorts/") {
			rest := strings.TrimPrefix(cleanPath, "/shorts/")
			if !youtubeIDRegex.MatchString(rest) {
				return CanonicalVideo{}, fmt.Errorf("invalid YouTube Shorts ID %q", rest)
			}
			for _, vParam := range q["v"] {
				if vParam != rest {
					return CanonicalVideo{}, errors.New("conflicting video identifiers in YouTube Shorts URL")
				}
			}
			return CanonicalVideo{
				Provider:       "youtube",
				ProviderItemID: rest,
				CanonicalURL:   "https://www.youtube.com/watch?v=" + rest,
				IsShort:        true,
			}, nil
		}

		return CanonicalVideo{}, fmt.Errorf("unsupported YouTube path %q (expected /watch or /shorts)", u.Path)
	}

	return CanonicalVideo{}, fmt.Errorf("unsupported video host %q", host)
}
