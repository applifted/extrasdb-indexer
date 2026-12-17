package httpx

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimiter implements a simple token bucket using stdlib primitives only.
type RateLimiter struct {
	mu       sync.Mutex
	rate     float64
	burst    float64
	tokens   float64
	lastTime time.Time
}

// NewRateLimiter creates a token bucket permitting `rps` requests per second with `burst` capacity.
func NewRateLimiter(rps float64, burst int) *RateLimiter {
	if rps <= 0 {
		rps = 1
	}
	if burst < 1 {
		burst = 1
	}
	now := time.Now()
	return &RateLimiter{
		rate:     rps,
		burst:    float64(burst),
		tokens:   float64(burst),
		lastTime: now,
	}
}

// Wait blocks until one token is available or ctx is cancelled.
func (l *RateLimiter) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(l.lastTime).Seconds()
		l.lastTime = now
		l.tokens += elapsed * l.rate
		if l.tokens > l.burst {
			l.tokens = l.burst
		}
		if l.tokens >= 1.0 {
			l.tokens -= 1.0
			l.mu.Unlock()
			return nil
		}
		need := (1.0 - l.tokens) / l.rate
		l.mu.Unlock()

		waitDur := time.Duration(need * float64(time.Second))
		if waitDur < time.Millisecond {
			waitDur = time.Millisecond
		}
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// RetryPolicy configures bounded exponential backoff with full jitter.
type RetryPolicy struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
}

// DefaultRetryPolicy returns conservative defaults for external APIs.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxRetries: 4,
		BaseDelay:  250 * time.Millisecond,
		MaxDelay:   15 * time.Second,
	}
}

// ParseRetryAfter extracts Retry-After header seconds or HTTP-date delay.
func ParseRetryAfter(headerVal string, now time.Time) (time.Duration, bool) {
	if headerVal == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(headerVal); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, true
	}
	if ts, err := http.ParseTime(headerVal); err == nil {
		d := ts.Sub(now)
		if d > 0 {
			return d, true
		}
	}
	return 0, false
}

// ComputeBackoff returns jittered exponential delay, honoring explicit Retry-After if larger.
func (p RetryPolicy) ComputeBackoff(attempt int, retryAfter string) time.Duration {
	base := p.BaseDelay
	if base <= 0 {
		base = 200 * time.Millisecond
	}
	maxD := p.MaxDelay
	if maxD <= 0 {
		maxD = 15 * time.Second
	}
	shift := attempt
	if shift > 10 {
		shift = 10
	}
	ceiling := base << shift
	if ceiling > maxD || ceiling <= 0 {
		ceiling = maxD
	}
	// Full jitter between 50% and 100% of ceiling.
	half := ceiling / 2
	jittered := half + time.Duration(rand.Int64N(int64(half)+1))

	if ra, ok := ParseRetryAfter(retryAfter, time.Now()); ok {
		if ra > maxD*4 {
			ra = maxD * 4
		}
		if ra > jittered {
			return ra
		}
	}
	return jittered
}

// IsRetryableStatus reports whether HTTP status warrants backoff retry.
func IsRetryableStatus(status int) bool {
	return status == http.StatusTooManyRequests ||
		status == http.StatusServiceUnavailable ||
		status == http.StatusBadGateway ||
		status == http.StatusGatewayTimeout ||
		status == http.StatusRequestTimeout
}

// DoWithRetry executes reqFactory up to MaxRetries+1 attempts with rate limiting and Retry-After backoff.
func DoWithRetry(
	ctx context.Context,
	client *http.Client,
	limiter *RateLimiter,
	policy RetryPolicy,
	maxResponseBytes int64,
	reqFactory func(ctx context.Context) (*http.Request, error),
) (*http.Response, []byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if maxResponseBytes <= 0 {
		maxResponseBytes = 8 * 1024 * 1024
	}

	var lastErr error
	for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
		if limiter != nil {
			if err := limiter.Wait(ctx); err != nil {
				return nil, nil, err
			}
		}

		req, err := reqFactory(ctx)
		if err != nil {
			return nil, nil, err
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, nil, err
			}
			if attempt == policy.MaxRetries {
				return nil, nil, lastErr
			}
			delay := policy.ComputeBackoff(attempt, "")
			if sleepErr := sleepCtx(ctx, delay); sleepErr != nil {
				return nil, nil, sleepErr
			}
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt == policy.MaxRetries {
				return nil, nil, lastErr
			}
			delay := policy.ComputeBackoff(attempt, "")
			if sleepErr := sleepCtx(ctx, delay); sleepErr != nil {
				return nil, nil, sleepErr
			}
			continue
		}
		if int64(len(body)) > maxResponseBytes {
			return resp, nil, errors.New("response body exceeded safety limit")
		}

		if IsRetryableStatus(resp.StatusCode) && attempt < policy.MaxRetries {
			delay := policy.ComputeBackoff(attempt, resp.Header.Get("Retry-After"))
			if sleepErr := sleepCtx(ctx, delay); sleepErr != nil {
				return nil, nil, sleepErr
			}
			continue
		}

		return resp, body, nil
	}

	return nil, nil, lastErr
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
