package logging

import (
	"io"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var (
	sensitiveKeyPattern = regexp.MustCompile(`(?i)(token|secret|password|apikey|api_key|authorization|bearer|credential)`)
	bearerValuePattern  = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{6,}`)
	queryKeyPattern     = regexp.MustCompile(`(?i)(key|token|api_key|access_token|secret|auth)=[^&\s]+`)
)

// RedactString scrubs bearer tokens and API query secrets from arbitrary log strings.
func RedactString(s string) string {
	out := bearerValuePattern.ReplaceAllString(s, "${1}[REDACTED]")
	out = queryKeyPattern.ReplaceAllString(out, "${1}=[REDACTED]")
	return out
}

// SanitizeURL returns a redacted representation of a URL without userinfo or query secret params.
func SanitizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "[invalid-url]"
	}
	u.User = nil
	q := u.Query()
	for k := range q {
		if sensitiveKeyPattern.MatchString(k) || strings.EqualFold(k, "key") {
			q.Set(k, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// New builds a structured slog.Logger that automatically redacts sensitive attributes.
func New(level, format string, out io.Writer) *slog.Logger {
	if out == nil {
		out = os.Stderr
	}
	lvl := parseLevel(level)
	opts := &slog.HandlerOptions{
		Level: lvl,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if sensitiveKeyPattern.MatchString(a.Key) {
				return slog.String(a.Key, "[REDACTED]")
			}
			if a.Value.Kind() == slog.KindString {
				return slog.String(a.Key, RedactString(a.Value.String()))
			}
			if a.Value.Kind() == slog.KindAny {
				if errVal, ok := a.Value.Any().(error); ok && errVal != nil {
					return slog.String(a.Key, RedactString(errVal.Error()))
				}
			}
			return a
		},
	}

	var handler slog.Handler
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		handler = slog.NewTextHandler(out, opts)
	}
	return slog.New(handler)
}

func parseLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
