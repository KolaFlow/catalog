// Package httpx provides the shared high-performance HTTP client layer for
// KolaFlow/catalog: pooled keep-alive transport, token-bucket rate limiting
// (golang.org/x/time/rate), exponential backoff with jitter, GitHub rate-limit
// awareness, persistent ETag / Last-Modified 304 replay, and a google/go-github
// client constructor sharing the same transport.
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/go-github/v72/github"
	"golang.org/x/time/rate"
)

// CacheEntry stores conditional request validators and raw response payload.
type CacheEntry struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Body         []byte `json:"body"`
	ContentType  string `json:"contentType,omitempty"`
}

// Stats snapshots outbound request, 304 hit, and retry counters.
type Stats struct {
	Requests       int64 `json:"requests"`
	NotModified304 int64 `json:"notModified304"`
	Retries        int64 `json:"retries"`
	CacheHits      int64 `json:"cacheHits"`
}

// ConditionalCache is a concurrency-safe ETag / Last-Modified cache.
type ConditionalCache struct {
	mu      sync.RWMutex
	entries map[string]CacheEntry
}

// NewConditionalCache creates an empty cache.
func NewConditionalCache() *ConditionalCache {
	return &ConditionalCache{entries: make(map[string]CacheEntry)}
}

// LoadConditionalCache loads a persisted JSON cache file if present.
func LoadConditionalCache(path string) *ConditionalCache {
	c := NewConditionalCache()
	if path == "" {
		return c
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var m map[string]CacheEntry
	if err := json.Unmarshal(raw, &m); err != nil {
		return c
	}
	if m != nil {
		c.entries = m
	}
	return c
}

// Save atomically persists the cache to path.
func (c *ConditionalCache) Save(path string) error {
	if c == nil || path == "" {
		return nil
	}
	c.mu.RLock()
	raw, err := json.Marshal(c.entries)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *ConditionalCache) get(key string) (CacheEntry, bool) {
	if c == nil {
		return CacheEntry{}, false
	}
	c.mu.RLock()
	e, ok := c.entries[key]
	c.mu.RUnlock()
	return e, ok
}

func (c *ConditionalCache) set(key string, e CacheEntry) {
	if c == nil || (e.ETag == "" && e.LastModified == "") {
		return
	}
	c.mu.Lock()
	c.entries[key] = e
	c.mu.Unlock()
}

// Options configures a shared HTTP client.
type Options struct {
	Timeout    time.Duration
	RateLimit  float64 // requests/sec; <=0 disables limiting
	RateBurst  int
	MaxRetries int
	BaseDelay  time.Duration
	Cache      *ConditionalCache
	UserAgent  string
	Token      string
	NoRedirect bool
	Base       http.RoundTripper
}

// Transport implements http.RoundTripper with pooling, rate limiting, backoff,
// and ETag / Last-Modified conditional caching.
type Transport struct {
	base       http.RoundTripper
	limiter    *rate.Limiter
	cache      *ConditionalCache
	maxRetries int
	baseDelay  time.Duration
	userAgent  string
	token      string

	requests atomic.Int64
	hits304  atomic.Int64
	retries  atomic.Int64
}

// Stats returns a snapshot of transport counters.
func (t *Transport) Stats() Stats {
	if t == nil {
		return Stats{}
	}
	return Stats{
		Requests:       t.requests.Load(),
		NotModified304: t.hits304.Load(),
		Retries:        t.retries.Load(),
	}
}

// NewPooledTransport returns an http.Transport tuned for concurrent GitHub/CDN traffic.
func NewPooledTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 25 * time.Second,
		ForceAttemptHTTP2:     true,
	}
}

// NewClient constructs a configured *http.Client and exposes its *Transport counters.
func NewClient(opts Options) (*http.Client, *Transport) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	baseDelay := opts.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 250 * time.Millisecond
	}
	base := opts.Base
	if base == nil {
		base = NewPooledTransport()
	}
	var limiter *rate.Limiter
	if opts.RateLimit > 0 {
		burst := opts.RateBurst
		if burst <= 0 {
			burst = max(int(opts.RateLimit*2), 4)
		}
		limiter = rate.NewLimiter(rate.Limit(opts.RateLimit), burst)
	}
	rt := &Transport{
		base:       base,
		limiter:    limiter,
		cache:      opts.Cache,
		maxRetries: maxRetries,
		baseDelay:  baseDelay,
		userAgent:  opts.UserAgent,
		token:      opts.Token,
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: rt,
	}
	if opts.NoRedirect {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client, rt
}

