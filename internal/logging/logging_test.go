package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestRedactAndLogger(t *testing.T) {
	var buf bytes.Buffer
	logger := New("info", "json", &buf)

	logger.Info(
		"request completed",
		"authorization", "Bearer super-secret-token-value",
		"api_key", "tmdb-secret-999",
		"note", "Authorization: Bearer anothersecret123&key=secretkey",
	)

	logged := buf.String()
	for _, secret := range []string{"super-secret-token-value", "tmdb-secret-999", "anothersecret123", "secretkey"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("secret %q leaked in log output: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in log output: %s", logged)
	}

	sanitized := SanitizeURL("https://user:pass@api.example.com/search?api_key=abc&q=severance")
	if strings.Contains(sanitized, "pass") || strings.Contains(sanitized, "abc") {
		t.Fatalf("SanitizeURL leaked secret: %s", sanitized)
	}

	buf.Reset()
	logger.Warn("upstream failed", slog.Any("transport", errors.New("Get \"https://www.googleapis.com/youtube/v3/videos?key=ytsecret123\": EOF")))
	if strings.Contains(buf.String(), "ytsecret123") {
		t.Fatalf("error attribute leaked API key: %s", buf.String())
	}
}