// NewGitHubClient creates a google/go-github Client sharing the httpx pooled transport.
func NewGitHubClient(opts Options) (*github.Client, *Transport) {
	httpClient, rt := NewClient(opts)
	gc := github.NewClient(httpClient)
	if opts.Token != "" {
		gc = gc.WithAuthToken(opts.Token)
	}
	return gc, rt
}

// RoundTrip executes the HTTP request with rate limiting, conditional headers,
// and jittered exponential backoff for transient errors.
func (t *Transport) RoundTrip(orig *http.Request) (*http.Response, error) {
	ctx := orig.Context()
	isGet := orig.Method == http.MethodGet
	cacheKey := ""
	var cached CacheEntry
	var hasCache bool
	if isGet && t.cache != nil {
		cacheKey = orig.URL.String()
		cached, hasCache = t.cache.get(cacheKey)
	}

	var lastErr error
	for attempt := 0; attempt <= t.maxRetries; attempt++ {
		if t.limiter != nil {
			if err := t.limiter.Wait(ctx); err != nil {
				return nil, err
			}
		}
		req := orig.Clone(ctx)
		if attempt > 0 && orig.Body != nil {
			if orig.GetBody == nil {
				return nil, fmt.Errorf("cannot retry request with non-replayable body")
			}
			body, err := orig.GetBody()
			if err != nil {
				return nil, fmt.Errorf("reset request body for retry: %w", err)
			}
			req.Body = body
		}
		if t.userAgent != "" && req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", t.userAgent)
		}
		if t.token != "" && req.Header.Get("Authorization") == "" && req.URL.Host == "api.github.com" {
			req.Header.Set("Authorization", "Bearer "+t.token)
		}
		if hasCache {
			if cached.ETag != "" && req.Header.Get("If-None-Match") == "" {
				req.Header.Set("If-None-Match", cached.ETag)
			}
			if cached.LastModified != "" && req.Header.Get("If-Modified-Since") == "" {
				req.Header.Set("If-Modified-Since", cached.LastModified)
			}
		}

		t.requests.Add(1)
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			lastErr = err
			canRetry := attempt < t.maxRetries && (orig.Body == nil || orig.GetBody != nil)
			if canRetry && sleepCtx(ctx, t.backoff(attempt, nil)) == nil {
				t.retries.Add(1)
				continue
			}
			return nil, err
		}

		if resp.StatusCode == http.StatusNotModified && hasCache {
			_ = resp.Body.Close()
			t.hits304.Add(1)
			replayed := *resp
			replayed.StatusCode = http.StatusOK
			replayed.Status = "200 OK"
			replayed.Body = io.NopCloser(bytes.NewReader(cached.Body))
			replayed.ContentLength = int64(len(cached.Body))
			if cached.ContentType != "" {
				replayed.Header = resp.Header.Clone()
				replayed.Header.Set("Content-Type", cached.ContentType)
			}
			return &replayed, nil
		}

		if shouldRetryStatus(resp) && attempt < t.maxRetries && (orig.Body == nil || orig.GetBody != nil) {
			delay := t.backoff(attempt, resp)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if sleepCtx(ctx, delay) == nil {
				t.retries.Add(1)
				continue
			}
			return nil, ctx.Err()
		}

		if isGet && t.cache != nil && resp.StatusCode == http.StatusOK {
			etag := resp.Header.Get("ETag")
			lm := resp.Header.Get("Last-Modified")
			if etag != "" || lm != "" {
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
				_ = resp.Body.Close()
				if readErr != nil {
					return nil, readErr
				}
				t.cache.set(cacheKey, CacheEntry{
					ETag:         etag,
					LastModified: lm,
					Body:         body,
					ContentType:  resp.Header.Get("Content-Type"),
				})
				resp.Body = io.NopCloser(bytes.NewReader(body))
				resp.ContentLength = int64(len(body))
			}
		}
		return resp, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("request failed after %d retries", t.maxRetries)
}

func shouldRetryStatus(resp *http.Response) bool {
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return true
	}
	if resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0" {
		return true
	}
	return false
}

func (t *Transport) backoff(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if secs, err := strconv.Atoi(ra); err == nil && secs > 0 && secs <= 30 {
				return time.Duration(secs) * time.Second
			}
		}
	}
	d := t.baseDelay << min(attempt, 5)
	jitter := time.Duration(rand.Int64N(int64(max(d/2, time.Millisecond))))
	return d + jitter
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
